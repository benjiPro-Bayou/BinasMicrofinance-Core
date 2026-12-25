// Package shares keeps the member shares of clients: what they bought, what
// they gave back, and the dividends. Shares are paid from a savings account of
// the client, and dividends go to it. The ledger keeps what was paid for them.
package shares

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	see := []action.Name{"shares.account.view"}
	return []action.Definition{
		{Name: "shares.account.view", Kind: action.View, Text: "Find and see share accounts", Needs: []action.Name{"organisation.office.view", "clients.client.view"}},
		{Name: "shares.account.save", Kind: action.Change, Text: "Choose the savings account that belongs to a share account", Needs: see},
		{Name: "shares.trade.make", Kind: action.Money, Text: "Sell shares to a client and take them back", Needs: see},
		{Name: "shares.trade.undo", Kind: action.Money, Text: "Take back a wrong purchase or return of shares", Needs: see},
		{Name: "shares.dividend.view", Kind: action.View, Text: "See dividends and what they cost", Needs: []action.Name{"products.product.view"}},
		{Name: "shares.dividend.declare", Kind: action.Money, Text: "Declare a dividend, and end it before it is worked out", Needs: []action.Name{"shares.dividend.view", "ledger.account.view"}},
	}
}

// Record and DividendRecord are names in the audit trail.
const (
	Record         = "shares.account"
	DividendRecord = "shares.dividend"
	// lateDays: a wrong purchase is taken back at most so many days later.
	lateDays = 31
)

// Module pays through the accounts of clients.
type Module struct{ Accounts *accounts.Module }

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

