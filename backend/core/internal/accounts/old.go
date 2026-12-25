package accounts

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
)

// Old is an account that comes from another system, as it is in the morning
// of the business date. What a new account must fulfil today, such as an age
// or the interest chart, does not count for it.
type Old struct {
	Number   string // there
	Since    day.Date
	Used     *day.Date // when the client used it last
	Currency string
	Balance  decimal.Decimal
	// Interest is what the account has earned and not got yet.
	Interest decimal.Decimal
	// Rate and PaidIn are only for deposits. PaidIn is what came in by parts,
	// without interest; nothing said: the whole balance.
	Rate   decimal.Decimal
	PaidIn *decimal.Decimal
	In     coreapi.AccountOpening
	// Block stops money, Held keeps some of it. An order can be ended only by
	// the compliance office.
	Block  *coreapi.StopWhat
	Held   *decimal.Decimal
	Order  bool
	Reason string
}

// Brought is what became of an old account: the key, or everything that is
// wrong.
type Brought struct {
	ID    uuid.UUID
	Wrong []httpapi.Problem
}

// Bring adds accounts from another system, hundreds in one go. The opening
// balances of the ledger hold all this money in one sum already, so each
// account takes its part out of that sum. A trial writes nothing.
func Bring(ctx context.Context, tx pgx.Tx, c change.Record, trial bool, list []Old) ([]Brought, error) {
	b := bringing{c: c, list: list, held: make([]*held, len(list)), out: make([]Brought, len(list)), terms: map[uuid.UUID]products.AccountTerms{}, officers: map[[2]uuid.UUID]error{}}
	ids := []uuid.UUID{}
	for _, o := range list {
		ids = append(ids, o.In.ClientId)
		for _, p := range o.In.People {
			ids = append(ids, p.ClientId)
		}
	}
	var err error
	if b.who, err = clients.Holders(ctx, tx, ids); err != nil {
		return nil, err
	}
	old := []numbers.Before{}
	at := []int{}
	for n := range list {
		if b.out[n].ID, err = uuid.NewV7(); err != nil {
			return nil, err
		}
		if err := b.read(ctx, tx, n); err != nil {
			return nil, err
		}
		if len(b.out[n].Wrong) == 0 {
			old, at = append(old, numbers.Before{Kind: coreapi.NumberSavings, Record: b.out[n].ID, Number: list[n].Number}), append(at, n)
		}
	}
	wrong, err := numbers.AddOld(ctx, tx, c, trial, old)
	if err != nil {
		return nil, err
	}
	good := []int{}
	for i, w := range wrong {
		if err := b.no(at[i], w); err != nil {
			return nil, err
		} else if w == nil {
			good = append(good, at[i])
		}
	}
	if trial || len(good) == 0 {
		return b.out, nil
	}
	return b.out, b.write(ctx, tx, good)
}

type bringing struct {
	c        change.Record
	list     []Old
	held     []*held
	out      []Brought
	who      map[uuid.UUID]clients.Holder
	terms    map[uuid.UUID]products.AccountTerms
	officers map[[2]uuid.UUID]error
}

// no notes what is wrong with an account, and gives back any other trouble.
func (b *bringing) no(n int, err error) error {
	var p httpapi.Problem
	if errors.As(err, &p) {
		b.out[n].Wrong = append(b.out[n].Wrong, p)
		return nil
	}
	return err
}

