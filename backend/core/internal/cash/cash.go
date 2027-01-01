// Package cash keeps the vaults of the offices and the drawers of the
// cashiers: who has a drawer, what is in it, who gave cash to whom, and what
// was counted. A payment of a client takes or gives its cash with Pay.
package cash

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records. The key of a vault is its office.
const (
	DrawerRecord = "cash.drawer"
	VaultRecord  = "cash.vault"
	turnRecord   = "cash.turn"
	moveRecord   = "cash.move"
	countRecord  = "cash.count"
)

func Actions() []action.Definition {
	office := []action.Name{"organisation.office.view"}
	return []action.Definition{
		{Name: "cash.counter.view", Kind: action.View, Text: "See the own drawer"},
		{Name: "cash.counter.open", Kind: action.Money, Text: "Open the own drawer"},
		{Name: "cash.counter.ask", Kind: action.Money, Text: "Ask the vault for cash"},
		{Name: "cash.counter.return", Kind: action.Money, Text: "Bring cash back to the vault; who checks this takes the cash"},
		{Name: "cash.counter.give", Kind: action.Money, Text: "Give cash to another teller"},
		{Name: "cash.counter.close", Kind: action.Money, Text: "Count and close the own drawer; who checks this takes the cash"},
		// The cash was approved when it was sent. Whoever takes it is the other
		// one of the two people. A count alone changes nothing.
		{Name: "cash.counter.accept", Kind: action.Change, Check: action.Apart, Text: "Count and accept cash that comes to the own drawer"},
		{Name: "cash.counter.refuse", Kind: action.Change, Check: action.Apart, Text: "Refuse cash that is on its way"},
		{Name: "cash.counter.count", Kind: action.Change, Check: action.Apart, Text: "Count the own drawer without booking"},
		{Name: "cash.drawer.view", Kind: action.View, Text: "See the drawers and cashiers of an office", Needs: office},
		{Name: "cash.drawer.save", Kind: action.Change, Text: "Add or change a drawer and the most cash in it", Needs: office},
		{Name: "cash.drawer.assign", Kind: action.Change, Text: "Give a cashier a drawer", Needs: office},
		{Name: "cash.drawer.close", Kind: action.Money, Text: "Count and close the drawer of somebody else", Needs: office},
		{Name: "cash.vault.view", Kind: action.View, Text: "See the vault, the cash book and the counts of an office", Needs: office},
		{Name: "cash.vault.give", Kind: action.Money, Text: "Give cash from the vault to a drawer", Needs: append(office, "cash.drawer.view")},
		{Name: "cash.vault.bank", Kind: action.Money, Text: "Move cash between the vault and the bank", Needs: office},
		{Name: "cash.vault.count", Kind: action.Money, Text: "Count the vault and book what is missing or too much", Needs: office},
		{Name: "cash.vault.close_day", Kind: action.Money, Text: "Close the day of an office", Needs: office},
	}
}

func problem(code, message string) httpapi.Problem {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	ErrNoDrawer   = problem("no_open_drawer", "you have no open drawer")
	ErrDrawerLess = problem("drawer_not_enough", "there is not enough cash in the drawer")
	errVaultLess  = problem("vault_not_enough", "there is not enough cash in the vault")
	errNotOpen    = problem("drawer_not_open", "this drawer is not open")
	errNotYours   = problem("not_your_drawer", "nobody gave you this drawer for today")
	errDayClosed  = problem("day_closed", "the office has closed this day")
	errOnTheWay   = problem("cash_on_the_way", "cash is on its way from or to this drawer; accept or refuse it first")
	errMoveOver   = problem("move_over", "this cash is not on its way any more")
	errNotTaker   = problem("not_your_cash", "this cash is on its way to somebody else")
	errDrawerOpen = problem("drawers_open", "drawers are still open in this office")
)

// The rules that the database itself holds.
var byConstraint = map[string]error{
	"drawer_name":     httpapi.Wrong("name", "name_used", "another drawer of this office has this name"),
	"drawer_pkey":     record.Changed,
	"cashier_pkey":    record.Changed,
	"turn_one_drawer": problem("drawer_in_use", "somebody else works at this drawer now"),
	"turn_one_person": problem("drawer_open_already", "you have an open drawer already"),
	"turn_closed":     errNotOpen,
	"move_ended":      errMoveOver,
}

func inWords(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && byConstraint[pg.ConstraintName] != nil {
		return byConstraint[pg.ConstraintName]
	}
	return err
}

// place is a vault, or a drawer that is open.
type place struct{ id, office, turn uuid.UUID }

func vaultOf(office uuid.UUID) place { return place{id: office, office: office} }

// less says what is wrong when a place has too little.
func (p place) less(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.ConstraintName == "cash_enough" {
		if p.turn == uuid.Nil {
			return errVaultLess
		}
		return ErrDrawerLess
	}
	return inWords(err)
}

