package products

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// LoanAsk is what one loan adds to its product.
type LoanAsk struct {
	Amount decimal.Decimal
	Count  int              // zero takes the usual one
	Rate   *decimal.Decimal // as the product says it, for a year or a month; nothing takes the usual one
	Paid   day.Date         // out to the client
	First  day.Date         // the first payment, when it is agreed
	Move   calculation.Move // the calendar of the office; nothing leaves the dates as they are
}

// LoanFrom says where the terms come from. A loan keeps it, so everybody can
// see later by which rules it was made.
type LoanFrom struct {
	Product     uuid.UUID  `json:"product"`
	Name        string     `json:"name"`
	Version     int        `json:"version"`
	Rule        *uuid.UUID `json:"rule,omitempty"`
	RuleVersion int        `json:"rule_version,omitempty"`
	Currency    string     `json:"currency"`
	// IncomeStops: after so many late days interest is no income. Zero: never.
	IncomeStops int `json:"income_stops,omitempty"`
	// Later names the charges that come on their own day. They are not in the
	// contract, and a client must know them.
	Later []string `json:"later,omitempty"`
}

// LoanContract turns a product into the contract of one loan. The calculator,
// the application and the loan itself must all call it, so that they cannot
// give different results. Version zero is the one that counts on the day `on`;
// charges, taxes and the calculation rule are those of that day. The contract
// holds everything, so a running loan keeps it and never asks again.
func LoanContract(ctx context.Context, q database.Querier, id uuid.UUID, version int, on day.Date, ask LoanAsk) (contract calculation.Contract, from LoanFrom, err error) {
	l, from, err := loanOf(ctx, q, id, version, on)
	if err != nil {
		return contract, from, err
	}
	if err := limits(l.c, "", ask); err != nil {
		return contract, from, err
	}
	contract, err = l.contract(ask)
	return contract, from, err
}

func loanOf(ctx context.Context, q database.Querier, id uuid.UUID, version int, on day.Date) (l loan, from LoanFrom, err error) {
	r := newReader(ctx, q, false, uuid.Nil)
	r.on = on
	var found []stored
	if version > 0 {
		found, err = collect(ctx, q, `WHERE i.id = $1 AND i.kind = $2 AND v.version = $3`, id, Loan, version)
	} else {
		found, err = r.counting(id)
	}
	if err != nil {
		return l, from, err
	}
	if len(found) == 0 || found[0].kind != Loan || found[0].Status != coreapi.ItemActive {
		return l, from, wrong("product_id", "item_not_active", "this product does not count on this day")
	}
	c := content(found[0].Content)
	if err := r.currency(c.text("currency")); err != nil {
		return l, from, err
	}
	if l, err = r.loan(c); err != nil {
		return l, from, err
	}
	from = LoanFrom{Product: id, Name: found[0].Name, Version: found[0].Version, Currency: r.code, IncomeStops: l.c.number("income_stops"), Later: l.later}
	if l.rule != nil {
		from.Rule, from.RuleVersion = &l.rule.Id, l.rule.Version
	}
	return l, from, nil
}

// counting gives the version of a record that counts on the day of the
// reader. A plan that was replaced before its day never begins.
func (r *reader) counting(id uuid.UUID) ([]stored, error) {
	return collect(r.ctx, r.q, `WHERE i.id = $1 AND v.starts_on <= $2 AND v.status <> 'draft' ORDER BY v.version DESC LIMIT 1`, id, r.on)
}

// record gives what a record points to: the newest version, or the one that
// counts on the day of the reader.
func (r *reader) record(id uuid.UUID) (*coreapi.Item, error) {
	if r.on.IsZero() {
		_, last, err := latest(r.ctx, r.q, id)
		return last, err
	}
	found, err := r.counting(id)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 || found[0].Status != coreapi.ItemActive {
		names, err := Names(r.ctx, r.q, []uuid.UUID{id})
		if err != nil {
			return nil, err
		}
		return nil, wrong("product_id", "item_not_active", names[id]+" does not count on this day")
	}
	return &found[0].Item, nil
}