type account struct {
	id, client, office, product, money uuid.UUID
	control                            uuid.UUID // where the ledger keeps what was paid for them
	number, currency                   string
	status                             coreapi.ShareStatus
	shares                             int64
	openedOn                           day.Date
	closedOn                           *day.Date
	version                            int
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]account, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.client_id, a.office_id, a.product_id, a.money_id, a.control_id, a.number, a.currency, a.status, a.shares, a.opened_on, a.closed_on, a.version FROM shares.account a `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a account, err error) {
		return a, r.Scan(&a.id, &a.client, &a.office, &a.product, &a.money, &a.control, &a.number, &a.currency, &a.status, &a.shares, &a.openedOn, &a.closedOn, &a.version)
	})
}

// hold reads an account that nobody else changes until the transaction ends.
func hold(ctx context.Context, tx pgx.Tx, id uuid.UUID) (account, error) {
	list, err := read(ctx, tx, `WHERE a.id = $1 FOR UPDATE`, id)
	if err != nil {
		return account{}, err
	}
	if len(list) == 0 {
		return account{}, record.NotFound
	}
	return list[0], reach.Check(ctx, list[0].office)
}

type lot struct {
	id       uuid.UUID
	boughtOn day.Date
	left     int64
	paid     decimal.Decimal
}

func lots(ctx context.Context, q database.Querier, account uuid.UUID) ([]lot, error) {
	rows, err := q.Query(ctx, `SELECT id, bought_on, left_over, paid FROM shares.lot WHERE account_id = $1 AND left_over > 0 ORDER BY bought_on, id`, account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (l lot, err error) { return l, r.Scan(&l.id, &l.boughtOn, &l.left, &l.paid) })
}

// free counts the shares that can go back on a day, and says when more can.
func free(list []lot, lock int, today day.Date) (n int64, next *day.Date) {
	for _, l := range list {
		if from := l.boughtOn.Add(lock); !today.Before(from) {
			n += l.left
		} else if next == nil || from.Before(*next) {
			next = &from
		}
	}
	return n, next
}

func whole(n int64) decimal.Decimal { return decimal.NewFromInt(n) }

// trade is one purchase or return, while it is put together.
type trade struct {
	id      uuid.UUID
	kind    coreapi.ShareMove
	terms   products.ShareTerms
	shares  int64
	amount  decimal.Decimal
	charges decimal.Decimal
	lines   []ledger.Line
	note    string
	err     error
}

// put books an amount: above zero is a credit.
func (t *trade) put(office, account, customer uuid.UUID, amount decimal.Decimal) {
	if amount.IsZero() {
		return
	}
	l := ledger.Line{Office: office, Account: account, Customer: customer}
	a, err := money.FromDecimal(amount.Abs(), t.terms.Currency)
	if err != nil && t.err == nil {
		t.err = err
	}
	if amount.IsNegative() {
		l.Debit = a
	} else {
		l.Credit = a
	}
	t.lines = append(t.lines, l)
}

// charge takes the charges of a product with their taxes.
func (t *trade) charge(office uuid.UUID, when ...string) {
	for _, ch := range t.terms.Charges {
		if !slices.Contains(when, ch.When) || ch.Currency != t.terms.Currency.Code() {
			continue
		}
		cost, taxes, all := ch.Cost(t.terms.Rounding, t.amount)
		t.put(office, ch.Income, uuid.Nil, cost)
		for n, tax := range ch.Taxes.Client {
			t.put(office, tax.To, uuid.Nil, taxes[n])
		}
		t.own(office, ch.Taxes.Own, cost)
		t.charges = t.charges.Add(all)
	}
}

// own books the taxes that the institution pays.
func (t *trade) own(office uuid.UUID, list []products.Tax, on decimal.Decimal) {
	for _, tax := range list {
		amount := t.terms.Rounding.Percent(on, tax.Percent)
		t.put(office, tax.From, uuid.Nil, amount.Neg())
		t.put(office, tax.To, uuid.Nil, amount)
	}
}

func (t trade) text(d decimal.Decimal) string {
	return d.StringFixed(int32(t.terms.Currency.Decimals()))
}

func begin(ctx context.Context, tx pgx.Tx, c change.Record, product uuid.UUID, kind coreapi.ShareMove, n int64, note *string) (*trade, error) {
	t := &trade{kind: kind, shares: n}
	if note != nil && *note != "" {
		if err := record.Texts(map[string]*string{"note": note}); err != nil {
			return nil, err
		}
		t.note = *note
	}
	var err error
	if t.id, err = uuid.NewV7(); err != nil {
		return nil, err
	}
	if t.terms, err = products.SharesOf(ctx, tx, product, c.BusinessDate); err != nil {
		return nil, err
	}
	if t.terms.Product == uuid.Nil {
		return nil, httpapi.Wrong("product_id", "item_not_active", "this product does not count today")
	}
	if t.amount = t.terms.Rounding.Round(t.terms.Price.Mul(whole(n))); !t.amount.IsPositive() {
		return nil, httpapi.Wrong("shares", "too_little", "these shares are worth less than the smallest coin")
	}
	return t, nil
}

// pay books the trade together with the money of the client.
func (m *Module) pay(ctx context.Context, tx pgx.Tx, c change.Record, a account, t *trade, amount decimal.Decimal, signed *[]uuid.UUID, what string) (ledger.Booked, error) {
	if t.err != nil {
		return ledger.Booked{}, t.err
	}
	if err := ledger.Moves(ctx, tx, c, a.currency, amount.Abs()); err != nil {
		return ledger.Booked{}, err
	}
	return m.Accounts.Book(ctx, tx, c, accounts.Other{Account: a.money, Kind: coreapi.MoveShares, Amount: amount, Source: "shares." + string(t.kind), SourceID: t.id, Lines: t.lines, Signed: signed, What: what, Note: t.note})
}

func (a account) moves(ctx context.Context, tx pgx.Tx, c change.Record, t *trade, entry uuid.UUID, value day.Date, undoes *uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO shares.movement (id, account_id, entry_id, kind, shares, price, amount, charges, business_date, value_on, note, undoes, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, nullif($11, ''), $12, $13)`, t.id, a.id, entry, t.kind, t.shares, t.terms.Price, t.amount, t.charges, c.BusinessDate, value, t.note, undoes, c.ID)
	return err
}

// save writes the number of shares, and ends an account without any.
func (a *account) save(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if a.shares == 0 {
		a.status, a.closedOn = coreapi.ShareClosed, &c.BusinessDate
		if err := ledger.CloseCustomer(ctx, tx, a.id); err != nil {
			return err
		}
	}
	a.version++
	_, err := tx.Exec(ctx, `UPDATE shares.account SET client_id = $2, office_id = $3, money_id = $4, status = $5, shares = $6, closed_on = $7, version = $8, change_id = $9 WHERE id = $1`,
		a.id, a.client, a.office, a.money, a.status, a.shares, a.closedOn, a.version, c.ID)
	return err
}

