package payments

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/counter"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// bill is what a payer owes a biller. With a biller that only takes a number
// and an amount, all of it is empty.
type bill struct {
	check     *uuid.UUID
	key       string // under which it is paid once
	reference *string
	name      *string
	amount    decimal.Decimal
	due       *day.Date
	period    *string
	others    int // more open bills of this number, in a file
	charge    decimal.Decimal
	late      bool
	owed      decimal.Decimal // when its first part was paid
	taken     decimal.Decimal // since then
}

// left is what there is still to pay, with the charge for a late one. The
// biller may or may not know already what was paid here, so the smaller sum of
// the two counts.
func (b bill) left() decimal.Decimal {
	left := b.amount
	if b.taken.IsPositive() {
		left = decimal.Min(left, b.owed.Sub(b.taken))
	}
	return decimal.Max(left.Add(b.charge), decimal.Zero)
}

// Billers gives the partners whose bills can be paid in a channel now.
func Billers(ctx context.Context, q database.Querier, channel coreapi.PayChannel) (out coreapi.BillerList, err error) {
	out.Items = []coreapi.Biller{}
	all, err := partners.List(ctx, q)
	if err != nil {
		return out, err
	}
	for _, p := range all {
		if p.State != coreapi.PartnerOn || slices.Contains(p.ServicesStopped, coreapi.ServiceBill) {
			continue
		}
		w, err := partners.Of(ctx, q, p.Id, 0)
		if err != nil {
			return out, err
		}
		s, b := partners.Service(w.Settings, coreapi.ServiceBill), w.Settings.Bills
		if s == nil || b == nil || b.Arrives == coreapi.BillsOrder || !slices.Contains(s.Channels, channel) {
			continue
		}
		list, err := forms.Of(ctx, q, p.Id)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, coreapi.Biller{Id: p.Id, Forms: list, Name: p.Name, NumberName: b.NumberName, Arrives: coreapi.BillerArrives(b.Arrives), Amount: coreapi.BillerAmount(b.Amount), Currency: w.Settings.Money.Currency, Least: b.Least, Most: b.Most})
	}
	return out, nil
}

// customer brings the number of a customer in order.
func customer(w partners.Way, text, field string) (string, error) {
	b := w.Settings.Bills
	number, err := partners.Number(coreapi.Bank{Name: w.Partner.Name, NumberLeast: b.NumberLeast, NumberMost: b.NumberMost, NumberSigns: b.NumberSigns, CheckDigit: b.CheckDigit}, text)
	if err != nil {
		return "", httpapi.Wrong(field, "bill_number_form", w.Partner.Name+" has no "+b.NumberName+" like this")
	}
	return number, nil
}

const billPlace = "payments.bill.number"

// late adds what the biller wants for a late bill.
func (b *bill) weigh(s coreapi.PartnerBills, today day.Date) error {
	if b.due == nil || !b.due.Before(today) {
		return nil
	}
	b.late = true
	if s.Late == coreapi.LateCharge {
		var err error
		b.charge, err = money.ParseDecimal(value(s.LateCharge))
		return err
	}
	return nil
}

// allowed says whether this amount may be paid for the bill.
func (b bill) allowed(w partners.Way, currency string, places int32, amount decimal.Decimal) error {
	s := w.Settings.Bills
	text := func(d decimal.Decimal) string { return currency + " " + d.StringFixed(places) }
	if b.late && s.Late == coreapi.LateRefuse {
		return problem("bill_late", w.Partner.Name+" takes no money after the due date "+b.due.String()+"; the payer has to go there")
	}
	for _, x := range []struct {
		at    *string
		below bool
	}{{s.Least, true}, {s.Most, false}} {
		if x.at == nil {
			continue
		}
		d, err := money.ParseDecimal(*x.at)
		if err != nil {
			return err
		}
		if x.below && amount.LessThan(d) || !x.below && amount.GreaterThan(d) {
			return httpapi.Wrong("amount", "bill_amount", "a payment to "+w.Partner.Name+" has "+map[bool]string{true: "at least ", false: "at most "}[x.below]+text(d))
		}
	}
	if s.Arrives == coreapi.BillsNone {
		return nil
	}
	left := b.left()
	if !left.IsPositive() {
		return problem("bill_paid", "this bill is paid already")
	}
	less, more := amount.LessThan(left), amount.GreaterThan(left)
	if s.Amount == coreapi.BillExact && (less || more) || s.Amount == coreapi.BillPart && more || s.Amount == coreapi.BillMore && less {
		return httpapi.Wrong("amount", "bill_amount", map[coreapi.PartnerBillsAmount]string{coreapi.BillExact: "the whole bill is paid at once, that is ", coreapi.BillPart: "at most the whole bill can be paid, that is ", coreapi.BillMore: "at least the whole bill is paid, that is "}[s.Amount]+text(left))
	}
	return nil
}