func (r *reader) currency(code string) error {
	c, err := organisation.Currency(r.ctx, r.q, code)
	r.takes(c)
	return err
}

func limits(c content, path string, ask LoanAsk) error {
	if err := within(c, path+"amount", "amount_least", "amount_most", ask.Amount); err != nil {
		return err
	}
	if ask.Count > 0 {
		if err := within(c, path+"count", "count_least", "count_most", decimal.NewFromInt(int64(ask.Count))); err != nil {
			return err
		}
	}
	if ask.Rate == nil {
		return nil
	}
	if c.text("rate_kind") != "fixed" {
		return wrong(path+"rate", "sample_outside", "the product sets the interest itself")
	}
	return within(c, path+"rate", "rate_least", "rate_most", *ask.Rate)
}

// loan is a product with everything that it points to.
type loan struct {
	c     content // with the calculation rule in it
	rule  *coreapi.Item
	r     *reader
	fees  []calculation.Fee
	late  []calculation.Fee // once for each late installment
	taxes []decimal.Decimal // on interest
	later []string
}

// merged puts the calculation rule of a product into its content.
func (r *reader) merged(c content) (content, *coreapi.Item, error) {
	if !c.yes("by_rule") {
		return c, nil, nil
	}
	rule, err := r.record(c.id("calculation_rule"))
	if err != nil || rule == nil {
		return nil, nil, err
	}
	out := maps.Clone(c)
	for name, v := range rule.Content {
		if name != "tests" {
			out[name] = v
		}
	}
	return out, rule, nil
}

func (r *reader) loan(c content) (l loan, err error) {
	l.r = r
	if l.c, l.rule, err = r.merged(c); err != nil {
		return l, err
	}
	if l.taxes, err = r.percents(l.c.id("interest_tax")); err != nil {
		return l, err
	}
	of := map[string]calculation.Of{"flat": calculation.NothingElse, "amount": calculation.Amount, "interest": calculation.AllInterest, "installment": calculation.OneInstallment}
	for _, id := range c.ids("charges") {
		ch, err := r.record(id)
		if err != nil {
			return l, err
		}
		x := content(ch.Content)
		f := calculation.Fee{Name: ch.Name, Of: of[x.text("type")], Amount: x.decimal("amount"), Percent: x.decimal("percent"), Least: x.decimal("least"), Most: x.decimal("most"), Optional: x.yes("optional")}
		if f.Taxes, err = r.percents(x.id("tax_group")); err != nil {
			return l, err
		}
		switch x.text("loan_when") {
		case "disbursal":
			f.When = calculation.AtPayout
			l.fees = append(l.fees, f)
		case "installment":
			f.When = calculation.EachInstallment
			l.fees = append(l.fees, f)
		case "overdue":
			l.late = append(l.late, f)
		default:
			l.later = append(l.later, ch.Name)
		}
	}
	slices.Sort(l.later)
	return l, nil
}

// percents gives each tax of a group. Each one is rounded by itself.
func (r *reader) percents(group uuid.UUID) (out []decimal.Decimal, err error) {
	if group == uuid.Nil {
		return nil, nil
	}
	g, err := r.record(group)
	if err != nil || g == nil {
		return nil, err
	}
	for _, id := range content(g.Content).ids("components") {
		t, err := r.record(id)
		if err != nil {
			return nil, err
		}
		out = append(out, content(t.Content).decimal("percent"))
	}
	return out, nil
}