func (a account) told(ctx context.Context, tx pgx.Tx, c change.Record, more map[string]any) error {
	names, err := clients.Shorts(ctx, tx, []uuid.UUID{a.client})
	if err != nil {
		return err
	}
	more["name"], more["number"], more["shares now"] = names[a.client].Name, a.number, a.shares
	return audit.Changed(ctx, tx, c, audit.Line{Record: Record, ID: a.id, Office: a.office, New: more})
}

func (a account) tells(ctx context.Context, tx pgx.Tx, c change.Record, t *trade, what string) error {
	out := map[string]any{"what": what, "shares": max(t.shares, -t.shares), "price": t.terms.Price.String(), "amount": a.currency + " " + t.text(t.amount)}
	if t.charges.IsPositive() {
		out["charges"] = a.currency + " " + t.text(t.charges)
	}
	if t.note != "" {
		out["note"] = t.note
	}
	return a.told(ctx, tx, c, out)
}

func (t *trade) answer(a account, b ledger.Booked) coreapi.ShareBooked {
	return coreapi.ShareBooked{MovementId: t.id, EntryId: b.ID, Number: b.Number, Shares: a.shares, Amount: t.text(t.amount), Charges: t.text(t.charges)}
}

// issue counts shares that go to a client or come back. Never more are with
// clients than the product can issue.
func issue(ctx context.Context, tx pgx.Tx, t products.ShareTerms, n int64) error {
	var all int64
	if _, err := tx.Exec(ctx, `INSERT INTO shares.issued (product_id, shares) VALUES ($1, 0) ON CONFLICT DO NOTHING`, t.Product); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `UPDATE shares.issued SET shares = shares + $2 WHERE product_id = $1 RETURNING shares`, t.Product, n).Scan(&all); err != nil {
		return err
	}
	if n > 0 && all > int64(t.ToIssue) {
		return httpapi.Wrong("shares", "too_much", fmt.Sprintf("only %d shares can still be issued", max(int64(t.ToIssue)-all+n, 0)))
	}
	return nil
}

// fits checks how many shares a client has afterwards.
func fits(t products.ShareTerms, n int64) error {
	switch {
	case t.Least > 0 && n < int64(t.Least):
		return httpapi.Wrong("shares", "too_little", fmt.Sprintf("a client has at least %d of these shares", t.Least))
	case t.Most > 0 && n > int64(t.Most):
		return httpapi.Wrong("shares", "too_much", fmt.Sprintf("a client has at most %d of these shares", t.Most))
	}
	return nil
}

// moneyAccount checks the savings account that pays for shares.
func moneyAccount(ctx context.Context, q database.Querier, id, client uuid.UUID, currency string) error {
	found, err := accounts.Briefs(ctx, q, []uuid.UUID{id})
	if err != nil {
		return err
	}
	return moneyIn(found, id, client, currency)
}

func moneyIn(found map[uuid.UUID]accounts.Brief, id, client uuid.UUID, currency string) error {
	b, there := found[id]
	if !there || b.Client != client || b.Kind != coreapi.AccountSavings || b.Currency != currency || b.Status == coreapi.AccountClosed || b.Status == coreapi.AccountWithdrawn {
		return httpapi.Wrong("money_account_id", "not_own_savings", "choose an open savings account of the same client in the same currency")
	}
	return nil
}

func holder(ctx context.Context, q database.Querier, id uuid.UUID) (clients.Short, error) {
	found, err := clients.Shorts(ctx, q, []uuid.UUID{id})
	if err != nil {
		return clients.Short{}, err
	}
	s, there := found[id]
	if !there {
		return s, record.NotFound
	}
	return s, reach.Check(ctx, s.Office)
}

