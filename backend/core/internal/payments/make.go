package payments

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func isProblem(err error) bool {
	var p httpapi.Problem
	return errors.As(err, &p)
}

// values are our fields for a message to a partner.
func values(reference, currency, arrives, number string, bank coreapi.Bank, s coreapi.PartnerServiceName) map[string]string {
	now := time.Now().UTC()
	return map[string]string{string(coreapi.OursReference): reference, string(coreapi.OursAmount): arrives, string(coreapi.OursCurrency): currency, string(coreapi.OursToNumber): number,
		string(coreapi.OursToBank): bank.Code, string(coreapi.OursService): string(s), string(coreapi.OursTime): now.Format("2006-01-02T15:04:05Z"), string(coreapi.OursDate): now.Format(time.DateOnly)}
}

// newReference is a number that both sides know, never used twice in ten years.
func newReference(ctx context.Context, q database.Querier, today day.Date) (string, error) {
	var n int64
	if err := q.QueryRow(ctx, `SELECT nextval('payments.reference')`).Scan(&n); err != nil {
		return "", err
	}
	at, err := time.Parse(time.DateOnly, today.String())
	return fmt.Sprintf("%d%03d%08d", at.Year()%10, at.YearDay(), n), err
}

// wants reads what the client asks for.
func wants(ctx context.Context, q database.Querier, client uuid.UUID, currency, amount string, bank uuid.UUID, number string, channel coreapi.PayChannel, today day.Date) (a ask, to string, err error) {
	a = ask{client: client, service: coreapi.ServiceSend, channel: channel, today: today}
	if a.currency, a.amount, err = currencyOf(ctx, q, currency, amount); err != nil {
		return a, "", err
	}
	if a.bank, err = partners.Bank(ctx, q, bank); err != nil {
		return a, "", err
	}
	if !a.bank.Active {
		return a, "", httpapi.Wrong("bank_id", "bank_closed", "payments to this bank are switched off")
	}
	if to, err = partners.Number(a.bank, number); err != nil {
		return a, "", err
	}
	return a, to, a.setClock(ctx, q)
}

// goesTo finds the bank and the number, which the client gave or a search for an
// alias found. The name of the second is known already.
func goesTo(ctx context.Context, q database.Querier, keys *personal.Keys, who uuid.UUID, bank, alias *uuid.UUID, number *string) (to uuid.UUID, at string, f *aliases.Found, err error) {
	if alias == nil {
		if bank == nil {
			return to, "", nil, httpapi.Wrong("bank_id", "field_missing", "choose a bank or search for an alias")
		}
		return *bank, value(number), nil, nil
	}
	if bank != nil || number != nil {
		return to, "", nil, httpapi.Wrong("alias_id", "field_wrong", "a payment goes to an alias or to a number, not to both")
	}
	found, err := aliases.Use(ctx, q, keys, who, *alias)
	if err != nil {
		return to, "", nil, err
	}
	if found.Bank == uuid.Nil {
		return to, "", nil, httpapi.Wrong("alias_id", "alias_here", "this is a client of ours; move the money to the account instead")
	}
	return found.Bank, found.Number, &found, nil
}