// paidBefore reads what was paid of a bill.
func (b *bill) paidBefore(ctx context.Context, q database.Querier, partner uuid.UUID) error {
	err := q.QueryRow(ctx, `SELECT owed::numeric, taken::numeric FROM payments.bill_paid WHERE partner_id = $1 AND key = $2`, partner, b.key).Scan(&b.owed, &b.taken)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// known reads a bill that the payer saw already.
func known(ctx context.Context, q database.Querier, keys *personal.Keys, w partners.Way, id *uuid.UUID, who payer) (b bill, err error) {
	missing := httpapi.Wrong("check_id", "bill_missing", "look for the bill first, and let the payer say yes to it")
	if id == nil {
		return b, missing
	}
	var of uuid.UUID
	var found []byte
	err = q.QueryRow(ctx, `SELECT partner_id, number_found, key, reference, name, amount::numeric, due_on, period FROM payments.bill_check WHERE id = $1 AND uuid_extract_timestamp(id) > now() - interval '24 hours'`, *id).
		Scan(&of, &found, &b.key, &b.reference, &b.name, &b.amount, &b.due, &b.period)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && (of != w.Partner.Id || !bytes.Equal(found, keys.SearchValue(billPlace, who.key()))) {
		return b, missing
	}
	b.check = id
	return b, err
}

// FindBill reads a bill of a biller and says what it costs to pay. No money
// moves. With the key of a bill that was found before, nobody is asked again.
func (m *Module) FindBill(ctx context.Context, i *program.Institution, keys *personal.Keys, channel coreapi.PayChannel, in coreapi.BillQuestion) (out coreapi.BillFound, err error) {
	q := i.Pool
	var payer accounts.Brief // nobody for a visitor
	if in.AccountId != nil {
		from, err := accounts.Briefs(ctx, q, []uuid.UUID{*in.AccountId})
		if err != nil {
			return out, err
		}
		there := false
		if payer, there = from[*in.AccountId]; !there {
			return out, record.NotFound
		}
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	w, err := partners.Of(ctx, q, in.PartnerId, 0)
	if err != nil {
		return out, err
	}
	if err := w.Open(coreapi.ServiceBill, today); err != nil {
		return out, err
	}
	s := w.Settings.Bills
	if s == nil || partners.Service(w.Settings, coreapi.ServiceBill) == nil || s.Arrives == coreapi.BillsOrder && channel == coreapi.ChannelTeller {
		return out, problem("partner_service_off", w.Partner.Name+" takes no bills here")
	}
	who, asked, err := customerOf(ctx, q, w, in.Number, in.FormId, in.Values)
	if err != nil {
		return out, err
	}
	if in.Amount == nil {
		in.Amount = orNone(asked)
	} else if err := sameAmount(asked, *in.Amount); err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, w.Settings.Money.Currency)
	if err != nil {
		return out, err
	}
	var b bill
	switch {
	case s.Arrives == coreapi.BillsNone:
	case in.CheckId != nil:
		b, err = known(ctx, q, keys, w, in.CheckId, who)
	case s.Arrives == coreapi.BillsFile:
		b, err = fromFile(ctx, q, keys, w, who.number)
	case s.Arrives == coreapi.BillsOrder:
		b, err = fromOrder(ctx, q, w, who.number)
	default:
		b, out.Problem, out.Why, err = m.live(ctx, i, keys, w, who, currency, today)
	}
	if err != nil {
		return out, err
	}
	if out.Problem != nil {
		return out, nil
	}
	if s.Arrives != coreapi.BillsNone && b.check == nil {
		if err := b.keep(ctx, q, keys, w, who); err != nil {
			return out, err
		}
	}
	if err := b.paidBefore(ctx, q, w.Partner.Id); err != nil {
		return out, err
	}
	if err := b.weigh(*s, today); err != nil {
		return out, err
	}
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	out.CheckId, out.Name, out.Reference, out.DueOn, out.Period, out.Late = b.check, b.name, b.reference, b.due, b.period, b.late
	if out.Others = b.others; b.check != nil {
		out.Amount, out.LateCharge, out.Paid, out.Left = ptr(text(b.amount)), ptr(text(b.charge)), ptr(text(b.taken)), ptr(text(b.left()))
	}
	amount := b.left()
	if in.Amount != nil {
		if _, amount, err = currencyOf(ctx, q, currency.Code(), *in.Amount); err != nil {
			return out, err
		}
	} else if s.Arrives == coreapi.BillsNone {
		return out, httpapi.Wrong("amount", "field_missing", "how much does the payer want to pay?")
	}
	if err := b.allowed(w, currency.Code(), int32(currency.Decimals()), amount); err != nil {
		return out, err
	}
	a := ask{client: payer.Client, service: coreapi.ServiceBill, channel: channel, currency: currency, amount: amount, today: today}
	if err := a.setClock(ctx, q); err != nil {
		return out, err
	}
	o, err := a.fits(ctx, q, w.Partner.Id)
	if err != nil {
		return out, err
	}
	out.Cost = ptr(o.cost.shown())
	if s.AgainHours > 0 {
		var last *uuid.UUID
		if err := q.QueryRow(ctx, `SELECT (SELECT id FROM payments.payment WHERE number_found = $1 AND partner_id = $2 AND amount = $3::numeric AND state <> 'failed' AND uuid_extract_timestamp(id) > now() - make_interval(hours => $4) ORDER BY id DESC LIMIT 1)`,
			keys.SearchValue(billPlace, who.key()), w.Partner.Id, amount.String(), s.AgainHours).Scan(&last); err != nil {
			return out, err
		}
		if last != nil {
			out.PaidBefore = ptr(made(*last))
		}
	}
	return out, nil
}

// live asks the biller itself.
func (m *Module) live(ctx context.Context, i *program.Institution, keys *personal.Keys, w partners.Way, who payer, currency money.Currency, today day.Date) (b bill, no *coreapi.BillFoundProblem, why *string, err error) {
	silent := ptr(coreapi.BillNoAnswer)
	s := partners.Service(w.Settings, coreapi.ServiceNameCheck)
	if s == nil || w.Open(coreapi.ServiceNameCheck, today) != nil {
		return b, silent, nil, nil
	}
	id, err := uuid.NewV7()
	if err != nil {
		return b, nil, nil, err
	}
	reference, err := newReference(ctx, i.Pool, today)
	if err != nil {
		return b, nil, nil, err
	}
	v := values(reference, currency.Code(), "", who.number, coreapi.Bank{}, s.Service)
	delete(v, string(coreapi.OursToNumber))
	v[string(coreapi.OursBillNumber)] = who.number
	r, err := m.talk(ctx, i, w, false, id, with(*s, who.sent), false, reference, "", v)
	if errors.Is(err, inside.ErrAway) {
		return b, silent, nil, nil
	}
	if err != nil {
		return b, nil, nil, err
	}
	if err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return m.went(ctx, tx, keys, w, *s, r) }); err != nil {
		return b, nil, nil, err
	}
	if r.Result == inside.ResultFailed {
		return b, ptr(coreapi.BillNotFound), orNone(r.Why), nil
	}
	amount, wrong := money.Parse(r.Found["amount"], currency)
	if r.Result != inside.ResultPaid || wrong != nil || amount.IsNegative() {
		return b, silent, nil, nil
	}
	if amount.IsZero() {
		return b, ptr(coreapi.BillNothing), nil, nil
	}
	b.amount = amount.Decimal()
	clean := func(name string) *string {
		text := cut(r.Found[name], 100)
		if text == "" || record.Texts(map[string]*string{name: &text}) != nil {
			return nil
		}
		return &text
	}
	b.name, b.period, b.reference = clean("name"), clean("text"), clean("partner_reference")
	if text := r.Found["due_on"]; text != "" {
		at, err := day.Parse(text[:min(len(text), len(time.DateOnly))])
		if err != nil {
			return b, silent, nil, nil // perhaps it is late, and we would not know
		}
		b.due = &at
	}
	return b, nil, nil, nil
}

