package payments

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// Somebody without an account pays a bill in cash. The drawer and the books
// change together. When the bill is not paid, the cash waits for the visitor
// with the fee, and any branch gives it once.

const phonePlace = "payments.payment.visitor_phone"

// visitor is who brings the cash.
type visitor struct {
	name  string
	phone personal.Text
}

// paidCash is what the drawer and the books say about it.
type paidCash struct {
	ledger.Booked
	name    *string
	phone   []byte
	receipt string
	paid    cash.Paid
}

func (m *Module) visitorBill(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.BillInput) (out coreapi.PartnerPaymentMade, err error) {
	if in.Visitor == nil {
		return out, httpapi.Wrong("visitor", "field_missing", "who pays?")
	}
	in.Note = orNone(value(in.Note))
	if err := record.Texts(map[string]*string{"note": in.Note, "visitor.name": &in.Visitor.Name}); err != nil {
		return out, err
	}
	g := visitor{name: strings.Join(strings.Fields(in.Visitor.Name), " ")}
	if !strings.Contains(g.name, " ") {
		return out, httpapi.Wrong("visitor.name", "name_short", "write at least two names, as on the ID paper")
	}
	number, good, err := organisation.Phone(ctx, tx, in.Visitor.Phone)
	if err != nil {
		return out, err
	}
	if !good {
		return out, httpapi.Wrong("visitor.phone", "phone_form", "this is not a complete phone number")
	}
	g.phone = personal.New(number)
	d, err := cash.AtDesk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	c.ServedAt(d.Office)
	if err := reach.Check(ctx, d.Office); err != nil {
		return out, err
	}
	// Without this account the cash could not wait when the bill is not paid.
	if _, err := ledger.AccountFor(ctx, tx, ledger.BillsToGiveBack); err != nil {
		return out, err
	}
	return m.payBill(reach.Without(ctx), tx, keys, c, coreapi.ChannelTeller, counter.Place{Office: d.Office}, accounts.Brief{Office: d.Office}, &g, in)
}

// pays takes the cash into the drawer and books it with what stands on the
// other side.
func (g visitor) pays(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, id uuid.UUID, x cost, sides []ledger.Line) (p paidCash, err error) {
	if p.phone, err = keys.Seal(phonePlace, id.String(), g.phone); err != nil {
		return p, err
	}
	p.name = &g.name
	p.Booked, p.paid, p.receipt, err = drawer(ctx, tx, c, "payments.cash", id, x.currency, x.total(), sides)
	return p, err
}

// drawer moves cash, above zero into the drawer, and writes the entry.
func drawer(ctx context.Context, tx pgx.Tx, c change.Record, source string, id uuid.UUID, currency money.Currency, sum decimal.Decimal, sides []ledger.Line) (b ledger.Booked, p cash.Paid, receipt string, err error) {
	d, err := cash.AtDesk(ctx, tx, c)
	if err != nil {
		return b, p, "", err
	}
	if receipt, err = numbers.Give(ctx, tx, c, numbers.Want{Kind: coreapi.NumberReceipt, Office: d.Office}); err != nil {
		return b, p, "", err
	}
	all, err := money.FromDecimal(sum.Abs(), currency)
	if err != nil {
		return b, p, "", err
	}
	if p, err = cash.Pay(ctx, tx, c, cash.Payment{Amount: all, In: sum.IsPositive(), Source: source, SourceID: id, Reference: receipt}); err != nil {
		return b, p, "", err
	}
	in, err := line(d.Office, p.Account, currency, sum.Neg())
	if err != nil {
		return b, p, "", err
	}
	if err := ledger.Moves(ctx, tx, c, currency.Code(), sum.Abs()); err != nil {
		return b, p, "", err
	}
	b, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: id, Office: d.Office, Reference: receipt, Lines: append(in, sides...)})
	return b, p, receipt, err
}

// waits puts the cash of a bill that was not paid aside for the visitor, with
// the whole fee.
func (p row) waits(ctx context.Context, tx pgx.Tx, c change.Record, w partners.Way, x cost, top uuid.UUID) error {
	sides, err := option{way: w, cost: x}.lines(top, p.Home)
	if err != nil {
		return err
	}
	for n := range sides {
		sides[n].Debit, sides[n].Credit = sides[n].Credit, sides[n].Debit
	}
	_, err = p.keeps(ctx, tx, c, "payments.cash_back", p.ID, sides, x.currency, x.total())
	return err
}

// keeps books what the visitor can fetch.
func (p row) keeps(ctx context.Context, tx pgx.Tx, c change.Record, source string, id uuid.UUID, sides []ledger.Line, currency money.Currency, sum decimal.Decimal) (b ledger.Booked, err error) {
	account, err := ledger.AccountFor(ctx, tx, ledger.BillsToGiveBack)
	if err != nil {
		return b, err
	}
	owed, err := line(p.Home, account, currency, sum)
	if err != nil {
		return b, err
	}
	if b, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: source, SourceID: id, Office: p.Home, Reference: p.Reference, Lines: append(owed, sides...)}); err != nil {
		return b, err
	}
	_, err = tx.Exec(ctx, `UPDATE payments.payment SET to_fetch = to_fetch + $2 WHERE id = $1`, p.ID, sum)
	return b, err
}