func orNull(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func empty(t *string) *string {
	if t == nil || strings.TrimSpace(*t) == "" {
		return nil
	}
	return t
}

// line puts cash into a place, or takes it out with an amount below zero.
type line struct {
	kind      coreapi.CashLineKind
	source    string
	sourceID  uuid.UUID
	reference *string
	amount    money.Amount
}

func (p place) book(ctx context.Context, tx pgx.Tx, c change.Record, l line) (id uuid.UUID, after money.Amount, err error) {
	var text string
	if err := tx.QueryRow(ctx, `
		INSERT INTO cash.line (place_id, turn_id, office_id, business_date, kind, currency, amount, source, source_id, reference, user_id, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8, $9, $10, $11, $12) RETURNING id, after::text`,
		p.id, orNull(p.turn), p.office, c.BusinessDate, l.kind, l.amount.Currency().Code(), l.amount.Decimal().String(), l.source, orNull(l.sourceID), l.reference, c.Actor.ID, c.ID).
		Scan(&id, &text); err != nil {
		return id, after, p.less(err)
	}
	after, err = parse(text, l.amount.Currency())
	return id, after, err
}

// hold keeps cash for somebody, or gives it free with an amount below zero.
func (p place) hold(ctx context.Context, tx pgx.Tx, a money.Amount) error {
	done, err := tx.Exec(ctx, `UPDATE cash.balance SET held = held + $3::numeric WHERE place_id = $1 AND currency = $2`, p.id, a.Currency().Code(), a.Decimal().String())
	if err != nil {
		return p.less(err)
	}
	if done.RowsAffected() == 0 {
		if p.turn == uuid.Nil {
			return errVaultLess
		}
		return ErrDrawerLess
	}
	return nil
}

// has gives the cash at a place, and how much of it is on its way out.
func (p place) has(ctx context.Context, q database.Querier, currency money.Currency) (amount, held money.Amount, err error) {
	a, h := "0", "0"
	err = q.QueryRow(ctx, `SELECT amount::text, held::text FROM cash.balance WHERE place_id = $1 AND currency = $2`, p.id, currency.Code()).Scan(&a, &h)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return amount, held, err
	}
	if amount, err = parse(a, currency); err == nil {
		held, err = parse(h, currency)
	}
	return amount, held, err
}

// parse reads an amount of the database, which has six decimals there.
func parse(text string, currency money.Currency) (money.Amount, error) {
	d, err := decimal.NewFromString(text)
	if err != nil {
		return money.Amount{}, err
	}
	return money.FromDecimal(d, currency)
}

// start keeps the day of an office open until the transaction ends.
func start(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID) error {
	return holdDay(ctx, tx, c, office, "SHARE")
}

func holdDay(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, how string) error {
	var over bool
	if err := tx.QueryRow(ctx, `SELECT date >= $1 FROM cash.day_over FOR SHARE`, c.BusinessDate).Scan(&over); err != nil {
		return err
	}
	if over {
		return errDayClosed
	}
	if err := organisation.OpenOffice(ctx, tx, "office_id", office); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO cash.vault (office_id) VALUES ($1) ON CONFLICT DO NOTHING`, office); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT coalesce(closed_day >= $2, false) FROM cash.vault WHERE office_id = $1 FOR `+how, office, c.BusinessDate).Scan(&over); err != nil {
		return err
	}
	if over {
		return errDayClosed
	}
	return nil
}

// vault gives the vault of an office. When a currency is used there the first
// time, it begins with what the books say, for example from the opening
// balances. So this runs before anything is booked.
func vault(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, currencies ...money.Currency) (place, error) {
	v := vaultOf(office)
	for _, currency := range currencies {
		added, err := tx.Exec(ctx, `INSERT INTO cash.balance (place_id, currency) VALUES ($1, $2) ON CONFLICT DO NOTHING`, v.id, currency.Code())
		if err != nil {
			return v, err
		}
		if added.RowsAffected() == 0 {
			continue
		}
		books, err := inBooks(ctx, tx, office, currency)
		if err != nil {
			return v, err
		}
		if books.IsPositive() {
			if _, _, err := v.book(ctx, tx, c, line{kind: coreapi.CashLineStart, source: "cash.start", amount: books}); err != nil {
				return v, err
			}
		}
	}
	return v, nil
}

func inBooks(ctx context.Context, q database.Querier, office uuid.UUID, currency money.Currency) (money.Amount, error) {
	account, err := ledger.AccountFor(ctx, q, ledger.CashAtVault)
	if err != nil {
		return money.Amount{}, err
	}
	books, err := ledger.Holds(ctx, q, account, office, currency.Code())
	if err != nil {
		return money.Amount{}, err
	}
	return money.FromDecimal(books, currency)
}

// books writes one entry: debit takes the amount, credit gives it.
func books(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, source string, id uuid.UUID, a money.Amount, debit, credit uuid.UUID) error {
	_, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: id, Office: office,
		Lines: []ledger.Line{{Office: office, Account: debit, Debit: a}, {Office: office, Account: credit, Credit: a}}})
	return err
}