func (b *bringing) read(ctx context.Context, tx pgx.Tx, n int) error {
	o, today := b.list[n], b.c.BusinessDate
	client, there := b.who[o.In.ClientId]
	if !there {
		return b.no(n, httpapi.Wrong("client_id", "not_found", "this client does not exist"))
	}
	t, known := b.terms[o.In.ProductId]
	if !known {
		var err error
		if t, _, err = products.TermsOf(ctx, tx, o.In.ProductId, today); err != nil {
			return err
		}
		b.terms[o.In.ProductId] = t
	}
	if t.Version == 0 {
		return b.no(n, httpapi.Wrong("product_id", "item_not_active", "this product does not count today"))
	}
	h := &held{terms: t, moved: map[coreapi.MovementKind]decimal.Decimal{}, account: account{id: b.out[n].ID, kind: coreapi.AccountKind(t.Kind), client: o.In.ClientId, office: client.Office, staff: cmp.Or(o.In.StaffId, client.Staff), product: t.Product,
		currency: t.Currency.Code(), control: t.Books.Control, status: coreapi.AccountActive, openedOn: o.Since, activeOn: &o.Since, usedOn: today, broughtOn: &today}}
	b.held[n] = h
	people := asPeople(o.In.People)
	for _, check := range []func() error{
		func() error { return b.belongs(o, client, t) },
		func() error {
			switch {
			case o.Currency != h.currency:
				return httpapi.Wrong("currency", "field_wrong", "this product has "+h.currency)
			case today.Before(o.Since):
				return httpapi.Wrong("since", "date_wrong", "this day has not come yet")
			}
			return nil
		},
		func() error {
			if o.Used == nil {
				return nil
			}
			if h.usedOn = *o.Used; today.Before(h.usedOn) || h.usedOn.Before(o.Since) {
				return httpapi.Wrong("used", "date_wrong", "this is a day between the first one and today")
			}
			return nil
		},
		func() error { return h.rule(client.Kind, o.In.Signing, o.In.AllAbove, people) },
		func() error { return h.special(o.In, today, true) },
		func() (err error) {
			if o.In.Overdraft != nil {
				h.overdraft, err = h.lend(*o.In.Overdraft)
			}
			return err
		},
		func() error { return b.officer(ctx, tx, h) },
		func() error { return h.brings(o) },
		func() error { return h.goesOn(ctx, tx, o, today) },
		func() error { return h.stopped(o, today) },
	} {
		if err := b.no(n, check()); err != nil {
			return err
		}
	}
	return nil
}

// belongs checks who has the account. The ages and levels that the product
// asks for are for new clients.
func (b *bringing) belongs(o Old, client clients.Holder, t products.AccountTerms) error {
	x := t.Type
	x.AgeLeast, x.AgeMost, x.GuardianUntil, x.LevelLeast, x.Gender, x.Classification = 0, 0, 0, 0, "", ""
	if why := whyNot(x, client, b.c.BusinessDate); len(why) > 0 {
		return httpapi.Wrong("client_id", "client_does_not_fit", why[0])
	}
	t.Type = x
	return belongTo(b.who, t, b.c.BusinessDate, o.In.ClientId, o.In.People, nil)
}

func (b *bringing) officer(ctx context.Context, q database.Querier, h *held) error {
	if h.staff == nil {
		return nil
	}
	k := [2]uuid.UUID{*h.staff, h.office}
	err, known := b.officers[k]
	if !known {
		err = organisation.OfficerFor(ctx, q, "staff_id", k[0], k[1])
		b.officers[k] = err
	}
	return err
}

// brings checks the money.
func (h *held) brings(o Old) error {
	whole := func(d decimal.Decimal) bool { return d.Equal(d.Round(int32(h.terms.Currency.Decimals()))) }
	switch {
	case !whole(o.Balance):
		return httpapi.Wrong("balance", "too_many_decimals", "this currency has fewer digits after the point")
	case h.terms.Deposit != nil && !o.Balance.IsPositive():
		return httpapi.Wrong("balance", "too_little", "a deposit has more than zero")
	case o.Balance.IsNegative() && !h.terms.OverdraftMost.IsPositive():
		return httpapi.Wrong("balance", "too_little", "with this product no account is below zero")
	case o.Interest.IsNegative():
		return httpapi.Wrong("interest", "too_little", "this is not below zero")
	case o.PaidIn != nil && (o.PaidIn.IsNegative() || !whole(*o.PaidIn)):
		return httpapi.Wrong("paid_in", "amount_wrong", "write an amount with the decimals of the currency")
	}
	h.Balance = o.Balance
	return nil
}