// Open makes a share account with its first shares.
func (m *Module) Open(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ShareOpening) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	client, err := holder(ctx, tx, in.ClientId)
	if err != nil {
		return 0, err
	}
	if client.Status != coreapi.ClientActive {
		return 0, httpapi.Wrong("client_id", "client_not_active", "this client is not active")
	}
	t, err := begin(ctx, tx, c, in.ProductId, coreapi.SharesBought, in.Shares, nil)
	if err != nil {
		return 0, err
	}
	a := account{id: id, client: in.ClientId, office: client.Office, product: in.ProductId, money: in.MoneyAccountId, control: t.terms.Equity, number: "-", currency: t.terms.Currency.Code(), status: coreapi.ShareActive, openedOn: c.BusinessDate}
	var there bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM shares.account WHERE client_id = $1 AND product_id = $2 AND status = 'active')`, a.client, a.product).Scan(&there); err != nil {
		return 0, err
	}
	if there {
		return 0, problem("has_shares", "this client has an account for these shares already; buy more there")
	}
	if err := moneyAccount(ctx, tx, a.money, a.client, a.currency); err != nil {
		return 0, err
	}
	if !c.Trial() {
		if a.number, err = numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberShare, Record: id, Office: a.office, Product: t.terms.Code, Currency: a.currency}); err != nil {
			return 0, err
		}
	}
	if err := ledger.OpenCustomer(ctx, tx, c, ledger.CustomerAccount{ID: id, Account: t.terms.Equity, Office: a.office, Currency: a.currency}); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shares.account (id, number, client_id, office_id, product_id, currency, money_id, control_id, status, shares, opened_on, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active', $9, $10, 1, $11)`,
		id, a.number, a.client, a.office, a.product, a.currency, a.money, a.control, in.Shares, a.openedOn, c.ID); err != nil {
		return 0, err
	}
	_, err = m.buy(ctx, tx, c, &a, t, in.SignedBy, "opened", "purchase", "activation")
	return 1, err
}

func (m *Module) buy(ctx context.Context, tx pgx.Tx, c change.Record, a *account, t *trade, signed *[]uuid.UUID, what string, when ...string) (ledger.Booked, error) {
	if !t.terms.Open {
		return ledger.Booked{}, httpapi.Wrong("product_id", "item_not_active", "this product sells no more shares")
	}
	if err := fits(t.terms, a.shares+t.shares); err != nil {
		return ledger.Booked{}, err
	}
	if err := issue(ctx, tx, t.terms, t.shares); err != nil {
		return ledger.Booked{}, err
	}
	t.put(a.office, a.control, a.id, t.amount)
	t.charge(a.office, when...)
	b, err := m.pay(ctx, tx, c, *a, t, t.amount.Add(t.charges).Neg(), signed, "shares bought")
	if err != nil {
		return b, err
	}
	if err := a.moves(ctx, tx, c, t, b.ID, c.BusinessDate, nil); err != nil {
		return b, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shares.lot (id, account_id, bought_on, price, shares, left_over, paid) VALUES ($1, $2, $3, $4, $5, $5, $6)`, t.id, a.id, c.BusinessDate, t.terms.Price, t.shares, t.amount); err != nil {
		return b, err
	}
	a.shares += t.shares
	return b, a.tells(ctx, tx, c, t, what)
}

func (m *Module) active(ctx context.Context, tx pgx.Tx, id uuid.UUID) (account, error) {
	a, err := hold(ctx, tx, id)
	if err == nil && a.status == coreapi.ShareClosed {
		err = problem("account_over", "this account is closed")
	}
	return a, err
}

// Buy sells more shares to a client.
func (m *Module) Buy(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ShareTrade) (out coreapi.ShareBooked, err error) {
	a, err := m.active(ctx, tx, id)
	if err != nil {
		return out, err
	}
	who, err := holder(ctx, tx, a.client)
	if err != nil {
		return out, err
	}
	if who.Status != coreapi.ClientActive {
		return out, problem("client_not_active", "this client is not active")
	}
	t, err := begin(ctx, tx, c, a.product, coreapi.SharesBought, in.Shares, in.Note)
	if err != nil {
		return out, err
	}
	b, err := m.buy(ctx, tx, c, &a, t, in.SignedBy, "bought", "purchase")
	if err != nil {
		return out, err
	}
	return t.answer(a, b), a.save(ctx, tx, c)
}

// Sell takes shares back at the price of the day, the oldest first. When all
// of them go, the account ends.
func (m *Module) Sell(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ShareTrade) (out coreapi.ShareBooked, err error) {
	a, err := m.active(ctx, tx, id)
	if err != nil {
		return out, err
	}
	t, err := begin(ctx, tx, c, a.product, coreapi.SharesReturned, in.Shares, in.Note)
	if err != nil {
		return out, err
	}
	if in.Shares > a.shares {
		return out, httpapi.Wrong("shares", "too_much", fmt.Sprintf("the client has %d shares", a.shares))
	}
	list, err := lots(ctx, tx, id)
	if err != nil {
		return out, err
	}
	if n, next := free(list, t.terms.LockDays, c.BusinessDate); in.Shares > n {
		return out, problem("shares_locked", fmt.Sprintf("today %d shares can go back, more from %s on", n, next))
	}
	if left := a.shares - in.Shares; left > 0 && left < int64(t.terms.Least) {
		return out, fits(t.terms, left)
	}
	type use struct {
		lot    uuid.UUID
		shares int64
		paid   decimal.Decimal
	}
	var uses []use
	cost := decimal.Zero
	for left := in.Shares; left > 0; list = list[1:] {
		l := list[0]
		u := use{lot: l.id, shares: min(left, l.left), paid: l.paid}
		if u.shares < l.left {
			u.paid = t.terms.Rounding.Divide(l.paid.Mul(whole(u.shares)), whole(l.left))
		}
		uses, cost, left = append(uses, u), cost.Add(u.paid), left-u.shares
	}
	t.put(a.office, a.control, a.id, cost.Neg())
	if more := t.amount.Sub(cost); !more.IsZero() {
		if t.terms.Difference == uuid.Nil {
			return out, problem("account_missing", "the product has no account for price differences")
		}
		t.put(a.office, t.terms.Difference, uuid.Nil, more.Neg())
	}
	t.charge(a.office, "redeem")
	gets := t.amount.Sub(t.charges)
	if !gets.IsPositive() {
		return out, httpapi.Wrong("shares", "too_little", "the charges are more than these shares are worth")
	}
	b, err := m.pay(ctx, tx, c, a, t, gets, nil, "shares given back")
	if err != nil {
		return out, err
	}
	t.shares = -t.shares
	if err := a.moves(ctx, tx, c, t, b.ID, c.BusinessDate, nil); err != nil {
		return out, err
	}
	for _, u := range uses {
		if _, err := tx.Exec(ctx, `UPDATE shares.lot SET left_over = left_over - $2, paid = paid - $3 WHERE id = $1`, u.lot, u.shares, u.paid); err != nil {
			return out, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO shares.lot_use (movement_id, lot_id, shares, paid) VALUES ($1, $2, $3, $4)`, t.id, u.lot, u.shares, u.paid); err != nil {
			return out, err
		}
	}
	if err := issue(ctx, tx, t.terms, t.shares); err != nil {
		return out, err
	}
	a.shares += t.shares
	if err := a.tells(ctx, tx, c, t, "given back"); err != nil {
		return out, err
	}
	return t.answer(a, b), a.save(ctx, tx, c)
}