// moves tells the rules for checkers how much this is. Without a rate, an
// amount in another currency counts as larger than every limit.
func moves(ctx context.Context, q database.Querier, c change.Record, amounts ...money.Amount) error {
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return err
	}
	sum := decimal.Zero
	for _, a := range amounts {
		if a.IsZero() {
			continue
		}
		if a.Currency().Code() != i.GroupCurrency {
			sum = change.Unvalued
			break
		}
		sum = sum.Add(a.Decimal())
	}
	c.Moves(sum)
	return nil
}

// kinds holds the notes and coins of each currency.
type kinds map[string]coreapi.Currency

func currencies(ctx context.Context, q database.Querier) (kinds, []coreapi.CashMoney, error) {
	list, err := organisation.Currencies(ctx, q)
	all, active := kinds{}, []coreapi.CashMoney{}
	for _, c := range list {
		all[c.Code] = c
		if c.Status == coreapi.CurrencyStatusActive {
			active = append(active, coreapi.CashMoney{Code: c.Code, Notes: largestFirst(c.Notes, c.Decimals), Decimals: c.Decimals})
		}
	}
	return all, active, err
}

// largestFirst writes notes and coins as people do: 200, and 0.50.
func largestFirst(notes []string, decimals int) []string {
	list, out := make([]decimal.Decimal, len(notes)), make([]string, len(notes))
	for n, note := range notes {
		list[n] = decimal.RequireFromString(note)
	}
	slices.SortFunc(list, func(a, b decimal.Decimal) int { return b.Cmp(a) })
	for n, d := range list {
		if d.IsInteger() {
			out[n] = d.String()
		} else {
			out[n] = d.StringFixed(int32(decimals))
		}
	}
	return out
}

func (k kinds) of(code string) (money.Currency, error) {
	c, known := k[code]
	if !known {
		return money.Currency{}, httpapi.Wrong("currency", "currency_not_active", "this currency is not active yet")
	}
	return money.NewCurrency(code, c.Decimals, money.Rounding(c.Rounding))
}

// write gives an amount of the database with the decimals of its currency.
func (k kinds) write(code string, texts ...*string) error {
	currency, err := k.of(code)
	if err != nil {
		return err
	}
	for _, t := range texts {
		a, err := parse(*t, currency)
		if err != nil {
			return err
		}
		*t = a.String()
	}
	return nil
}

// sum adds up notes and coins. They must be those of the currency.
func (k kinds) sum(field, code string, notes coreapi.CashNotes) (money.Amount, error) {
	currency, err := k.of(code)
	if err != nil {
		return money.Amount{}, err
	}
	total, seen := decimal.Zero, map[string]bool{}
	for name, pieces := range notes {
		value, err := money.ParseDecimal(name)
		if err != nil || !slices.ContainsFunc(k[code].Notes, func(n string) bool { return decimal.RequireFromString(n).Equal(value) }) || seen[value.String()] {
			return money.Amount{}, httpapi.Wrong(field, "not_a_note", fmt.Sprintf("%s has no note or coin of %s", code, name))
		}
		seen[value.String()] = true
		total = total.Add(value.Mul(decimal.NewFromInt(int64(pieces))))
	}
	a, err := money.FromDecimal(total, currency)
	if err != nil {
		return a, httpapi.Wrong(field, "amount_wrong", "this is too much")
	}
	return a, nil
}

// some reads an amount above zero in a currency that is in use.
func some(ctx context.Context, q database.Querier, at, code, text string) (money.Amount, error) {
	currency, err := organisation.ActiveCurrency(ctx, q, at+"currency", code)
	if err != nil {
		return money.Amount{}, err
	}
	a, err := money.Parse(text, currency)
	if err != nil || !a.IsPositive() {
		return a, httpapi.Wrong(at+"amount", "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	return a, payable(ctx, q, at+"amount", a)
}

// Step gives the smallest amount that notes and coins of a currency can pay, or
// nothing.
func Step(ctx context.Context, q database.Querier, code string) (*decimal.Decimal, error) {
	list, err := organisation.Currencies(ctx, q)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if c.Code == code && c.CashStep != nil {
			step, err := decimal.NewFromString(*c.CashStep)
			return &step, err
		}
	}
	return nil, nil
}

// NotPayable is the problem of an amount for which there are no coins.
func NotPayable(field, code string, step decimal.Decimal) error {
	return httpapi.Wrong(field, "cash_step", "cash in "+code+" goes in steps of "+step.String())
}

// payable refuses what cannot be paid with notes and coins.
func payable(ctx context.Context, q database.Querier, field string, a money.Amount) error {
	step, err := Step(ctx, q, a.Currency().Code())
	if err == nil && step != nil && !a.Decimal().Mod(*step).IsZero() {
		err = NotPayable(field, a.Currency().Code(), *step)
	}
	return err
}

// told is an amount for the second person and the audit trail.
func told(a money.Amount) string { return a.Currency().Code() + " " + a.String() }
