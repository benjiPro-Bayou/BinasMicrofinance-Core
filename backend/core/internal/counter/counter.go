// Package counter serves clients who stand at a counter: cash and cheques in,
// cash out, money to another account, and the first deposit of a new account.
// Each payment changes the drawer, the account and the ledger together and
// gives a receipt. A small withdrawal needs no second person; what goes out
// that way stands on a list that somebody else reads every day.
package counter

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// How the audit trail calls the records.
const (
	PaymentRecord = "counter.payment"
	RuleRecord    = "counter.rule"
	ChequeRecord  = "counter.cheque"
	readingRecord = "counter.reading"
)

func Actions() []action.Definition {
	see := []action.Name{"counter.payment.view"}
	pays := append(slices.Clone(see), "cash.counter.view", "organisation.payment_type.view")
	office := []action.Name{"organisation.office.view"}
	return []action.Definition{
		{Name: "counter.payment.view", Kind: action.View, Text: "Find accounts at the counter and see the payments of an office", Needs: office},
		{Name: "counter.deposit.make", Kind: action.Money, Text: "Take in money from a client", Needs: pays},
		{Name: "counter.withdrawal.make", Kind: action.Money, Check: action.Small, Text: "Pay cash to a client", Needs: pays},
		{Name: "counter.loan.make", Kind: action.Money, Text: "Take a loan payment in cash", Needs: pays},
		{Name: "counter.transfer.make", Kind: action.Money, Text: "Move money to another account for a client at the counter", Needs: pays},
		{Name: "counter.opening.make", Kind: action.Money, Text: "Open an account with a first deposit in cash", Needs: append(slices.Clone(pays), "clients.client.view", "accounts.account.view")},
		{Name: "counter.payment.undo", Kind: action.Money, Text: "Take back a payment of today", Needs: pays},
		{Name: "counter.rule.view", Kind: action.View, Text: "See up to which amounts the counter works on its own", Needs: office},
		{Name: "counter.rule.save", Kind: action.Change, Text: "Say up to which amounts the counter works on its own", Needs: []action.Name{"counter.rule.view"}},
		{Name: "counter.unchecked.view", Kind: action.View, Text: "See the daily list of withdrawals without a second person", Needs: office},
		// Whoever reads the list is the second person.
		{Name: "counter.unchecked.read", Kind: action.Change, Check: action.Apart, Text: "Read and confirm the daily list of withdrawals without a second person", Needs: []action.Name{"counter.unchecked.view"}},
		{Name: "counter.cheque.view", Kind: action.View, Text: "See the cheques that clients paid in", Needs: office},
		{Name: "counter.cheque.end", Kind: action.Money, Text: "Say that a cheque was paid or came back", Needs: []action.Name{"counter.cheque.view"}},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var (
	errIdentity  = httpapi.Wrong("seen", "identity_missing", "compare the ID paper and the signature first")
	errElsewhere = problem("elsewhere_too_much", "a client of another branch cannot take out so much here today")
	errNotToday  = problem("not_today", "only a payment of today is taken back at the counter")
	errNotHere   = problem("other_counter", "this payment was made in another office")
	errUndone    = problem("already_undone", "this was taken back already")
	errCheque    = problem("cheque_payment", "end the cheque; that takes the money back")
	errOwnList   = problem("own_payments", "one of these payments is your own, so somebody else reads the list")
)

// Module serves clients with the savings module of the whole program, which
// alone takes no cash.
type Module struct {
	Accounts *accounts.Module
	Loans    *loans.Module
	// Sent is what a client sent to other banks from counters of other
	// branches on this day.
	Sent func(ctx context.Context, q database.Querier, client uuid.UUID, currency string, on day.Date) (decimal.Decimal, error)
}

// at is one counter while it serves one client.
type at struct {
	cash.Desk
	book accounts.Module
	rule rule
	sent func(ctx context.Context, q database.Querier, client uuid.UUID, currency string, on day.Date) (decimal.Decimal, error)
}

// Place is the counter where a payment to another bank was asked for.
type Place = cash.Desk

// Sends gets the counter and the client ready for money that another module
// sends out of the institution.
func (m *Module) Sends(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, text string) (Place, accounts.Brief, error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return Place{}, accounts.Brief{}, err
	}
	ctx = reach.Without(ctx) // every branch serves every client
	b, err := d.serve(ctx, tx, id)
	if err != nil {
		return Place{}, b, err
	}
	amount, err := wants(text)
	if err == nil {
		_, err = d.goesOut(ctx, tx, c, b, amount)
	}
	return d.Desk, b, err
}

func (m *Module) desk(ctx context.Context, tx pgx.Tx, c change.Record) (d at, err error) {
	if d.Desk, err = cash.AtDesk(ctx, tx, c); err != nil {
		return d, err
	}
	if err := reach.Check(ctx, d.Office); err != nil {
		return d, err
	}
	c.ServedAt(d.Office)
	d.sent = m.Sent
	d.book = *m.Accounts
	d.book.Counter = d.Office
	d.book.Cash = func(ctx context.Context, tx pgx.Tx, _ change.Record, p *accounts.Payment) (uuid.UUID, error) {
		p.Office = d.Office
		return ledger.AccountFor(ctx, tx, ledger.CashWithTellers)
	}
	d.rule, err = ruleAt(ctx, tx, d.Office)
	return d, err
}

// clientLock keeps other payments of a client at any counter waiting, so that
// two at the same moment cannot pass an amount together.
const clientLock = 7310063

// serve reads the account of the client who stands there.
func (d at) serve(ctx context.Context, tx pgx.Tx, id uuid.UUID) (accounts.Brief, error) {
	list, err := accounts.Briefs(ctx, tx, []uuid.UUID{id})
	if err != nil {
		return accounts.Brief{}, err
	}
	b, there := list[id]
	if !there {
		return b, record.NotFound
	}
	_, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::integer, hashtext($2::text))`, clientLock, b.Client.String())
	return b, err
}

func (d at) away(b accounts.Brief) bool { return b.Office != d.Office }

// goesOut checks what a client of another branch can take out here.
func (d at) goesOut(ctx context.Context, q database.Querier, c change.Record, b accounts.Brief, amount decimal.Decimal) (today, error) {
	t, err := takenBy(ctx, q, b.Client, b.Currency, c.BusinessDate)
	if err == nil && d.sent != nil {
		sent, wrong := d.sent(ctx, q, b.Client, b.Currency, c.BusinessDate)
		t.elsewhere, err = t.elsewhere.Add(sent), wrong
	}
	if err == nil && d.away(b) && (b.Currency != d.rule.currency || t.elsewhere.Add(amount).GreaterThan(d.rule.elsewhere)) {
		err = errElsewhere
	}
	return t, err
}

// cashType is how the back office calls cash.
func cashType(ctx context.Context, q database.Querier) (uuid.UUID, error) {
	list, err := organisation.PaymentTypes(ctx, q)
	if err != nil {
		return uuid.Nil, err
	}
	n := slices.IndexFunc(list, func(t coreapi.PaymentType) bool {
		return t.IsCash && t.Status == coreapi.PaymentTypeStatusActive
	})
	if n < 0 {
		return uuid.Nil, problem("no_cash_type", "the back office has to add a payment type for cash first")
	}
	return list[n].Id, nil
}

// wants reads the amount. The accounts check it again with their currency.
func wants(text string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(text)
	if err == nil && !d.IsPositive() {
		err = httpapi.Wrong("amount", "field_wrong", "this must be more than zero")
	}
	return d, err
}

// words brings a free text in order; an empty one is none.
func words(fields map[string]**string) error {
	for name, t := range fields {
		if *t == nil || **t == "" {
			*t = nil
		} else if err := record.Texts(map[string]*string{name: *t}); err != nil {
			return err
		}
	}
	return nil
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}

// receiver finds who gets the money: the account that was chosen, or what a
// search for an alias found. The receipt then shows the alias in place of the
// account, and the owner of an extra number reads who paid.
type receiver struct {
	account uuid.UUID
	through *string
	note    *string
	extra   *aliases.Extra
}

func receives(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, field string, account, alias *uuid.UUID, note *string) (r receiver, err error) {
	r.note = note
	if (account == nil) == (alias == nil) {
		return r, httpapi.Wrong(field, "field_missing", "choose an account or search for an alias")
	}
	if account != nil {
		r.account = *account
		return r, nil
	}
	f, err := aliases.Use(ctx, tx, keys, c.Actor.ID, *alias)
	if err != nil {
		return r, err
	}
	if f.Account == uuid.Nil {
		return r, httpapi.Wrong("alias_id", "alias_other_bank", "this alias belongs to another bank; send a payment to another bank")
	}
	through := f.Through()
	r.account, r.through = f.Account, &through
	if r.extra, err = f.Extra(ctx, tx); err == nil && r.extra != nil {
		r.note = r.extra.Note(note)
	}
	return r, err
}

func (r receiver) paid(ctx context.Context, tx pgx.Tx, c change.Record, entry uuid.UUID, amount decimal.Decimal) error {
	if r.extra == nil {
		return nil
	}
	return r.extra.Paid(ctx, tx, c, entry, amount)
}

func (m *Module) Deposit(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.CounterDeposit) (out coreapi.CounterDone, err error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	return d.deposit(ctx, tx, keys, c, in)
}

func (d at) deposit(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.CounterDeposit) (out coreapi.CounterDone, err error) {
	if err := words(map[string]**string{"person": &in.Person, "note": &in.Note}); err != nil {
		return out, err
	}
	ctx = reach.Without(ctx) // every branch takes money for every client
	to, err := receives(ctx, tx, keys, c, "account_id", in.AccountId, in.AliasId, in.Note)
	if err != nil {
		return out, err
	}
	b, err := d.serve(ctx, tx, to.account)
	if err != nil {
		return out, err
	}
	p := payment{kind: coreapi.CounterPaidIn, brief: b, cash: in.Cheque == nil, person: in.Person, note: to.note, cheque: in.Cheque, through: to.through}
	if p.amount, err = wants(in.Amount); err != nil {
		return out, err
	}
	form := coreapi.DepositInput{Amount: in.Amount, Note: to.note}
	if in.Cheque == nil {
		form.PaymentTypeId, err = cashType(ctx, tx)
	} else {
		form.PaymentTypeId, form.Reference = in.Cheque.PaymentTypeId, &in.Cheque.Number
		err = fits(ctx, tx, b, in.Cheque)
	}
	if err != nil {
		return out, err
	}
	if p.booked, err = d.book.Deposit(ctx, tx, c, b.ID, form); err != nil {
		return out, err
	}
	if err := to.paid(ctx, tx, c, p.booked.EntryId, p.amount); err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, p)
}

func (m *Module) Withdraw(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.CounterWithdrawal) (out coreapi.CounterDone, err error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if !in.Seen {
		return out, errIdentity
	}
	if err := words(map[string]**string{"note": &in.Note}); err != nil {
		return out, err
	}
	ctx = reach.Without(ctx)
	b, err := d.serve(ctx, tx, in.AccountId)
	if err != nil {
		return out, err
	}
	p := payment{kind: coreapi.CounterPaidOut, brief: b, cash: true, note: in.Note, signed: value(in.SignedBy)}
	if p.amount, err = wants(in.Amount); err != nil {
		return out, err
	}
	taken, err := d.goesOut(ctx, tx, c, b, p.amount)
	if err != nil {
		return out, err
	}
	if err := c.Small(b.Currency == d.rule.currency && taken.alone.Add(p.amount).LessThanOrEqual(d.rule.alone)); err != nil {
		return out, err
	}
	form := coreapi.WithdrawalInput{Amount: in.Amount, Note: in.Note, OrderId: in.OrderId, SignedBy: in.SignedBy}
	if form.PaymentTypeId, err = cashType(ctx, tx); err != nil {
		return out, err
	}
	if p.booked, err = d.book.Withdraw(ctx, tx, c, b.ID, form); err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, p)
}

func (m *Module) Transfer(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.CounterTransfer) (out coreapi.CounterDone, err error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if !in.Seen {
		return out, errIdentity
	}
	if err := words(map[string]**string{"note": &in.Note}); err != nil {
		return out, err
	}
	ctx = reach.Without(ctx)
	b, err := d.serve(ctx, tx, in.AccountId)
	if err != nil {
		return out, err
	}
	to, err := receives(ctx, tx, keys, c, "to_id", in.ToId, in.AliasId, in.Note)
	if err != nil {
		return out, err
	}
	p := payment{kind: coreapi.CounterMoved, brief: b, to: &to.account, note: to.note, signed: value(in.SignedBy), through: to.through}
	if p.amount, err = wants(in.Amount); err != nil {
		return out, err
	}
	if _, err := d.goesOut(ctx, tx, c, b, p.amount); err != nil {
		return out, err
	}
	if p.booked, err = d.book.Transfer(ctx, tx, c, b.ID, coreapi.TransferInput{Amount: in.Amount, ToId: to.account, Note: to.note, OrderId: in.OrderId, SignedBy: in.SignedBy}); err != nil {
		return out, err
	}
	if err := to.paid(ctx, tx, c, p.booked.EntryId, p.amount); err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, p)
}

// Open opens an account for a client of the own offices, with the rules of the
// back office, and takes the first deposit.
func (m *Module) Open(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CounterOpening) (out coreapi.CounterDone, err error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	if err := words(map[string]**string{"note": &in.Note}); err != nil {
		return out, err
	}
	if _, err := d.book.Open(ctx, tx, c, id, in.Account); err != nil {
		return out, err
	}
	b, err := d.serve(ctx, tx, id)
	if err != nil {
		return out, err
	}
	p := payment{kind: coreapi.CounterPaidIn, brief: b, cash: true, note: in.Note}
	if p.amount, err = wants(in.Amount); err != nil {
		return out, err
	}
	form := coreapi.DepositInput{Amount: in.Amount, Note: in.Note}
	if form.PaymentTypeId, err = cashType(ctx, tx); err != nil {
		return out, err
	}
	if p.booked, err = d.book.Deposit(ctx, tx, c, id, form); err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, p)
}

// Undo takes back a payment of today. Its cash goes back through the drawer of
// whoever asks for it, in the office where it was paid.
func (m *Module) Undo(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CounterUndoing) (out coreapi.CounterDone, err error) {
	d, err := m.desk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	first, err := one(ctx, tx, id)
	if err != nil {
		return out, err
	}
	switch {
	case first.Office != d.Office:
		return out, errNotHere
	case first.Undoes != nil:
		return out, problem("not_undoable", "this payment took back another one")
	case first.Date != c.BusinessDate:
		return out, errNotToday
	case first.Kind == coreapi.CounterPaidIn && !first.Cash:
		return out, errCheque
	}
	return m.takeBack(reach.Without(ctx), tx, c, d, first, in.Reason)
}

func (m *Module) takeBack(ctx context.Context, tx pgx.Tx, c change.Record, d at, first row, reason string) (out coreapi.CounterDone, err error) {
	if first.Kind == coreapi.CounterLoanPaid {
		return m.giveBack(ctx, tx, c, d, first, reason)
	}
	b, err := d.serve(ctx, tx, first.Account)
	if err != nil {
		return out, err
	}
	p := payment{kind: first.Kind, brief: b, to: first.To, cash: first.Cash, amount: first.Amount.Neg(), note: &reason, undoes: &first}
	if p.booked, err = d.book.Undo(ctx, tx, c, first.ID, coreapi.AccountUndoing{Reason: reason}); err != nil {
		return out, err
	}
	return d.keep(ctx, tx, c, p)
}

// Join hears of every payment that is taken back, also in the back office, so
// that the lists of the counter know it.
func (m *Module) Join(a *accounts.Module, l *loans.Module) {
	m.Accounts, m.Loans = a, l
	a.Undone = append(a.Undone, func(ctx context.Context, tx pgx.Tx, c change.Record, entry, by uuid.UUID) error {
		list, err := rows(ctx, tx, `p.id = $1`, entry)
		if err != nil || len(list) == 0 {
			return err
		}
		if list[0].ChequeState != nil && *list[0].ChequeState == coreapi.ChequeWaiting {
			return errCheque
		}
		done, err := tx.Exec(ctx, `INSERT INTO counter.undone (payment_id, by_id, change_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, entry, by, c.ID)
		if err == nil && done.RowsAffected() == 0 {
			err = errUndone
		}
		return err
	})
}