// keep writes down what the payer is shown. A bill without a number of its own
// is known by the customer and its due date, so that it is paid once all the
// same. When the biller says neither, only this one answer is paid once.
func (b *bill) keep(ctx context.Context, q database.Querier, keys *personal.Keys, w partners.Way, who payer) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	found := keys.SearchValue(billPlace, who.key())
	switch {
	case b.key != "": // an order
	case b.reference != nil:
		b.key = "bill " + *b.reference
	case b.due != nil:
		b.key = "due " + b.due.String() + " " + hex.EncodeToString(found)
	default:
		b.key = "answer " + id.String()
	}
	b.check = &id
	_, err = q.Exec(ctx, `INSERT INTO payments.bill_check (id, partner_id, number_found, key, reference, name, amount, due_on, period) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, w.Partner.Id, found, b.key, b.reference, b.name, b.amount, b.due, b.period)
	return err
}

// fromFile takes the oldest open bill of the last file.
func fromFile(ctx context.Context, q database.Querier, keys *personal.Keys, w partners.Way, number string) (b bill, err error) {
	rows, err := q.Query(ctx, `
		SELECT b.reference, b.name, b.amount::numeric, b.due_on, b.period FROM payments.bill b LEFT JOIN payments.bill_paid p ON p.partner_id = b.partner_id AND p.key = 'bill ' || b.reference
		WHERE b.partner_id = $1 AND b.number_found = $2 AND b.listed_on = (SELECT max(listed_on) FROM payments.bill WHERE partner_id = $1) AND (p.taken IS NULL OR p.taken < p.owed) ORDER BY b.due_on NULLS LAST, b.reference`,
		w.Partner.Id, keys.SearchValue(billPlace, number))
	if err != nil {
		return b, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x bill, err error) {
		return x, r.Scan(&x.reference, &x.name, &x.amount, &x.due, &x.period)
	})
	if err != nil {
		return b, err
	}
	if len(list) == 0 {
		return b, httpapi.Wrong("number", "bill_none", w.Partner.Name+" has no open bill for this "+w.Settings.Bills.NumberName)
	}
	list[0].others = len(list) - 1
	return list[0], nil
}

// PayBill takes the money for a bill from a client at the counter. Everything
// that the biller does not allow is refused before.
func (m *Module) PayBill(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, in coreapi.BillInput) (out coreapi.PartnerPaymentMade, err error) {
	if in.AccountId == nil {
		return m.visitorBill(ctx, tx, keys, c, in)
	}
	if !in.Seen {
		return out, httpapi.Wrong("seen", "identity_missing", "compare the ID paper and the signature first")
	}
	in.Note = orNone(value(in.Note))
	if err := record.Texts(map[string]*string{"note": in.Note}); err != nil {
		return out, err
	}
	desk, from, err := m.Counter.Sends(ctx, tx, c, *in.AccountId, in.Amount)
	if err != nil {
		return out, err
	}
	return m.payBill(reach.Without(ctx), tx, keys, c, coreapi.ChannelTeller, desk, from, nil, in)
}

// SendBill does the same for a client who asks without staff. Who asked was
// proved before.
func (m *Module) SendBill(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, channel coreapi.PayChannel, from accounts.Brief, in coreapi.BillInput) (out coreapi.PartnerPaymentMade, err error) {
	return m.payBill(reach.Without(ctx), tx, keys, c, channel, counter.Place{Office: from.Office}, from, nil, in)
}

func (m *Module) payBill(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, channel coreapi.PayChannel, desk counter.Place, from accounts.Brief, guest *visitor, in coreapi.BillInput) (out coreapi.PartnerPaymentMade, err error) {
	w, err := partners.Of(ctx, tx, in.PartnerId, 0)
	if err != nil {
		return out, err
	}
	s := w.Settings.Bills
	if s == nil || partners.Service(w.Settings, coreapi.ServiceBill) == nil || s.Arrives == coreapi.BillsOrder && channel == coreapi.ChannelTeller {
		return out, problem("partner_service_off", w.Partner.Name+" takes no bills here")
	}
	if guest != nil {
		from.Currency = w.Settings.Money.Currency
	}
	if from.Currency != w.Settings.Money.Currency {
		return out, problem("partner_currency", w.Partner.Name+" takes no payments in "+from.Currency)
	}
	who, asked, err := customerOf(ctx, tx, w, in.Number, in.FormId, in.Values)
	if err == nil {
		err = sameAmount(asked, in.Amount)
	}
	if err != nil {
		return out, err
	}
	p := potOf(w)
	if err := p.hold(ctx, tx); err != nil {
		return out, err
	}
	a := ask{client: from.Client, service: coreapi.ServiceBill, channel: channel, today: c.BusinessDate}
	if a.currency, a.amount, err = currencyOf(ctx, tx, from.Currency, in.Amount); err != nil {
		return out, err
	}
	var b bill
	if s.Arrives != coreapi.BillsNone {
		if b, err = known(ctx, tx, keys, w, in.CheckId, who); err != nil {
			return out, err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO payments.bill_paid AS b (partner_id, key, owed, taken) VALUES ($1, $2, $3, $4)
			ON CONFLICT (partner_id, key) DO UPDATE SET owed = CASE WHEN b.taken = 0 THEN excluded.owed ELSE b.owed END, taken = b.taken + excluded.taken RETURNING owed::numeric, (taken - $4::numeric)::numeric`,
			w.Partner.Id, b.key, b.amount, a.amount).Scan(&b.owed, &b.taken); err != nil {
			return out, err
		}
	}
	if err := b.weigh(*s, c.BusinessDate); err != nil {
		return out, err
	}
	if err := b.allowed(w, a.currency.Code(), int32(a.currency.Decimals()), a.amount); err != nil {
		return out, err
	}
	if err := a.setClock(ctx, tx); err != nil {
		return out, err
	}
	o, err := a.fits(ctx, tx, w.Partner.Id)
	if err != nil {
		return out, err
	}
	name := w.Partner.Name
	if b.name != nil {
		name = *b.name
	}
	return m.place(ctx, tx, keys, c, desk, from, a, o, goal{number: who.number, filled: who, name: name, title: w.Partner.Name, total: in.Total, note: in.Note, signed: in.SignedBy, bill: &b, guest: guest})
}

