package loans

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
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
	"binascore.local/backend/platform/money"
)

// Old is a loan that ran in another system, as it is in the morning of the
// business date. What a new loan must fulfil does not count for it.
type Old struct {
	Number, Currency string
	Client, Product  uuid.UUID
	Officer, Group   *uuid.UUID
	Amount           decimal.Decimal // the whole loan
	PaidOn           day.Date
	Principal        decimal.Decimal // all that is still owed of it, also what is late
	Late             []calculation.Arrear
	Accrued          decimal.Decimal // interest of the days since the last payment day
	Ahead            decimal.Decimal // money of the client for the next payments
	Next             *day.Date
	Count            int
	Rate             *decimal.Decimal
	Payment          decimal.Decimal
	OnlyInterest     int
	Interest         *decimal.Decimal // with flat interest: all that is still to come
	LateMost         int
	LateBefore       int // late days that the loan keeps from before new terms
	Money            *uuid.UUID
	Automatic, Staff bool
	Purpose, Sector  *string
}

// Brought is what became of an old loan: the key, or everything that is wrong.
type Brought struct {
	ID    uuid.UUID
	Wrong []httpapi.Problem
}

type bringing struct {
	c         change.Record
	list      []Old
	loans     []*loan
	states    []calculation.State
	out       []Brought
	who       map[uuid.UUID]clients.Holder
	money     map[uuid.UUID]accounts.Brief
	products  map[uuid.UUID]products.LoansBrought
	units     map[string]money.Currency
	calendars map[uuid.UUID]organisation.Calendar
	officers  map[[2]uuid.UUID]error
	choices   map[string][]string
}