// Quote says what a payment costs and who would get it. No money moves.
func (m *Module) Quote(ctx context.Context, i *program.Institution, keys *personal.Keys, who uuid.UUID, channel coreapi.PayChannel, in coreapi.PartnerQuoteInput) (out coreapi.PartnerQuote, err error) {
	q := i.Pool
	found, err := accounts.Briefs(ctx, q, []uuid.UUID{in.AccountId})
	if err != nil {
		return out, err
	}
	from, there := found[in.AccountId]
	if !there {
		return out, record.NotFound
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	bank, at, alias, err := goesTo(ctx, q, keys, who, in.BankId, in.AliasId, in.Number)
	if err != nil {
		return out, err
	}
	a, number, err := wants(ctx, q, from.Client, from.Currency, in.Amount, bank, at, channel, today)
	if err != nil {
		return out, err
	}
	o, err := a.choose(ctx, q, nil)
	if err != nil {
		return out, err
	}
	last := o.way.Settings.Limits.LastTime
	out = coreapi.PartnerQuote{Cost: o.cost.shown(), Partner: o.way.Partner.Name, SameDay: last == nil || a.clock <= *last}
	if alias != nil {
		out.Name = &alias.Name
		return out, nil
	}
	s := partners.Service(o.way.Settings, coreapi.ServiceNameCheck)
	if s == nil {
		return out, nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	reference, err := newReference(ctx, q, today)
	if err != nil {
		return out, err
	}
	r := inside.PartnerResult{Result: inside.ResultNotSent}
	if o.way.Open(coreapi.ServiceNameCheck, today) == nil {
		r, err = m.talk(ctx, i, o.way, false, id, *s, false, reference, "", values(reference, from.Currency, o.cost.text(o.cost.arrives), number, a.bank, s.Service))
		if err != nil {
			if !errors.Is(err, inside.ErrAway) {
				return out, err
			}
			r.Result = inside.ResultUnknown
		} else if err := pgx.BeginFunc(ctx, q, func(tx pgx.Tx) error { return m.went(ctx, tx, keys, o.way, *s, r) }); err != nil {
			return out, err
		}
	}
	name := r.Found["name"]
	switch {
	case r.Result == inside.ResultFailed:
		out.Problem, out.Why = ptr(coreapi.CheckNotFound), orNone(r.Why)
	case r.Result != inside.ResultPaid || record.Texts(map[string]*string{"name": &name}) != nil:
		out.Problem = ptr(coreapi.CheckNoAnswer)
	default:
		name = cut(name, 200)
		out.CheckId, out.Name = &id, &name
		_, err = q.Exec(ctx, `INSERT INTO payments.name_check (id, partner_id, bank_id, number_found, name) VALUES ($1, $2, $3, $4, $5)`, id, o.way.Partner.Id, a.bank.Id, keys.SearchValue(checkPlace, number), name)
	}
	return out, err
}

func ptr[T any](v T) *T { return &v }

func cut(text string, most int) string {
	if r := []rune(text); len(r) > most {
		return string(r[:most])
	}
	return text
}

// checked gives the name that the partner said, when the check is not older
// than a day and was for this number.
func checked(ctx context.Context, q database.Querier, keys *personal.Keys, id *uuid.UUID, bank uuid.UUID, number string) (string, error) {
	missing := httpapi.Wrong("check_id", "name_missing", "ask for the name first, and let the client say yes to it")
	if id == nil {
		return "", missing
	}
	var of uuid.UUID
	var found []byte
	var name string
	err := q.QueryRow(ctx, `SELECT bank_id, number_found, name FROM payments.name_check WHERE id = $1 AND uuid_extract_timestamp(id) > now() - interval '24 hours'`, *id).Scan(&of, &found, &name)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (of != bank || !bytes.Equal(found, keys.SearchValue(checkPlace, number))) {
		err = missing
	}
	return name, err
}

// line books an amount above zero on one side; below zero on the other.
func line(office, account uuid.UUID, currency money.Currency, credit decimal.Decimal) (list []ledger.Line, err error) {
	a, err := money.FromDecimal(credit, currency)
	if err != nil || a.IsZero() {
		return nil, err
	}
	l := ledger.Line{Office: office, Account: account, Credit: a}
	if a.IsNegative() {
		l.Credit, l.Debit = money.Amount{}, a.Neg()
	}
	return []ledger.Line{l}, nil
}

// lines are the sides of the first entry that are no account of the client.
func (o option) lines(top, home uuid.UUID) (all []ledger.Line, err error) {
	for _, x := range []struct {
		office uuid.UUID
		name   coreapi.PartnerAccountName
		credit decimal.Decimal
	}{{top, coreapi.AccountClearingOut, o.cost.clears()}, {home, coreapi.AccountFeeIncome, o.cost.fee.Sub(o.cost.partner)}, {home, coreapi.AccountTaxToPay, o.cost.tax}} {
		if x.credit.IsZero() {
			continue
		}
		account := o.way.Account(x.name)
		if account == uuid.Nil {
			return nil, problem("partner_not_ready", "an account is missing in the settings of "+o.way.Partner.Name)
		}
		l, err := line(x.office, account, o.cost.currency, x.credit)
		if err != nil {
			return nil, err
		}
		all = append(all, l...)
	}
	return all, nil
}

// Make takes the money from the client at the counter and hands the payment to
// the background work, which sends it a moment later.
func (m *Module) Make(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.PartnerPaymentInput) (out coreapi.PartnerPaymentMade, err error) {
	if !in.Seen {
		return out, httpapi.Wrong("seen", "identity_missing", "compare the ID paper and the signature first")
	}
	in.Note, in.Name = orNone(value(in.Note)), orNone(value(in.Name))
	if err := record.Texts(map[string]*string{"note": in.Note, "name": in.Name}); err != nil {
		return out, err
	}
	desk, from, err := m.Counter.Sends(ctx, tx, c, in.AccountId, in.Amount)
	if err != nil {
		return out, err
	}
	ctx = reach.Without(ctx)
	return m.make(ctx, tx, keys, c, coreapi.ChannelTeller, desk, from, in)
}

// Send does the same for a client who asks without staff. Who asked was proved
// before.
func (m *Module) Send(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, channel coreapi.PayChannel, from accounts.Brief, in coreapi.PartnerPaymentInput) (out coreapi.PartnerPaymentMade, err error) {
	return m.make(reach.Without(ctx), tx, keys, c, channel, counter.Place{Office: from.Office}, from, in)
}

func (m *Module) make(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, channel coreapi.PayChannel, desk counter.Place, from accounts.Brief, in coreapi.PartnerPaymentInput) (out coreapi.PartnerPaymentMade, err error) {
	bank, at, alias, err := goesTo(ctx, tx, keys, c.Actor.ID, in.BankId, in.AliasId, in.Number)
	if err != nil {
		return out, err
	}
	a, number, err := wants(ctx, tx, from.Client, from.Currency, in.Amount, bank, at, channel, c.BusinessDate)
	if err != nil {
		return out, err
	}
	o, err := a.choose(ctx, tx, func(w partners.Way) error { p := potOf(w); return p.hold(ctx, tx) })
	if err != nil {
		return out, err
	}
	name := value(in.Name)
	var shown *string
	if alias != nil {
		name, shown = alias.Name, &alias.Shown
	} else if partners.Service(o.way.Settings, coreapi.ServiceNameCheck) != nil {
		if name, err = checked(ctx, tx, keys, in.CheckId, a.bank.Id, number); err != nil {
			return out, err
		}
	} else if name == "" {
		return out, httpapi.Wrong("name", "field_missing", "who gets the money?")
	}
	return m.place(ctx, tx, keys, c, desk, from, a, o, goal{number: number, name: name, title: a.bank.Name, total: in.Total, note: in.Note, signed: in.SignedBy, alias: shown})
}

// goal is where a payment goes.
type goal struct {
	number, name string
	title        string // the bank or the biller
	total        string // to which the client said yes
	note         *string
	signed       *[]uuid.UUID
	bill         *bill
	filled       payer    // for a bill
	alias        *string  // with which the receiver was found
	guest        *visitor // who pays in cash
}

// place books a payment and hands it to the background work.
func (m *Module) place(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, desk counter.Place, from accounts.Brief, a ask, o option, g goal) (out coreapi.PartnerPaymentMade, err error) {
	// The client said yes to a sum, and only that one is taken.
	if total, err := money.ParseDecimal(g.total); err != nil || !total.Equal(o.cost.total()) {
		return out, httpapi.Wrong("total", "cost_changed", "this costs "+o.cost.currency.Code()+" "+o.cost.text(o.cost.total())+" now; tell the client and ask again")
	}
	if out.Id, err = uuid.NewV7(); err != nil {
		return out, err
	}
	if out.Reference, err = newReference(ctx, tx, c.BusinessDate); err != nil {
		return out, err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return out, err
	}
	sides, err := o.lines(top, from.Office)
	if err != nil {
		return out, err
	}
	var b ledger.Booked
	var account, client *uuid.UUID
	var guest paidCash
	if g.guest != nil {
		guest, err = g.guest.pays(ctx, tx, keys, c, out.Id, o.cost, sides)
		b = guest.Booked
		out.Receipt, out.Drawer, out.DrawerFull = &guest.receipt, ptr(guest.paid.Left.String()), &guest.paid.Over
	} else {
		account, client = &from.ID, &from.Client
		b, err = m.Accounts.Book(ctx, tx, c, accounts.Other{Account: from.ID, Kind: coreapi.MoveTransfer, Amount: o.cost.arrives.Neg(), Source: accounts.OutsidePayment, SourceID: out.Id, Lines: sides, Signed: g.signed,
			What: "payment to " + g.title, Note: value(g.note), Fee: o.cost.fee, Tax: o.cost.tax, OwnFee: true, Reference: out.Reference, Channel: a.channel, Office: desk.Office})
	}
	if err != nil {
		return out, err
	}
	sealed, err := keys.Seal(numberPlace, out.Id.String(), personal.New(g.number))
	if err != nil {
		return out, err
	}
	end := g.number[max(0, len(g.number)-4):]
	var bank *uuid.UUID
	var found []byte
	paper := bill{}
	if g.bill == nil {
		bank = &a.bank.Id
	} else {
		paper, found = *g.bill, keys.SearchValue(billPlace, g.filled.key())
	}
	filled, err := sealFilled(keys, out.Id, g.filled.sent)
	if err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO payments.payment (id, reference, state, partner_id, settings_number, service, bank_id, channel, office_id, home_id, user_id, account_id, client_id, currency, amount, arrives, fee, tax, partner_fee, number, number_end, name, note, next_at, entry_id, business_date, change_id, request_id, bill_key, bill_reference, bill_period, bill_due, late_charge, number_found, filled_in, alias, visitor, visitor_phone, receipt)
		VALUES ($1, $2, 'approved', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, now(), $23, $24, $25, (SELECT approval_id FROM platform.change WHERE id = $25), $26, $27, $28, $29, $30, $31, $32, $33, $34, $35, $36)`,
		out.Id, out.Reference, o.way.Partner.Id, o.way.Number, a.service, bank, a.channel, desk.Office, from.Office, c.Actor.ID, account, client, from.Currency, a.amount, o.cost.arrives, o.cost.fee, o.cost.tax, o.cost.partner,
		sealed, end, g.name, g.note, b.ID, c.BusinessDate, c.ID, orNone(paper.key), paper.reference, paper.period, paper.due, paper.charge, found, filled, g.alias, guest.name, guest.phone, out.Receipt); err != nil {
		return out, err
	}
	if err := note(ctx, tx, out.Id, o.way.Partner.Id, coreapi.StepBooked, ""); err != nil {
		return out, err
	}
	if err := m.reserve(ctx, tx, keys, o, a.amount, c.BusinessDate); err != nil {
		return out, err
	}
	known, err := accounts.Parties(ctx, tx, []uuid.UUID{from.ID})
	if err != nil {
		return out, err
	}
	told := map[string]any{"name": known[from.ID].Name, "account": from.Number, "amount": from.Currency + " " + o.cost.text(a.amount), "fee": from.Currency + " " + o.cost.text(o.cost.fee.Add(o.cost.tax)), "total": from.Currency + " " + o.cost.text(o.cost.total()),
		"to": g.title + ", ••" + end, "receiver": g.name, "partner": o.way.Partner.Name, "reference": out.Reference, "identity": "The teller compared the ID and the signature"}
	if a.channel != coreapi.ChannelTeller {
		told["identity"] = "The client gave the PIN"
	}
	if g.alias != nil { // the sender does not know the number, and nobody else has to
		told["to"] = g.title + ", " + *g.alias
	}
	if g.guest != nil {
		told["name"], told["identity"], told["receipt"] = g.guest.name+", without an account", "Cash at the counter", guest.receipt
		delete(told, "account")
	}
	if g.note != nil {
		told["note"] = *g.note
	}
	if paper.reference != nil {
		told["bill"] = *paper.reference
	}
	if desk.Office != from.Office {
		told["client of another branch"] = true
	}
	return out, tell(ctx, tx, c, audit.Line{Record: Record, ID: out.Id, Office: desk.Office, New: told}, 1)
}

// reserve keeps the money with the partner for one payment, and counts it.
func (m *Module) reserve(ctx context.Context, tx pgx.Tx, keys *personal.Keys, o option, amount decimal.Decimal, on day.Date) error {
	if o.back {
		return m.changeIn(ctx, tx, keys, o.way, decimal.Zero, o.cost.clears())
	}
	if _, err := tx.Exec(ctx, `INSERT INTO payments.day (partner_id, business_date, currency, amount) VALUES ($1, $2, $3, $4)
		ON CONFLICT (partner_id, business_date, currency) DO UPDATE SET amount = payments.day.amount + excluded.amount`, o.way.Partner.Id, on, o.cost.currency.Code(), amount); err != nil {
		return err
	}
	return m.change(ctx, tx, keys, o.way, decimal.Zero, o.cost.clears())
}

// letGo gives back what reserve took.
func (m *Module) letGo(ctx context.Context, tx pgx.Tx, keys *personal.Keys, o option, amount decimal.Decimal, on day.Date) error {
	if o.back {
		return m.changeIn(ctx, tx, keys, o.way, decimal.Zero, o.cost.clears().Neg())
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.day SET amount = amount - $4 WHERE partner_id = $1 AND business_date = $2 AND currency = $3`, o.way.Partner.Id, on, o.cost.currency.Code(), amount); err != nil {
		return err
	}
	return m.change(ctx, tx, keys, o.way, decimal.Zero, o.cost.clears().Neg())
}

func note(ctx context.Context, tx pgx.Tx, payment, partner uuid.UUID, what coreapi.PartnerPaymentStepWhat, about string) error {
	_, err := tx.Exec(ctx, `INSERT INTO payments.step (payment_id, what, partner_id, about) VALUES ($1, $2, $3, nullif($4, ''))`, payment, what, partner, cut(about, 300))
	return err
}

func tell(ctx context.Context, tx pgx.Tx, c change.Record, l audit.Line, version int) error {
	if err := audit.Changed(ctx, tx, c, l); err != nil {
		return err
	}
	return events.Append(ctx, tx, c, l.Record+".saved", 1, record.Event{ID: &l.ID, Version: version})
}