// rates gives the yearly rate on the day of the payout, and those that are
// known already for later days.
func (l loan) rates(ask LoanAsk) (rate decimal.Decimal, later []calculation.RateChange, err error) {
	c := l.c
	switch c.text("rate_kind") {
	case "fixed":
		if rate = c.decimal("rate_usual"); ask.Rate != nil {
			rate = *ask.Rate
		}
		if c.text("rate_per") == "month" {
			rate = rate.Mul(decimal.NewFromInt(12))
		}
	case "floating":
		item, err := l.r.record(c.id("floating_rate"))
		if err != nil {
			return rate, nil, err
		}
		floating, margin := content(item.Content), c.decimal("margin")
		if rate, err = l.r.rateOn(floating, ask.Paid); err != nil {
			return rate, nil, err
		}
		rate = rate.Add(margin)
		days := column(floating.rows("periods"), textIn("from"))
		base, err := l.r.baseRate()
		if err != nil {
			return rate, nil, err
		}
		if base != nil && slices.ContainsFunc(floating.rows("periods"), func(p content) bool { return p.yes("on_base") }) {
			days = append(days, column(content(base.Content).rows("periods"), textIn("from"))...)
		}
		slices.Sort(days)
		last := rate
		for _, text := range slices.Compact(days) {
			from, err := day.Parse(text)
			if err != nil {
				return rate, nil, err
			}
			if !ask.Paid.Before(from) {
				continue
			}
			next, err := l.r.rateOn(floating, from)
			if err != nil {
				return rate, nil, err
			}
			if next = next.Add(margin); !next.Equal(last) {
				later, last = append(later, calculation.RateChange{From: from, Rate: next}), next
			}
		}
	}
	return rate, later, nil
}

var noLoan = wrong("sample.amount", "sample_impossible", "no loan can be made with these values")

func (l loan) contract(ask LoanAsk) (out calculation.Contract, err error) {
	c, r := l.c, calculation.Rounding{Decimals: int32(l.r.places), HalfEven: l.r.halfEven}
	if ask.Count == 0 {
		ask.Count = c.number("count_usual")
	}
	// A loan ends within a hundred years, so a wrong number cannot keep the
	// server busy.
	if perYear := map[string]int{"days": 365, "weeks": 52, "months": 12}[c.text("unit")]; ask.Count*c.number("every") > 100*perYear || ask.Paid.String() < "1950" || ask.Paid.String() > "2150" {
		return out, noLoan
	}
	rate, later, err := l.rates(ask)
	if err != nil {
		return out, err
	}
	x := calculation.Loan{Principal: ask.Amount, Rate: rate, Rates: later, Count: ask.Count, Every: c.number("every"), Unit: calculation.Unit(c.text("unit")), Paid: ask.Paid,
		EqualPrincipal: c.text("amortization") == "principal", AtTheEnd: c.text("amortization") == "end", Flat: c.text("method") == "flat", Compound: c.yes("compound"),
		YearDays: yearDaysOf(c), EvenMonths: c.text("days_month") == "30", Decimals: r.Decimals, HalfEven: r.HalfEven, Multiple: c.decimal("installment_multiple"), NominalInterest: c.yes("same_cost"),
		GracePrincipal: c.number("grace_principal"), GraceInterest: c.number("grace_interest"), InterestFree: c.number("interest_free"),
		Balloon: r.Percent(ask.Amount, c.decimal("balloon_percent")), Down: r.Percent(ask.Amount, c.decimal("down_payment_percent"))}
	switch c.text("amortization") {
	case "steps":
		x.Step, x.StepEvery = c.decimal("step_percent"), c.number("step_every")
	case "interest":
		x.GracePrincipal = ask.Count - 1
	}
	if ask.Move != nil || !ask.First.IsZero() || c.text("payment_day") == "fixed" {
		dating := calculation.Dating{Paid: ask.Paid, Count: ask.Count, Every: x.Every, Unit: x.Unit, First: ask.First, Move: ask.Move}
		if x.Unit == calculation.Months {
			dating.OnDay = c.number("day_of_month")
		}
		if x.Dates, err = dating.Dates(); err != nil {
			return out, noLoan
		}
	}
	out = calculation.Contract{Terms: calculation.Terms{Loan: x, Fees: slices.Clone(l.fees), InterestTaxes: l.taxes}, Order: orderOf(c), OldestFirst: c.yes("oldest_first"), Extra: calculation.Extra(c.text("extra_money")),
		CureAfter: c.number("cure_after"), Early: calculation.EarlyEnd{Percent: c.decimal("early_percent"), AllInterest: c.yes("early_all_interest")}}
	for n := range out.Terms.Fees {
		if f := &out.Terms.Fees[n]; f.When == calculation.AtPayout {
			// A fee that the client can refuse, or that depends on the interest,
			// cannot be a part of the loan.
			if f.How = c.text("fees_from"); f.How == "" || f.How == calculation.AddedToLoan && (f.Optional || f.Of == calculation.AllInterest || f.Of == calculation.OneInstallment) {
				f.How = calculation.PaidApart
			}
		}
	}
	switch {
	case c.has("recount"):
		out.Recount = calculation.Recount(c.text("recount"))
	case !c.yes("recalculates"):
		out.Recount = calculation.Never
	case c.text("calculated") == "daily":
		out.Recount = calculation.ByDay
	default:
		out.Recount = calculation.ByPayments
	}
	out.Penalty, err = l.penalty(ask.Amount, r)
	return out, err
}