// billBack makes a bill payable again by what came back.
func billBack(ctx context.Context, tx pgx.Tx, p row, amount decimal.Decimal) error {
	if p.BillKey == nil {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE payments.bill_paid SET taken = taken - $3 WHERE partner_id = $1 AND key = $2`, p.Partner, *p.BillKey, amount)
	return err
}

const tokenPlace = "payments.payment.token"

// keepToken keeps the code for prepaid power and sends it to the client.
func (m *Module) keepToken(ctx context.Context, tx pgx.Tx, keys *personal.Keys, p row, w partners.Way, token string) error {
	if token = cut(strings.TrimSpace(token), 100); p.Service != coreapi.ServiceBill || token == "" || w.Settings.Bills.Proof != coreapi.ProofToken {
		return nil
	}
	sealed, err := keys.Seal(tokenPlace, p.ID.String(), personal.New(token))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE payments.payment SET token = $2 WHERE id = $1`, p.ID, sealed); err != nil {
		return err
	}
	biller, err := p.bank(ctx, tx)
	if err != nil {
		return err
	}
	err = m.tells(ctx, tx, keys, p, tellToken, func(string) map[string]string {
		return map[string]string{"biller": biller.Name, "code": token, "reference": p.Reference}
	})
	return err
}

// AddToken adds the code for prepaid power to a payment that is shown.
func AddToken(ctx context.Context, q database.Querier, keys *personal.Keys, p *coreapi.PartnerPayment) error {
	if p.Bill == nil {
		return nil
	}
	w, err := partners.Of(ctx, q, p.Partner.Id, p.Settings)
	if err != nil {
		return err
	}
	p.Bill.WantsCode = w.Settings.Bills != nil && w.Settings.Bills.Proof == coreapi.ProofToken
	sent, err := openFilled(ctx, q, keys, p.Id)
	if err != nil {
		return err
	}
	if sent != nil {
		p.Bill.FilledIn = &sent
	}
	var sealed []byte
	if err := q.QueryRow(ctx, `SELECT token FROM payments.payment WHERE id = $1`, p.Id).Scan(&sealed); err != nil || sealed == nil {
		return err
	}
	open, err := keys.Open(ctx, tokenPlace, p.Id.String(), sealed)
	if err != nil {
		return err
	}
	p.Bill.Code = ptr(open.Reveal())
	return nil
}