// goesOn takes a deposit as it was agreed there. It goes on until its end.
func (h *held) goesOn(ctx context.Context, tx pgx.Tx, o Old, today day.Date) error {
	d, in := h.terms.Deposit, o.In.Deposit
	if d == nil {
		if in != nil {
			return httpapi.Wrong("deposit", "field_unknown", "this account has no term")
		}
		return nil
	}
	if in == nil {
		return httpapi.Wrong("deposit", "field_missing", "say how much and for how long")
	}
	amount, err := h.positive("deposit.amount", in.Amount)
	if err != nil {
		return err
	}
	if o.Rate.IsNegative() || o.Rate.GreaterThan(decimal.NewFromInt(100)) {
		return httpapi.Wrong("rate", "number_wrong", "a rate is between 0 and 100")
	}
	h.termsVersion = &h.terms.Version
	t := &term{round: 1, amount: amount, every: d.Every, everyUnit: d.EveryUnit, length: in.Term, unit: d.Unit, rate: o.Rate, status: coreapi.TermOpen, from: &o.Since, until: ptr(calculation.After(o.Since, in.Term, d.Unit))}
	if h.term = t; d.Every == 0 {
		t.everyUnit = d.Unit
	}
	t.agree(&h.terms)
	if missed := d.Missed; t.every > 0 && missed != nil {
		paid := []calculation.Movement{}
		if p := o.paidIn(); p.IsPositive() {
			paid = append(paid, calculation.Movement{Date: o.Since, Amount: p})
		}
		s, err := h.recurring().Look(paid, today, *missed)
		if err != nil {
			return err
		}
		for _, p := range s.Parts {
			if p.Late {
				t.late = append(t.late, p.Number) // what follows from it was done there
			}
		}
		if missed.Longer && len(t.late) > 0 {
			t.until = ptr(calculation.After(h.recurring().Until, len(t.late)*t.every, t.everyUnit))
		}
		if missed.LessFrom > 0 && len(t.late) >= missed.LessFrom && missed.Less.IsPositive() {
			t.less, t.rate = missed.Less, t.rate.Add(missed.Less) // the rate of the file is the lower one
		}
		t.look = h.lookNext(today)
	}
	if !today.Before(*t.until) {
		return httpapi.Wrong("deposit.term", "term_over", "this deposit ended on "+t.until.String()+"; pay it out or renew it before")
	}
	end := coreapi.TermEnd(d.Renewal)
	if in.OnEnd != nil {
		end = *in.OnEnd
	}
	return h.follows(ctx, tx, "deposit.", end, in.ToId, in.InterestTo)
}

func (o Old) paidIn() decimal.Decimal {
	if o.PaidIn != nil {
		return *o.PaidIn
	}
	return o.Balance
}

func (h *held) stopped(o Old, today day.Date) error {
	add := func(what coreapi.StopWhat, amount *decimal.Decimal) error {
		id, err := uuid.NewV7()
		s := stop{id: id, account: h.id, source: coreapi.StopClient, what: what, amount: amount, reason: o.Reason, from: today}
		if o.Order {
			s.source = coreapi.StopOrder
		}
		h.stops = append(h.stops, s)
		return err
	}
	if o.Block == nil && o.Held == nil {
		if o.Order || o.Reason != "" {
			return httpapi.Wrong("reason", "field_wrong", "nothing is blocked or held")
		}
		return nil
	}
	if o.Reason == "" {
		return httpapi.Wrong("reason", "field_missing", "say why it is blocked or held")
	}
	if len([]rune(o.Reason)) > 300 {
		return httpapi.Wrong("reason", "too_long", "this has more than 300 letters")
	}
	if o.Block != nil {
		if err := add(*o.Block, nil); err != nil {
			return err
		}
	}
	if o.Held != nil {
		if !o.Held.IsPositive() || !o.Held.Equal(o.Held.Round(int32(h.terms.Currency.Decimals()))) {
			return httpapi.Wrong("held", "amount_wrong", "write an amount above zero with the decimals of the currency")
		}
		return add(coreapi.StopAmount, o.Held)
	}
	return nil
}