// Undo takes back the newest purchase or return of an account.
func (m *Module) Undo(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountUndoing) (out coreapi.ShareBooked, err error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return out, err
	}
	var of, entry uuid.UUID
	var booked, value day.Date
	t := &trade{note: in.Reason}
	err = tx.QueryRow(ctx, `SELECT account_id, entry_id, kind, shares, price, amount, charges, business_date, value_on FROM shares.movement WHERE id = $1`, id).
		Scan(&of, &entry, &t.kind, &t.shares, &t.terms.Price, &t.amount, &t.charges, &booked, &value)
	if err == pgx.ErrNoRows {
		return out, record.NotFound
	} else if err != nil {
		return out, err
	}
	a, err := m.active(ctx, tx, of)
	if err != nil {
		return out, err
	}
	price := t.terms.Price
	if t.terms, err = products.SharesOf(ctx, tx, a.product, c.BusinessDate); err != nil {
		return out, err
	}
	t.terms.Price = price
	if t.id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	var newest, done, counted bool
	if err := tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM shares.movement m WHERE m.account_id = $2 AND m.id > $1 AND m.undoes IS NULL AND NOT EXISTS (SELECT FROM shares.movement u WHERE u.undoes = m.id)),
			EXISTS (SELECT FROM shares.movement WHERE undoes = $1 OR id = $1 AND (undoes IS NOT NULL OR kind = 'opening')),
			EXISTS (SELECT FROM shares.dividend WHERE product_id = $3 AND status IN ('paying', 'paid') AND until_on >= $4)`, id, of, a.product, value).Scan(&newest, &done, &counted); err != nil {
		return out, err
	}
	switch {
	case done:
		return out, problem("already_undone", "this was taken back already")
	case !newest:
		return out, problem("not_newest", "only the newest purchase or return is taken back")
	case booked.Before(c.BusinessDate.Add(-lateDays)):
		return out, problem("too_old", fmt.Sprintf("this is more than %d days ago", lateDays))
	case counted:
		return out, problem("dividend_counted", "a dividend was paid with these shares already")
	}
	if err := ledger.Moves(ctx, tx, c, a.currency, t.amount); err != nil {
		return out, err
	}
	back, err := m.Accounts.TakeBack(ctx, tx, c, entry, in.Reason)
	if err != nil {
		return out, err
	}
	t.shares = -t.shares
	if t.kind == coreapi.SharesBought {
		_, err = tx.Exec(ctx, `UPDATE shares.lot SET left_over = 0, paid = 0 WHERE id = $1`, id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE shares.lot l SET left_over = l.left_over + u.shares, paid = l.paid + u.paid FROM shares.lot_use u WHERE u.movement_id = $1 AND l.id = u.lot_id`, id)
	}
	if err != nil {
		return out, err
	}
	if err := issue(ctx, tx, t.terms, t.shares); err != nil {
		return out, err
	}
	if err := a.moves(ctx, tx, c, t, back.EntryId, value, &id); err != nil {
		return out, err
	}
	a.shares += t.shares
	if err := a.tells(ctx, tx, c, t, "taken back"); err != nil {
		return out, err
	}
	return t.answer(a, ledger.Booked{ID: back.EntryId, Number: back.Number}), a.save(ctx, tx, c)
}