// penalty takes the rate of the rule and the charge for a late installment.
func (l loan) penalty(principal decimal.Decimal, r calculation.Rounding) (p calculation.Penalty, err error) {
	c := l.c
	p = calculation.Penalty{Rate: c.decimal("penalty_rate"), On: calculation.PenaltyOn(c.text("penalty_on")), After: max(c.number("penalty_after"), c.number("days_before_arrears")), FromDue: c.yes("penalty_from_due"),
		MostPercent: c.decimal("penalty_most"), YearDays: yearDaysOf(c)}
	if p.YearDays == 0 {
		p.YearDays = 365
	}
	if len(l.late) > 1 || len(l.late) == 1 && p.Rate.IsPositive() {
		return p, wrong("content.charges", "penalty_twice", "only one penalty can count for a late installment")
	}
	for _, f := range l.late {
		p.Taxes = f.Taxes
		switch f.Of {
		case calculation.NothingElse:
			p.Amount = f.Amount
		case calculation.Amount:
			p.Amount = clamp(r.Percent(principal, f.Percent), f.Least, f.Most)
		default:
			p.Percent, p.OnceLeast, p.OnceMost = f.Percent, f.Least, f.Most
			if p.On = calculation.OnBoth; f.Of == calculation.AllInterest {
				p.On = calculation.OnInterest
			}
		}
	}
	return p, nil
}

func clamp(d, least, most decimal.Decimal) decimal.Decimal {
	if d = decimal.Max(d, least); most.IsPositive() {
		d = decimal.Min(d, most)
	}
	return d
}

// orderOf reads the order in which a payment pays the parts.
func orderOf(c content) (out []calculation.Slot) {
	if c.text("schedule") != "progressive" {
		for _, kind := range strings.Split(c.text("order"), "_") {
			if kind == "fee" { // a tax goes with the fee
				out = append(out, calculation.Slot{Kind: calculation.OfTax})
			}
			out = append(out, calculation.Slot{Kind: calculation.Kind(kind)})
		}
		return out
	}
	for _, row := range c.rows("order_rows") {
		when, kind, _ := strings.Cut(row.text("part"), "_")
		if when == "future" {
			continue // where extra money goes says that
		}
		if kind == "fee" {
			out = append(out, calculation.Slot{Kind: calculation.OfTax, When: when})
		}
		out = append(out, calculation.Slot{Kind: calculation.Kind(kind), When: when})
	}
	return out
}

// checkWay checks what a product and a calculation rule both say.
func checkWay(c content) error {
	flat := c.text("method") == "flat"
	if flat && (c.yes("recalculates") || c.has("recount") && c.text("recount") != "never") {
		name := "recalculates"
		if c.has("recount") {
			name = "recount"
		}
		return wrong("content."+name, "flat_recalculates", "flat interest stays the same after an early payment")
	}
	if flat && !slices.Contains([]string{"installments", "principal"}, c.text("amortization")) {
		return wrong("content.amortization", "field_wrong", "flat interest goes with equal installments or equal principal")
	}
	if err := twice("content.order_rows.%d.part", column(c.rows("order_rows"), textIn("part")), "row_twice", "this is there twice"); err != nil {
		return err
	}
	if c.text("schedule") == "progressive" && len(c.rows("order_rows")) != len(parts) {
		return wrong("content.order_rows", "order_parts", "put every part in its place: late, due and future amounts")
	}
	return nil
}