// write adds the good ones.
func (b *bringing) write(ctx context.Context, tx pgx.Tx, good []int) error {
	c, wants, q := b.c, make([]numbers.Want, len(good)), &database.Queue{Tx: tx}
	for i, n := range good {
		h := b.held[n]
		wants[i] = numbers.Want{Kind: coreapi.NumberSavings, Record: h.id, Office: h.office, Product: h.terms.Code, Currency: h.currency}
	}
	given, err := numbers.GiveMany(ctx, tx, c, wants)
	if err != nil {
		return err
	}
	entries := []ledger.Entry{}
	for i, n := range good {
		h, o := b.held[n], b.list[n]
		h.number = given[i]
		if err := h.arrivesFrom(ctx, q, c, o); err != nil {
			return err
		}
		if err := audit.Changed(ctx, q, c, audit.Line{Record: Record, ID: h.id, Office: h.office, New: b.told(h, o)}); err != nil {
			return err
		}
		if !h.Balance.IsZero() {
			k := booking{}
			e := ledger.Entry{Source: "accounts.opening", SourceID: h.id, Office: h.office, Lines: []ledger.Line{
				k.line(h.terms.Currency, h.office, h.control, uuid.Nil, h.Balance.Neg()), k.line(h.terms.Currency, h.office, h.control, h.id, h.Balance)}}
			if k.err != nil {
				return k.err
			}
			entries = append(entries, e)
		}
	}
	if err := q.Send(ctx); err != nil {
		return err
	}
	booked, err := ledger.PostMany(ctx, tx, c, entries)
	if err != nil {
		return err
	}
	for _, n := range good {
		h, o := b.held[n], b.list[n]
		if hold, least := h.limits(h.Balance); !hold.IsZero() || !least.IsZero() {
			if err := ledger.SetLimits(ctx, q, h.id, hold, least); err != nil {
				return err
			}
		}
		// What was paid in by parts counts for them from the first day. All else
		// is only the balance of today.
		parts, on := []decimal.Decimal{h.Balance}, *h.broughtOn
		if h.term != nil && h.term.every > 0 {
			parts, on = []decimal.Decimal{o.paidIn(), h.Balance.Sub(o.paidIn())}, o.Since
		}
		sum := decimal.Zero
		for part, amount := range parts {
			if sum = sum.Add(amount); amount.IsZero() {
				continue
			}
			if part > 0 {
				on = *h.broughtOn
			}
			if _, err := q.Exec(ctx, `INSERT INTO accounts.movement (account_id, entry_id, kind, amount, balance, business_date, value_on, part) VALUES ($1, $2, 'opening', $3, $4, $5, $6, $7)`,
				h.id, booked[h.id].ID, amount, sum, c.BusinessDate, on, part); err != nil {
				return err
			}
		}
	}
	return q.Send(ctx)
}