// States gives what the accountants need to know of each biller.
func States(ctx context.Context, q database.Querier) (out coreapi.BillerStateList, err error) {
	out.Items = []coreapi.BillerState{}
	all, err := partners.List(ctx, q)
	if err != nil {
		return out, err
	}
	for _, p := range all {
		w, err := partners.Newest(ctx, q, p.Id)
		if isProblem(err) {
			continue // nobody wrote settings yet
		}
		if err != nil {
			return out, err
		}
		b := w.Settings.Bills
		if b == nil || partners.Service(w.Settings, coreapi.ServiceBill) == nil {
			continue
		}
		u, err := Unsettled(ctx, q, p.Id, nil)
		if err != nil {
			return out, err
		}
		x := coreapi.BillerState{Partner: coreapi.Named{Id: p.Id, Name: p.Name}, State: p.State, Arrives: coreapi.BillerStateArrives(b.Arrives), Currency: u.Currency, Net: u.Net, WePay: u.WePay, Commission: u.Commission, Differences: u.Differences,
			Fetches: leaves(w.Settings, coreapi.FileOfBills)}
		for _, l := range u.Lines {
			if l.What == coreapi.SettledPaid {
				x.Paid = l.Pieces
			}
		}
		if b.Arrives == coreapi.BillsFile {
			if err := q.QueryRow(ctx, `SELECT max(listed_on), count(*) FILTER (WHERE listed_on = last) FROM (SELECT listed_on, max(listed_on) OVER () AS last FROM payments.bill WHERE partner_id = $1) b`, p.Id).Scan(&x.FileDay, &x.FileBills); err != nil {
				return out, err
			}
		}
		out.Items = append(out.Items, x)
	}
	return out, nil
}