func checkLoan(r *reader, c content) error {
	for _, names := range [][]string{{"amount_least", "amount_usual", "amount_most"}, {"count_least", "count_usual", "count_most"}, {"rate_least", "rate_usual", "rate_most"}} {
		if err := order(c, names...); err != nil {
			return err
		}
	}
	if err := twice("content.cycles.%d.from", column(c.rows("cycles"), func(r content) int { return r.number("from") }), "row_twice", "this loan is there twice"); err != nil {
		return err
	}
	all, rule, err := r.merged(c)
	if err != nil {
		return err
	}
	for _, grace := range []string{"grace_principal", "grace_interest", "interest_free"} {
		if all.has(grace) && all.number(grace) >= c.number("count_usual") && all.number(grace) > 0 {
			if rule != nil {
				return wrong("content.calculation_rule", "grace_long", "at least one installment must be left after the grace of the rule")
			}
			return wrong("content."+grace, "grace_long", "at least one installment must be left after the grace")
		}
	}
	if c.number("days_before_default") > 0 && c.number("days_before_default") < c.number("days_before_arrears") {
		return wrong("content.days_before_default", "order_wrong", "default comes after arrears")
	}
	if rule == nil {
		if err := checkWay(c); err != nil {
			return err
		}
	}
	if err := twice("content.payment_funds.%d.payment_type_id", column(c.rows("payment_funds"), textIn("payment_type_id")), "row_twice", "this payment type is there twice"); err != nil {
		return err
	}
	charges := c.ids("charges")
	for n, row := range c.rows("charge_incomes") {
		if !slices.Contains(charges, row.id("charge")) {
			return wrong(fmt.Sprintf("content.charge_incomes.%d.charge", n), "charge_not_here", "add this charge to the product first")
		}
	}
	if err := twice("content.charge_incomes.%d.charge", column(c.rows("charge_incomes"), textIn("charge")), "row_twice", "this charge is there twice"); err != nil {
		return err
	}
	l, err := r.loan(c)
	if err != nil {
		return err
	}
	_, err = l.penalty(c.decimal("amount_usual"), calculation.Rounding{Decimals: int32(r.places), HalfEven: r.halfEven})
	return err
}

func tryLoan(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	ask := LoanAsk{Amount: c.decimal("amount_usual"), Count: s.number("count"), Paid: s.date("date")}
	if s.has("amount") {
		ask.Amount = s.decimal("amount")
	}
	if s.has("rate") && c.text("rate_kind") == "fixed" {
		ask.Rate = ptr(s.decimal("rate"))
	}
	if err := limits(c, "sample.", ask); err != nil {
		return out, err
	}
	l, err := r.loan(c)
	if err != nil {
		return out, err
	}
	contract, err := l.contract(ask)
	if err != nil {
		return out, err
	}
	o, err := contract.Terms.Offer()
	if err != nil {
		return out, noLoan
	}
	out.Columns = []string{"Number", "Date", "Principal", "Interest", "Charges", "Payment", "Left"}
	for _, i := range o.Plan {
		out.Rows = append(out.Rows, []string{fmt.Sprint(i.Number), i.Due.String(), r.money(i.Principal), r.money(i.Interest), r.money(i.Fees.Add(i.Tax)), r.money(i.Total()), r.money(i.Left)})
	}
	out.Facts = []coreapi.ItemFact{fact("Amount", r.money(o.Principal)), fact("Interest % a year", contract.Terms.Loan.Rate.String()), fact("Installment", r.money(o.Plan[0].Total())), fact("Interest", r.money(o.Interest)),
		fact("Charges", r.money(o.Fees.Add(o.Tax))), fact("Total cost", r.money(o.Cost)), fact("True cost % a year", o.Rate.StringFixed(2)), fact("Paid out", r.money(o.Payout))}
	if o.Apart.IsPositive() {
		out.Facts = append(out.Facts, fact("Paid at disbursal", r.money(o.Apart)))
	}
	if o.Optional.IsPositive() {
		out.Facts = append(out.Facts, fact("Charges that the client can refuse", r.money(o.Optional)))
	}
	if l.later != nil {
		out.Facts = append(out.Facts, fact("Not in this test", strings.Join(l.later, ", ")))
	}
	return out, nil
}