// arrivesFrom writes an account that was open in another system.
func (h *held) arrivesFrom(ctx context.Context, q *database.Queue, c change.Record, o Old) error {
	text, err := json.Marshal(h.details)
	if err != nil {
		return err
	}
	if _, err := q.Exec(ctx, `
		INSERT INTO accounts.account (id, kind, number, client_id, office_id, staff_id, product_id, currency, control_id, status, signing, all_above, overdraft, details, opened_on, active_on, used_on, terms_version, brought_on, version, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, 1, $20)`,
		h.id, h.kind, h.number, h.client, h.office, h.staff, h.product, h.currency, h.control, h.status, h.signing, h.allAbove, h.overdraft, string(text), h.openedOn, h.activeOn, h.usedOn, h.termsVersion, h.broughtOn, c.ID); err != nil {
		return err
	}
	// Below zero the limit is there before the money.
	if err := ledger.OpenCustomer(ctx, q, c, ledger.CustomerAccount{ID: h.id, Account: h.control, Office: h.office, Currency: h.currency, Least: decimal.Min(h.Balance, decimal.Zero)}); err != nil {
		return err
	}
	var rate *decimal.Decimal
	if h.term != nil {
		rate = &h.terms.Rule.Bands[0].Rate
		if err := h.writeTerm(ctx, q); err != nil {
			return err
		}
	}
	e := h.terms.Rule.Arrive(o.Since, *h.broughtOn, o.Interest) // the opening balances have it
	if _, err := q.Exec(ctx, `INSERT INTO accounts.interest (account_id, began, through, inside, waits, booked, brought, brought_rate) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		h.id, e.Began, e.Through, e.Inside, e.Brought, e.Booked, o.Interest, rate); err != nil {
		return err
	}
	for _, s := range h.stops {
		if _, err := q.Exec(ctx, `INSERT INTO accounts.stop (id, account_id, source, what, amount, reason, from_on, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, s.id, h.id, s.source, s.what, s.amount, s.reason, s.from, c.ID); err != nil {
			return err
		}
	}
	return h.join(ctx, q, c, o.Since, asPeople(o.In.People))
}

func (b *bringing) told(h *held, o Old) map[string]any {
	name := func(id uuid.UUID) string { return b.who[id].Name + " (" + b.who[id].Number + ")" }
	out := map[string]any{"name": name(h.client), "number": h.number, "old number": o.Number, "kind": h.kind, "product": h.terms.Name, "office": h.office, "status": h.status, "signing": h.signing,
		"opened on": h.openedOn, "balance": h.money(h.Balance)}
	if o.Interest.IsPositive() {
		out["interest not paid yet"] = h.currency + " " + o.Interest.String()
	}
	if t := h.term; t != nil {
		out["deposit"], out["ends on"] = fmt.Sprintf("%s for %d %s, %s %% a year", h.money(t.amount), t.length, t.unit, o.Rate), t.until
	}
	for _, p := range o.In.People {
		key := string(p.Role) + "s"
		all, _ := out[key].([]string)
		out[key] = append(all, name(p.ClientId))
	}
	if h.overdraft.IsPositive() {
		out["overdraft"] = h.money(h.overdraft)
	}
	for _, s := range h.stops {
		what := string(s.what)
		if s.amount != nil {
			what = h.money(*s.amount)
		}
		all, _ := out["stops"].([]string)
		out["stops"] = append(all, what+": "+s.reason)
	}
	return out
}

// SumsOfOld gives how many of these accounts are there, and what they brought.
func SumsOfOld(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, balance, interest map[string]decimal.Decimal, err error) {
	rows, err := q.Query(ctx, `
		SELECT a.currency, count(*), coalesce(sum(m.amount), 0), coalesce(sum(i.brought), 0) FROM accounts.account a LEFT JOIN accounts.interest i ON i.account_id = a.id
			LEFT JOIN LATERAL (SELECT sum(amount) AS amount FROM accounts.movement WHERE account_id = a.id AND kind = 'opening') m ON true
		WHERE a.id = ANY($1) GROUP BY a.currency`, ids)
	if err != nil {
		return 0, nil, nil, err
	}
	balance, interest = map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	var currency string
	var count int
	var money, earned decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&currency, &count, &money, &earned}, func() error {
		n, balance[currency], interest[currency] = n+count, money, earned
		return nil
	})
	return n, balance, interest, err
}

// WithNumbers finds accounts by their numbers, here or in another system. An
// old number goes before a new one that looks the same.
func WithNumbers(ctx context.Context, q database.Querier, list []string) (map[string]uuid.UUID, error) {
	found, err := numbers.FindAll(ctx, q, list)
	out := map[string]uuid.UUID{}
	for number, all := range found {
		for _, f := range all {
			if _, there := out[number]; f.Kind == coreapi.NumberSavings && (!there || f.Old) {
				out[number] = f.Record
			}
		}
	}
	return out, err
}