// tells sends a message to the payer: a client, or the phone of a visitor.
func (m *Module) tells(ctx context.Context, tx pgx.Tx, keys *personal.Keys, p row, kind string, values func(string) map[string]string) error {
	if p.Visitor == nil {
		_, err := m.TellClient(ctx, tx, keys, p.Client, kind, values)
		return err
	}
	phone, err := keys.Open(ctx, phonePlace, p.ID.String(), p.phone)
	if err != nil {
		return err
	}
	return m.TellPhone(ctx, tx, keys, phone, kind, values(""))
}

// FindCash finds what a visitor paid by the number on the receipt, in any
// branch.
func FindCash(ctx context.Context, q database.Querier, receipt string) (out coreapi.PartnerPayment, err error) {
	var id uuid.UUID
	text := strings.ReplaceAll(strings.TrimSpace(receipt), " ", "")
	err = q.QueryRow(ctx, `SELECT id FROM payments.payment WHERE visitor IS NOT NULL AND (receipt = $1 OR reference = $1) LIMIT 1`, text).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, httpapi.Wrong("receipt", "receipt_unknown", "no bill that was paid in cash has this receipt")
	}
	if err != nil {
		return out, err
	}
	return Get(reach.Without(ctx), q, id)
}

// GiveCash hands out what waits for a visitor, all of it and once.
func (m *Module) GiveCash(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.CashFetching) (out coreapi.CashGiven, err error) {
	if !in.Seen {
		return out, httpapi.Wrong("seen", "identity_missing", "compare the receipt and the ID paper first")
	}
	d, err := cash.AtDesk(ctx, tx, c)
	if err != nil {
		return out, err
	}
	c.ServedAt(d.Office)
	if err := reach.Check(ctx, d.Office); err != nil {
		return out, err
	}
	p, err := held(ctx, tx, id)
	if err != nil {
		return out, err
	}
	switch {
	case p.Visitor == nil:
		return out, record.NotFound
	case !p.ToFetch.IsPositive():
		return out, problem("cash_nothing", "nothing waits for this visitor; it was fetched already or the bill is not decided")
	case p.Version != in.Version:
		return out, record.Changed
	}
	currency, err := organisation.Currency(ctx, tx, p.Currency)
	if err != nil {
		return out, err
	}
	if sum, err := money.ParseDecimal(in.Amount); err != nil || !sum.Equal(p.ToFetch) {
		return out, httpapi.Wrong("amount", "cash_whole", "the whole sum is given at once, that is "+p.Currency+" "+p.ToFetch.StringFixed(int32(currency.Decimals())))
	}
	account, err := ledger.AccountFor(ctx, tx, ledger.BillsToGiveBack)
	if err != nil {
		return out, err
	}
	if out.Id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	side, err := line(p.Home, account, currency, p.ToFetch.Neg())
	if err != nil {
		return out, err
	}
	booked, paid, receipt, err := drawer(ctx, tx, c, "payments.fetched", out.Id, currency, p.ToFetch.Neg(), side)
	if err != nil {
		return out, err
	}
	out.Receipt, out.Drawer = receipt, ptr(paid.Left.String())
	if _, err := tx.Exec(ctx, `INSERT INTO payments.fetched (id, payment_id, amount, office_id, user_id, receipt, entry_id, business_date, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		out.Id, p.ID, p.ToFetch, d.Office, c.Actor.ID, receipt, booked.ID, c.BusinessDate, c.ID); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.payment SET to_fetch = 0, version = version + 1 WHERE id = $1`, p.ID); err != nil {
		return out, err
	}
	return out, tell(ctx, tx, c, audit.Line{Record: Record, ID: p.ID, Office: d.Office, New: map[string]any{"name": p.Reference, "cash given back": p.Currency + " " + p.ToFetch.StringFixed(int32(currency.Decimals())), "receipt": receipt, "identity": "The teller compared the receipt and the ID"}}, p.Version+1)
}

func fetched(ctx context.Context, q database.Querier, id uuid.UUID, code string) ([]coreapi.CashFetched, error) {
	currency, err := organisation.Currency(ctx, q, code)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT amount::numeric, business_date, office_id, receipt FROM payments.fetched WHERE payment_id = $1 ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	var at []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.CashFetched, err error) {
		var sum decimal.Decimal
		err = r.Scan(&sum, &x.Date, &x.Office.Id, &x.Receipt)
		x.Amount, at = sum.StringFixed(int32(currency.Decimals())), append(at, x.Office.Id)
		return x, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, at)
	for n := range list {
		list[n].Office.Name = names[list[n].Office.Id]
	}
	return list, err
}