// Bring adds loans from another system, hundreds in one go. The opening
// balances of the ledger hold all this money in one sum already, so each loan
// takes its principal out of that sum. Interest, fees and penalties are on
// their accounts, which have no line for each loan. A trial writes nothing.
func Bring(ctx context.Context, tx pgx.Tx, c change.Record, trial bool, list []Old) ([]Brought, error) {
	b := bringing{c: c, list: list, loans: make([]*loan, len(list)), states: make([]calculation.State, len(list)), out: make([]Brought, len(list)), products: map[uuid.UUID]products.LoansBrought{},
		units: map[string]money.Currency{}, calendars: map[uuid.UUID]organisation.Calendar{}, officers: map[[2]uuid.UUID]error{}}
	var ids, from []uuid.UUID
	for _, o := range list {
		ids = append(ids, o.Client)
		if o.Money != nil {
			from = append(from, *o.Money)
		}
	}
	var err error
	if b.who, err = clients.Holders(ctx, tx, ids); err != nil {
		return nil, err
	}
	if b.money, err = accounts.Briefs(ctx, tx, from); err != nil {
		return nil, err
	}
	if b.choices, err = products.Choices(ctx, tx); err != nil {
		return nil, err
	}
	var old []numbers.Before
	var at []int
	for n := range list {
		if b.out[n].ID, err = uuid.NewV7(); err != nil {
			return nil, err
		}
		if err := b.no(n, b.read(ctx, tx, n)); err != nil {
			return nil, err
		}
		if len(b.out[n].Wrong) == 0 {
			old, at = append(old, numbers.Before{Kind: coreapi.NumberLoan, Record: b.out[n].ID, Number: list[n].Number}), append(at, n)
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

// no notes what is wrong with a loan, and gives back any other trouble.
func (b *bringing) no(n int, err error) error {
	var p httpapi.Problem
	if errors.As(err, &p) {
		b.out[n].Wrong = append(b.out[n].Wrong, p)
		return nil
	}
	return err
}

func (b *bringing) read(ctx context.Context, tx pgx.Tx, n int) (err error) {
	o, today := b.list[n], b.c.BusinessDate
	client, there := b.who[o.Client]
	if !there {
		return httpapi.Wrong("client", "not_found", "this client does not exist")
	}
	p, known := b.products[o.Product]
	if !known {
		if p, err = products.LoansToBring(ctx, tx, o.Product, today); err != nil {
			return at(err, map[string]string{"product_id": "product"})
		}
		b.products[o.Product] = p
	}
	currency, known := b.units[p.From.Currency]
	if !known {
		if currency, err = organisation.Currency(ctx, tx, p.From.Currency); err != nil {
			return err
		}
		b.units[p.From.Currency] = currency
	}
	calendar, known := b.calendars[client.Office]
	if !known {
		if calendar, err = organisation.ReadCalendar(ctx, tx, client.Office, today); err != nil {
			return err
		}
		b.calendars[client.Office] = calendar
	}
	due, err := o.fits(p.Flat, p.From.Currency, int32(currency.Decimals()), today)
	if err := b.no(n, err); err != nil {
		return err
	}
	for field, x := range map[string]struct {
		list  string
		value *string
	}{"sector": {"business_line", o.Sector}, "purpose": {"purpose", o.Purpose}} {
		if values, known := b.choices[x.list]; x.value != nil && known && !slices.Contains(values, *x.value) {
			_ = b.no(n, httpapi.Wrong(field, "not_in_list", "this is not one of the choices"))
		}
	}
	officer := cmp.Or(o.Officer, client.Staff)
	if officer == nil {
		_ = b.no(n, httpapi.Wrong("officer", "field_missing", "write who looks after the loan; the client has nobody"))
	} else if err := b.no(n, b.looks(ctx, tx, *officer, client.Office)); err != nil {
		return err
	}
	if o.Money != nil {
		if m := b.money[*o.Money]; m.Kind != coreapi.AccountSavings || m.Status != coreapi.AccountActive || m.Currency != p.From.Currency || m.Client != o.Client && (o.Group == nil || m.Client != *o.Group) {
			_ = b.no(n, httpapi.Wrong("money", "savings_wrong", "choose an active savings account of this client in "+p.From.Currency))
		}
	} else if o.Automatic {
		_ = b.no(n, httpapi.Wrong("money", "field_missing", "write the savings account that pays"))
	}
	if len(b.out[n].Wrong) > 0 {
		return nil
	}

	ask := products.ToBring{Agreed: o.Amount, Principal: o.Principal.Sub(due), Count: o.Count, Move: calendar.Due, Payment: o.Payment, OnlyInterest: o.OnlyInterest}
	if o.Next != nil {
		ask.First = *o.Next
	}
	if o.Rate != nil {
		ask.Rate = *o.Rate
	}
	if o.Interest != nil {
		ask.FlatInterest = *o.Interest
	}
	contract, err := p.Contract(ask)
	if err != nil {
		return at(err, nil)
	}
	contract.Brought, contract.LateBefore = &calculation.Brought{Dues: o.Late, Accrued: o.Accrued, Held: o.Ahead}, o.LateBefore
	if contract.CureAfter == 0 {
		contract.CureAfter = cureAfter
	}
	l := &loan{id: b.out[n].ID, client: o.Client, group: o.Group, office: client.Office, officer: *officer, product: o.Product, money: o.Money, control: p.Books.Portfolio, currency: currency, amount: o.Amount, contract: contract, from: p.From,
		status: coreapi.LoanRuns, paidOn: o.PaidOn, purpose: o.Purpose, sector: o.Sector, insider: o.Staff, counts: p.Books.Counts, automatic: o.Automatic, lateMost: o.LateMost}
	if err := l.keeps(p.Books); err != nil {
		return err
	}
	s, err := l.state(today)
	if err != nil {
		return httpapi.Wrong("count", "sample_impossible", "no payments can be worked out with these values")
	}
	if l.booked, err = l.target(s); err != nil {
		return httpapi.Wrong("late", "books_missing", "the product has no ledger account for these fees or taxes")
	}
	if _, nowhere := l.booked[uuid.Nil]; nowhere {
		return httpapi.Wrong("late", "books_missing", "the product has no ledger account for these amounts")
	}
	l.stands(s)
	b.loans[n], b.states[n] = l, s
	return nil
}

func (b *bringing) looks(ctx context.Context, q database.Querier, officer, office uuid.UUID) error {
	k := [2]uuid.UUID{officer, office}
	err, known := b.officers[k]
	if !known {
		err = organisation.OfficerFor(ctx, q, "officer", k[0], k[1])
		b.officers[k] = err
	}
	return err
}

// fits checks the values of a loan with each other. It gives the principal
// that was due already.
func (o Old) fits(flat bool, currency string, places int32, today day.Date) (due decimal.Decimal, err error) {
	if o.Currency != currency {
		return due, httpapi.Wrong("currency", "field_wrong", "this product has "+currency)
	}
	whole := map[string]decimal.Decimal{"amount": o.Amount, "principal": o.Principal, "ahead": o.Ahead, "payment": o.Payment}
	if o.Interest != nil {
		whole["interest"] = *o.Interest
	}
	for n, d := range o.Late {
		at := fmt.Sprintf("late.%d.", n)
		for name, x := range map[string]decimal.Decimal{"principal": d.Principal, "interest": d.Interest, "fee": d.Fee, "penalty": d.Penalty, "tax": d.Tax} {
			whole[at+name] = x
		}
		if due = due.Add(d.Principal); today.Before(d.On) || d.On.Before(o.PaidOn) {
			return due, httpapi.Wrong(at+"on", "date_wrong", "this is a day from the payout until today")
		}
		if n > 0 && !o.Late[n-1].On.Before(d.On) {
			return due, httpapi.Wrong(at+"on", "date_wrong", "write the oldest payment first, and each day once")
		}
		if !d.Total().IsPositive() {
			return due, httpapi.Wrong(at+"on", "too_little", "write what is not paid of this payment")
		}
	}
	for field, d := range whole {
		if d.IsNegative() || !d.Equal(d.Round(places)) {
			return due, httpapi.Wrong(field, "amount_wrong", "write an amount that is not below zero, with the decimals of the currency")
		}
	}
	coming := o.Principal.Sub(due)
	switch {
	case !o.Amount.IsPositive():
		return due, httpapi.Wrong("amount", "too_little", "write what the client got")
	case today.Before(o.PaidOn):
		return due, httpapi.Wrong("paid_on", "date_wrong", "this day has not come yet")
	case o.Principal.GreaterThan(o.Amount):
		return due, httpapi.Wrong("principal", "too_much", "this is more than the loan was")
	case coming.IsNegative():
		return due, httpapi.Wrong("principal", "too_little", "the late payments have more principal than this")
	case o.Accrued.IsNegative():
		return due, httpapi.Wrong("accrued", "too_little", "this is not below zero")
	case o.Ahead.IsPositive() && len(o.Late) > 0:
		return due, httpapi.Wrong("ahead", "field_wrong", "a loan with late payments has no money for later ones")
	}
	if coming.IsZero() {
		if len(o.Late) == 0 {
			return due, httpapi.Wrong("principal", "too_little", "nothing is owed; leave out loans that are paid back")
		}
		if o.Next != nil || o.Count > 0 || o.Accrued.IsPositive() || o.Interest != nil && o.Interest.IsPositive() {
			return due, httpapi.Wrong("next", "field_wrong", "all principal is late already, so no payment is still to come")
		}
		return due, nil
	}
	switch {
	case o.Next == nil:
		return due, httpapi.Wrong("next", "field_missing", "write the day of the next payment")
	case !today.Before(*o.Next):
		return due, httpapi.Wrong("next", "date_wrong", "this is after today; a payment of today is one that was due")
	case o.Count < 1:
		return due, httpapi.Wrong("count", "field_missing", "write how many payments are still to come")
	case o.OnlyInterest < 0 || o.OnlyInterest >= o.Count:
		return due, httpapi.Wrong("only_interest", "number_wrong", "at least the last payment pays back principal")
	case flat && o.Interest == nil:
		return due, httpapi.Wrong("interest", "field_missing", "the product has flat interest: write all interest that is still to come")
	case flat && o.Accrued.GreaterThan(*o.Interest):
		return due, httpapi.Wrong("accrued", "too_much", "this is a part of the interest that is still to come")
	case !flat && o.Interest != nil:
		return due, httpapi.Wrong("interest", "field_unknown", "only a product with flat interest needs this")
	case !flat && o.Rate == nil:
		return due, httpapi.Wrong("rate", "field_missing", "write the rate that counts now")
	case o.Rate != nil && (o.Rate.IsNegative() || o.Rate.GreaterThan(decimal.NewFromInt(100))):
		return due, httpapi.Wrong("rate", "number_wrong", "a rate is between 0 and 100")
	}
	return due, nil
}

// keeps fits the books of the product to a loan that came in the middle.
func (l *loan) keeps(b products.LoanBooks) error {
	if t := l.contract.Terms; t.Loan.Principal.IsPositive() {
		offer, err := t.Offer()
		if err != nil {
			return httpapi.Wrong("count", "sample_impossible", "no payments can be worked out with these values")
		}
		if l.books, _, err = booksFor(b, t, offer); err != nil {
			return err
		}
		l.monthly, err = inAMonth(l.contract, coreapi.LoanAnswer{Repaid: offer.Repaid.String()})
		return err
	}
	// Nothing is to come, so nothing says how much each fee brings.
	l.books = kept{LoanBooks: b}
	for n, f := range l.contract.Terms.Fees {
		if f.When != calculation.EachInstallment {
			continue
		}
		l.books.FeeWeights = append(l.books.FeeWeights, decimal.NewFromInt(1))
		if !slices.ContainsFunc(l.books.FeeTo, func(s share) bool { return s.Account == b.Charges[n].Income }) {
			l.books.FeeTo = append(l.books.FeeTo, share{Account: b.Charges[n].Income, Weight: decimal.NewFromInt(1)})
		}
	}
	return nil
}

// since is the first day that this system knows of a loan.
func (l *loan) since() day.Date {
	if l.contract.Brought != nil {
		return l.contract.Terms.Loan.Paid
	}
	return l.paidOn
}

// write adds the good ones.
func (b *bringing) write(ctx context.Context, tx pgx.Tx, good []int) error {
	c, wants, q := b.c, make([]numbers.Want, len(good)), &database.Queue{Tx: tx}
	for i, n := range good {
		l := b.loans[n]
		wants[i] = numbers.Want{Kind: coreapi.NumberLoan, Record: l.id, Office: l.office, Product: b.products[l.product].Books.Code, Currency: l.currency.Code()}
	}
	given, err := numbers.GiveMany(ctx, tx, c, wants)
	if err != nil {
		return err
	}
	entries := []ledger.Entry{}
	for i, n := range good {
		l := b.loans[n]
		l.number = given[i]
		if err := ledger.OpenCustomer(ctx, q, c, ledger.CustomerAccount{ID: l.id, Account: l.control, Office: l.office, Currency: l.currency.Code()}); err != nil {
			return err
		}
		if err := l.insert(ctx, q, c); err != nil {
			return err
		}
		if err := audit.Changed(ctx, q, c, audit.Line{Record: AccountRecord, ID: l.id, Office: l.office, New: b.told(l, b.list[n])}); err != nil {
			return err
		}
		if l.principal.IsZero() {
			continue
		}
		owed, err := l.line(l.control, l.principal.Neg())
		if err != nil {
			return err
		}
		sum, err := l.line(l.control, l.principal)
		if err != nil {
			return err
		}
		sum.Customer = uuid.Nil
		entries = append(entries, ledger.Entry{Source: "loans.opening", SourceID: l.id, Office: l.office, Lines: []ledger.Line{owed, sum}})
	}
	if err := q.Send(ctx); err != nil {
		return err
	}
	booked, err := ledger.PostMany(ctx, tx, c, entries)
	if err != nil {
		return err
	}
	for _, n := range good {
		l, s := b.loans[n], b.states[n]
		x := calculation.Amounts{}.Sub(s.Owed())
		x.Principal, x.Interest = l.principal.Neg(), x.Interest.Sub(s.Accrued)
		if err := l.moved(ctx, q, c, movement{entry: booked[l.id].ID, kind: coreapi.LoanBrought, amount: l.principal, Amounts: x}); err != nil {
			return err
		}
	}
	return q.Send(ctx)
}

func (b *bringing) told(l *loan, o Old) map[string]any {
	who := b.who[l.client]
	out := map[string]any{"name": who.Name + " (" + who.Number + ")", "what": "Came from another system", "number": l.number, "old number": o.Number, "product": l.from.Name, "status": statusNames[l.status], "amount": l.words(l.amount), "paid out on": l.paidOn,
		"principal": l.words(l.principal)}
	if len(o.Late) > 0 {
		out["due and not paid"], out["late days"] = l.words(l.owed), l.lateDays
	}
	if o.Accrued.IsPositive() {
		out["interest not due yet"] = l.currency.Code() + " " + o.Accrued.String()
	}
	if o.Ahead.IsPositive() {
		out["paid for later"] = l.words(o.Ahead)
	}
	if o.Next != nil {
		out["next payment"], out["payments to come"] = *l.nextOn, o.Count
	}
	if o.Rate != nil {
		out["interest rate"] = *o.Rate
	}
	if o.Automatic {
		out["by itself"] = true
	}
	return out
}

// SumsOfOld gives how many of these loans are there, and what they brought by
// currency: principal, and interest, fees, penalties and taxes together.
func SumsOfOld(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, principal, costs map[string]decimal.Decimal, err error) {
	rows, err := q.Query(ctx, `
		SELECT a.currency, count(*), coalesce(sum(m.principal), 0), coalesce(sum(m.costs), 0) FROM loans.account a
			LEFT JOIN LATERAL (SELECT -sum(principal) AS principal, -sum(interest + fees + penalties + tax) AS costs FROM loans.movement WHERE loan_id = a.id AND kind = 'brought') m ON true
		WHERE a.id = ANY($1) GROUP BY a.currency`, ids)
	if err != nil {
		return 0, nil, nil, err
	}
	principal, costs = map[string]decimal.Decimal{}, map[string]decimal.Decimal{}
	var currency string
	var count int
	var owed, more decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&currency, &count, &owed, &more}, func() error {
		n, principal[currency], costs[currency] = n+count, owed, more
		return nil
	})
	return n, principal, costs, err
}