// SetMoney chooses another savings account. Dividends that waited for one are
// tried again tonight.
func (m *Module) SetMoney(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.ShareAccountInput) (int, error) {
	a, err := hold(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if a.version != in.Version {
		return 0, record.Changed
	}
	if err := moneyAccount(ctx, tx, in.MoneyAccountId, a.client, a.currency); err != nil {
		return 0, err
	}
	a.money = in.MoneyAccountId
	a.version++
	if _, err := tx.Exec(ctx, `UPDATE shares.account SET money_id = $2, version = $3, change_id = $4 WHERE id = $1`, id, a.money, a.version, c.ID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `UPDATE shares.payout SET status = 'open', note = NULL WHERE account_id = $1 AND status = 'waits'`, id); err != nil {
		return 0, err
	}
	number, err := accounts.Names(ctx, tx, []uuid.UUID{a.money})
	if err != nil {
		return 0, err
	}
	return a.version, a.told(ctx, tx, c, map[string]any{"savings account": number[a.money]})
}

// Join makes the shares go along with their clients.
func (m *Module) Join(c *clients.Module) {
	c.Holds = append(c.Holds, func(ctx context.Context, q database.Querier, client uuid.UUID) ([]string, error) {
		list, err := read(ctx, q, `WHERE a.client_id = $1 AND (a.status = 'active' OR EXISTS (SELECT FROM shares.payout p WHERE p.account_id = a.id AND p.status <> 'paid')) ORDER BY a.id LIMIT 5`, client)
		var out []string
		for _, a := range list {
			if a.status == coreapi.ShareClosed {
				out = append(out, "a dividend of share account "+a.number+" is not paid yet")
			} else {
				out = append(out, "share account "+a.number+" is open")
			}
		}
		return out, err
	})
	c.Moved = append(c.Moved, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, w clients.Way) error {
		list, err := read(ctx, tx, `WHERE a.client_id = $1 AND a.status = 'active' ORDER BY a.id FOR UPDATE`, client)
		if err != nil {
			return err
		}
		for _, a := range list {
			if a.office == w.To {
				continue
			}
			if err := ledger.MoveCustomer(ctx, tx, r, a.id, w.To); err != nil {
				return err
			}
			a.office = w.To
			if err := a.save(ctx, tx, r); err != nil {
				return err
			}
		}
		return nil
	})
	c.Joined = append(c.Joined, func(ctx context.Context, tx pgx.Tx, _ change.Record, from, to uuid.UUID) error {
		_, err := tx.Exec(ctx, `UPDATE shares.account SET client_id = $2 WHERE client_id = $1`, from, to)
		return err
	})
}

// Names gives share accounts their numbers, for lists.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, number FROM shares.account WHERE id = ANY($1)`, ids)
}