// BillLine is one bill in the file of a biller.
type BillLine struct {
	Partner, Number, Reference string
	Name, Period               *string
	Amount                     decimal.Decimal
	Due                        *day.Date
}

// AddBill keeps one bill. The same bill in a later file takes its place.
func AddBill(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, l BillLine) (id uuid.UUID, err error) {
	w, err := partners.Coded(ctx, tx, l.Partner)
	if err != nil {
		return id, httpapi.Wrong("partner", "partner_unknown", "no partner has this short code")
	}
	if b := w.Settings.Bills; b == nil || b.Arrives != coreapi.BillsFile {
		return id, httpapi.Wrong("partner", "bills_no_file", "the settings of this partner say that its bills come in another way")
	}
	number, err := customer(w, l.Number, "number")
	if err != nil {
		return id, err
	}
	for field, text := range map[string]*string{"reference": &l.Reference, "name": l.Name, "period": l.Period} {
		if text != nil && len([]rune(*text)) > 100 {
			return id, httpapi.Wrong(field, "text_long", "this has at most 100 signs")
		}
	}
	currency, err := organisation.Currency(ctx, tx, w.Settings.Money.Currency)
	if err != nil {
		return id, err
	}
	if _, err := money.FromDecimal(l.Amount, currency); err != nil || !l.Amount.IsPositive() {
		return id, httpapi.Wrong("amount", "amount_wrong", "write an amount above zero in "+currency.Code())
	}
	err = tx.QueryRow(ctx, `INSERT INTO payments.bill (partner_id, reference, number_found, name, amount, due_on, period, listed_on, change_id) VALUES ($1, $2, $3, $4, $5::numeric, $6, $7, $8, $9)
		ON CONFLICT (partner_id, reference) DO UPDATE SET number_found = excluded.number_found, name = excluded.name, amount = excluded.amount, due_on = excluded.due_on, period = excluded.period, listed_on = excluded.listed_on, change_id = excluded.change_id RETURNING id`,
		w.Partner.Id, l.Reference, keys.SearchValue(billPlace, number), l.Name, l.Amount.String(), l.Due, l.Period, c.BusinessDate, c.ID).Scan(&id)
	if err != nil {
		return id, err
	}
	top, err := organisation.TopOffice(ctx, tx)
	if err != nil {
		return id, err
	}
	return id, audit.Changed(ctx, tx, c, audit.Line{Record: BillRecord, ID: id, Office: top, New: map[string]any{"name": l.Reference, "biller": w.Partner.Name, "amount": currency.Code() + " " + l.Amount.StringFixed(int32(currency.Decimals()))}})
}

// BillsFound counts bills of a file and adds them up.
func BillsFound(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, sum decimal.Decimal, err error) {
	err = q.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount), 0)::numeric FROM payments.bill WHERE id = ANY($1)`, ids).Scan(&n, &sum)
	return n, sum, err
}
