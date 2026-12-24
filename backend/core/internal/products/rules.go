package products

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/day"
)

var hundred = decimal.NewFromInt(100)

func fact(name, value string) coreapi.ItemFact { return coreapi.ItemFact{Name: name, Value: value} }

func (r *reader) money(d decimal.Decimal) string          { return d.StringFixed(int32(r.places)) }
func (r *reader) round(d decimal.Decimal) decimal.Decimal { return d.Round(int32(r.places)) }

// order checks that values do not fall: smallest, usual, largest.
func order(c content, names ...string) error { return ordered("content.", c, names...) }

func ordered(path string, c content, names ...string) error {
	last := ""
	for _, n := range names {
		if !c.has(n) {
			continue
		}
		if last != "" && figure(c, n).LessThan(figure(c, last)) {
			return wrong(path+n, "order_wrong", "this is less than the value before it")
		}
		last = n
	}
	return nil
}

func figure(c content, name string) decimal.Decimal {
	d, _ := decimal.NewFromString(fmt.Sprint(c[name]))
	return d
}

func twice[T comparable](path string, list []T, code, message string) error {
	seen := map[T]bool{}
	for n, v := range list {
		if seen[v] {
			return wrong(fmt.Sprintf(path, n), code, message)
		}
		seen[v] = true
	}
	return nil
}

func column[T any](rows []content, get func(content) T) []T {
	out := make([]T, len(rows))
	for n, r := range rows {
		out[n] = get(r)
	}
	return out
}

func textIn(name string) func(content) string { return func(c content) string { return c.text(name) } }

func checkLoan(_ *reader, c content) error {
	for _, names := range [][]string{{"amount_least", "amount_usual", "amount_most"}, {"count_least", "count_usual", "count_most"}, {"rate_least", "rate_usual", "rate_most"}} {
		if err := order(c, names...); err != nil {
			return err
		}
	}
	if err := twice("content.cycles.%d.from", column(c.rows("cycles"), func(r content) int { return r.number("from") }), "row_twice", "this loan is there twice"); err != nil {
		return err
	}
	for _, grace := range []string{"grace_principal", "grace_interest", "interest_free"} {
		if c.number(grace) >= c.number("count_usual") && c.has(grace) {
			return wrong("content."+grace, "grace_long", "at least one installment must be left after the grace")
		}
	}
	if c.number("days_before_default") > 0 && c.number("days_before_default") < c.number("days_before_arrears") {
		return wrong("content.days_before_default", "order_wrong", "default comes after arrears")
	}
	if c.text("method") == "flat" && c.yes("recalculates") {
		return wrong("content.recalculates", "flat_recalculates", "flat interest stays the same after an early payment")
	}
	if err := twice("content.order_rows.%d.part", column(c.rows("order_rows"), textIn("part")), "row_twice", "this is there twice"); err != nil {
		return err
	}
	if c.text("schedule") == "progressive" && len(c.rows("order_rows")) != len(parts) {
		return wrong("content.order_rows", "order_parts", "put every part in its place: late, due and future amounts")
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
	return twice("content.charge_incomes.%d.charge", column(c.rows("charge_incomes"), textIn("charge")), "row_twice", "this charge is there twice")
}

func yearDaysOf(c content) int { n, _ := strconv.Atoi(c.text("days_year")); return n }

func within(c content, path, least, most string, v decimal.Decimal) error {
	if c.has(least) && v.LessThan(figure(c, least)) || c.has(most) && v.GreaterThan(figure(c, most)) {
		return wrong(path, "sample_outside", "this is outside the limits of the product")
	}
	return nil
}

func tryLoan(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	amount, count, rate := c.decimal("amount_usual"), c.number("count_usual"), c.decimal("rate_usual")
	if s.has("amount") {
		amount = s.decimal("amount")
	}
	if s.has("count") {
		count = s.number("count")
	}
	if err := within(c, "sample.amount", "amount_least", "amount_most", amount); err != nil {
		return out, err
	}
	if err := within(c, "sample.count", "count_least", "count_most", decimal.NewFromInt(int64(count))); err != nil {
		return out, err
	}
	switch c.text("rate_kind") {
	case "floating":
		_, last, err := latest(r.ctx, r.q, c.id("floating_rate"))
		if err != nil {
			return out, err
		}
		if rate, err = r.rateOn(content(last.Content), s.date("date")); err != nil {
			return out, err
		}
		rate = rate.Add(c.decimal("margin"))
	case "fixed":
		if s.has("rate") {
			rate = s.decimal("rate")
		}
		if err := within(c, "sample.rate", "rate_least", "rate_most", rate); err != nil {
			return out, err
		}
		if c.text("rate_per") == "month" {
			rate = rate.Mul(decimal.NewFromInt(12))
		}
	}
	plan, err := calculation.Schedule(calculation.Loan{Principal: amount, Rate: rate, Count: count, Every: c.number("every"), Unit: calculation.Unit(c.text("unit")), Paid: s.date("date"),
		EqualPrincipal: c.text("amortization") == "principal", Flat: c.text("method") == "flat", YearDays: yearDaysOf(c), EvenMonths: c.text("days_month") == "30",
		Decimals: int32(r.places), Multiple: c.decimal("installment_multiple")})
	if err != nil {
		return out, wrong("sample.amount", "sample_impossible", "no loan can be made with these values")
	}
	interest, atOnce, each, later := decimal.Zero, decimal.Zero, decimal.Zero, []string(nil)
	for _, i := range plan {
		interest = interest.Add(i.Interest)
	}
	for _, id := range c.ids("charges") {
		_, ch, err := latest(r.ctx, r.q, id)
		if err != nil {
			return out, err
		}
		cost := r.cost(content(ch.Content), amount, interest, plan[0].Total())
		tax, _, err := r.taxes(content(ch.Content).id("tax_group"), cost)
		if err != nil {
			return out, err
		}
		switch content(ch.Content).text("loan_when") {
		case "disbursal":
			atOnce = atOnce.Add(cost).Add(tax)
		case "installment":
			each = each.Add(cost).Add(tax)
		default:
			later = append(later, ch.Name)
		}
	}
	out.Columns = []string{"Number", "Date", "Principal", "Interest", "Charges", "Payment", "Left"}
	for _, i := range plan {
		out.Rows = append(out.Rows, []string{fmt.Sprint(i.Number), i.Due.String(), r.money(i.Principal), r.money(i.Interest), r.money(each), r.money(i.Total().Add(each)), r.money(i.Left)})
	}
	charges := atOnce.Add(each.Mul(decimal.NewFromInt(int64(count))))
	out.Facts = []coreapi.ItemFact{fact("Amount", r.money(amount)), fact("Interest % a year", rate.String()), fact("Installment", r.money(plan[0].Total().Add(each))), fact("Interest", r.money(interest)),
		fact("Charges", r.money(charges)), fact("Total cost", r.money(interest.Add(charges)))}
	if atOnce.IsPositive() {
		out.Facts = append(out.Facts, fact("Paid at disbursal", r.money(atOnce)))
	}
	for name, label := range map[string]string{"grace_principal": "grace", "grace_interest": "grace", "interest_free": "grace", "down_payment": "down payment"} {
		if c.number(name) > 0 || c.yes(name) {
			later = append(later, label)
		}
	}
	if later != nil {
		slices.Sort(later)
		out.Facts = append(out.Facts, fact("Not in this test", strings.Join(slices.Compact(later), ", ")))
	}
	return out, nil
}

// cost works out a charge.
func (r *reader) cost(charge content, amount, interest, installment decimal.Decimal) decimal.Decimal {
	on := map[string]decimal.Decimal{"amount": amount, "interest": interest, "installment": installment}
	if charge.text("type") == "flat" {
		return charge.decimal("amount")
	}
	d := r.round(on[charge.text("type")].Mul(charge.decimal("percent")).Div(hundred))
	if charge.has("least") {
		d = decimal.Max(d, charge.decimal("least"))
	}
	if charge.has("most") {
		d = decimal.Min(d, charge.decimal("most"))
	}
	return d
}

// taxes works out each tax of a group.
func (r *reader) taxes(group uuid.UUID, on decimal.Decimal) (all decimal.Decimal, facts []coreapi.ItemFact, err error) {
	if group == uuid.Nil {
		return all, nil, nil
	}
	_, g, err := latest(r.ctx, r.q, group)
	if err != nil || g == nil {
		return all, nil, err
	}
	for _, id := range content(g.Content).ids("components") {
		_, t, err := latest(r.ctx, r.q, id)
		if err != nil {
			return all, nil, err
		}
		tax := r.round(on.Mul(content(t.Content).decimal("percent")).Div(hundred))
		all, facts = all.Add(tax), append(facts, fact(t.Name, r.money(tax)))
	}
	return all, facts, nil
}

func (r *reader) taxPercent(group uuid.UUID) (all decimal.Decimal, err error) {
	if group == uuid.Nil {
		return all, nil
	}
	_, g, err := latest(r.ctx, r.q, group)
	if err != nil || g == nil {
		return all, err
	}
	for _, id := range content(g.Content).ids("components") {
		_, t, err := latest(r.ctx, r.q, id)
		if err != nil {
			return all, err
		}
		all = all.Add(content(t.Content).decimal("percent"))
	}
	return all, nil
}

func checkSavings(_ *reader, c content) error {
	if c.yes("dormancy") {
		if err := order(c, "days_inactive", "days_dormant", "days_unclaimed"); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) savings(c content, balance, rate decimal.Decimal, from, until day.Date) ([]calculation.Posting, error) {
	tax, err := r.taxPercent(c.id("tax_group"))
	if err != nil {
		return nil, err
	}
	list, err := calculation.Interest(calculation.Savings{Balance: balance, Rate: rate, From: from, Until: until, YearDays: yearDaysOf(c), Compounded: calculation.Period(c.text("compounding")),
		Posted: calculation.Period(c.text("posted")), Tax: tax, Decimals: int32(r.places)})
	if err != nil {
		return nil, wrong("sample.date", "sample_impossible", "nothing can be calculated with these values")
	}
	return list, nil
}

func trySavings(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	balance, rate := s.decimal("balance"), c.decimal("rate")
	if balance.LessThan(c.decimal("balance_for_interest")) {
		rate = decimal.Zero
	}
	list, err := r.savings(c, balance, rate, s.date("date"), calculation.After(s.date("date"), s.number("months"), calculation.Months))
	if err != nil {
		return out, err
	}
	interest, tax := decimal.Zero, decimal.Zero
	out.Columns = []string{"Date", "Interest", "Tax", "Balance"}
	for _, p := range list {
		interest, tax = interest.Add(p.Interest), tax.Add(p.Tax)
		out.Rows = append(out.Rows, []string{p.Date.String(), r.money(p.Interest), r.money(p.Tax), r.money(p.Balance)})
	}
	out.Facts = []coreapi.ItemFact{fact("Interest", r.money(interest)), fact("Tax", r.money(tax)), fact("Balance at the end", r.money(list[len(list)-1].Balance))}
	return out, nil
}

func checkDeposit(_ *reader, c content) error {
	for _, names := range [][]string{{"deposit_least", "deposit_usual", "deposit_most"}, {"term_least", "term_most"}, {"lock_in", "term_most"}} {
		if err := order(c, names...); err != nil {
			return err
		}
	}
	chart := c.rows("chart")
	for n, row := range chart {
		path := fmt.Sprintf("content.chart.%d.", n)
		if err := ordered(path, row, "term_from", "term_to"); err != nil {
			return err
		}
		if err := ordered(path, row, "amount_from", "amount_to"); err != nil {
			return err
		}
		for _, other := range chart[:n] {
			if overlap(row, other, "term_from", "term_to") && overlap(row, other, "amount_from", "amount_to") {
				return wrong(path+"term_from", "rows_overlap", "two rows of the chart count for the same deposit")
			}
		}
	}
	for _, term := range []string{"term_least", "term_most"} {
		if _, found := chartRate(c, c.number(term), c.decimal("deposit_usual")); !found {
			return wrong("content.chart", "chart_gap", fmt.Sprintf("the chart has no rate for the usual deposit and a term of %d", c.number(term)))
		}
	}
	for n, row := range c.rows("extra_rates") {
		if _, err := strconv.Atoi(row.text("value")); row.text("field") == "age" && err != nil {
			return wrong(fmt.Sprintf("content.extra_rates.%d.value", n), "number_wrong", "an age is a number")
		} else if row.text("field") != "age" && row.text("is") != "equal" {
			return wrong(fmt.Sprintf("content.extra_rates.%d.is", n), "field_wrong", "only an age can be less or more")
		}
	}
	return nil
}

func overlap(a, b content, from, to string) bool {
	return (!a.has(to) || !figure(b, from).GreaterThan(figure(a, to))) && (!b.has(to) || !figure(a, from).GreaterThan(figure(b, to)))
}

func holds(c content, from, to string, v decimal.Decimal) bool {
	return !v.LessThan(figure(c, from)) && (!c.has(to) || !v.GreaterThan(figure(c, to)))
}

func chartRate(c content, term int, amount decimal.Decimal) (decimal.Decimal, bool) {
	for _, row := range c.rows("chart") {
		if holds(row, "term_from", "term_to", decimal.NewFromInt(int64(term))) && holds(row, "amount_from", "amount_to", amount) {
			return row.decimal("rate"), true
		}
	}
	return decimal.Zero, false
}

// deposit reads the sample of a fixed or recurring deposit.
func (r *reader) deposit(c, s content) (amount, rate decimal.Decimal, until day.Date, err error) {
	amount = c.decimal("deposit_usual")
	if s.has("amount") {
		amount = s.decimal("amount")
	}
	term := s.number("term")
	if err = within(c, "sample.amount", "deposit_least", "deposit_most", amount); err != nil {
		return
	}
	if err = within(c, "sample.term", "term_least", "term_most", decimal.NewFromInt(int64(term))); err != nil {
		return
	}
	if m := c.number("term_multiple"); m > 0 && (term-c.number("term_least"))%m != 0 {
		err = wrong("sample.term", "sample_outside", fmt.Sprintf("a term is %d and then in multiples of %d", c.number("term_least"), m))
		return
	}
	rate, found := chartRate(c, term, amount)
	if !found {
		err = wrong("sample.amount", "chart_gap", "the interest chart has no rate for this amount and term")
	}
	return amount, rate, calculation.After(s.date("date"), term, calculation.Unit(c.text("term_unit"))), err
}

func depositFacts(r *reader, c content, rate, paid, interest, tax decimal.Decimal, until day.Date) []coreapi.ItemFact {
	facts := []coreapi.ItemFact{fact("Interest % a year", rate.String()), fact("Paid in", r.money(paid)), fact("Interest", r.money(interest)), fact("Tax", r.money(tax)),
		fact("Paid out", r.money(paid.Add(interest).Sub(tax))), fact("On", until.String())}
	if c.yes("early_penalty") {
		facts = append(facts, fact("Interest % after early closing", decimal.Max(rate.Sub(c.decimal("early_penalty_rate")), decimal.Zero).String()))
	}
	return facts
}

func tryDeposit(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	amount, rate, until, err := r.deposit(c, s)
	if err != nil {
		return out, err
	}
	list, err := r.savings(c, amount, rate, s.date("date"), until)
	if err != nil {
		return out, err
	}
	interest, tax := decimal.Zero, decimal.Zero
	out.Columns = []string{"Date", "Interest", "Tax", "Balance"}
	for _, p := range list {
		interest, tax = interest.Add(p.Interest), tax.Add(p.Tax)
		out.Rows = append(out.Rows, []string{p.Date.String(), r.money(p.Interest), r.money(p.Tax), r.money(p.Balance)})
	}
	out.Facts = depositFacts(r, c, rate, amount, interest, tax, until)
	return out, nil
}

// mostDeposits keeps the test of a recurring deposit short.
const mostDeposits = 400

func tryRecurring(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	amount, rate, until, err := r.deposit(c, s)
	if err != nil {
		return out, err
	}
	paid, interest, tax := decimal.Zero, decimal.Zero, decimal.Zero
	out.Columns = []string{"Number", "Date", "Deposit", "Interest until the end", "Tax"}
	for n := 0; ; n++ {
		on := calculation.After(s.date("date"), n*c.number("every"), calculation.Unit(c.text("unit")))
		if !on.Before(until) {
			break
		}
		if n == mostDeposits {
			return out, wrong("sample.term", "sample_long", fmt.Sprintf("take a term with at most %d deposits for the test", mostDeposits))
		}
		list, err := r.savings(c, amount, rate, on, until)
		if err != nil {
			return out, err
		}
		i, t := decimal.Zero, decimal.Zero
		for _, p := range list {
			i, t = i.Add(p.Interest), t.Add(p.Tax)
		}
		paid, interest, tax = paid.Add(amount), interest.Add(i), tax.Add(t)
		out.Rows = append(out.Rows, []string{fmt.Sprint(n + 1), on.String(), r.money(amount), r.money(i), r.money(t)})
	}
	out.Facts = depositFacts(r, c, rate, paid, interest, tax, until)
	return out, nil
}

func checkShare(_ *reader, c content) error {
	if err := order(c, "to_issue", "total"); err != nil {
		return wrong("content.to_issue", "order_wrong", "these are more shares than there are")
	}
	if err := order(c, "least", "usual", "most"); err != nil {
		return err
	}
	return twice("content.market.%d.from", column(c.rows("market"), textIn("from")), "row_twice", "this date is there twice")
}

func tryShare(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	count := decimal.NewFromInt(int64(s.number("shares")))
	if err := within(c, "sample.shares", "least", "most", count); err != nil {
		return out, err
	}
	if s.number("shares") > c.number("to_issue") {
		return out, wrong("sample.shares", "sample_outside", "there are not so many shares to issue")
	}
	price, last := c.decimal("price"), ""
	for _, row := range c.rows("market") {
		if from := row.text("from"); from <= s.text("date") && from > last {
			price, last = row.decimal("price"), from
		}
	}
	value, charges := price.Mul(count), decimal.Zero
	for _, id := range c.ids("charges") {
		_, ch, err := latest(r.ctx, r.q, id)
		if err != nil {
			return out, err
		}
		if content(ch.Content).text("shares_when") != "purchase" {
			continue
		}
		cost := r.cost(content(ch.Content), value, decimal.Zero, decimal.Zero)
		tax, _, err := r.taxes(content(ch.Content).id("tax_group"), cost)
		if err != nil {
			return out, err
		}
		charges = charges.Add(cost).Add(tax)
	}
	out.Facts = []coreapi.ItemFact{fact("Price", r.money(price)), fact("Value of the shares", r.money(value)), fact("Charges", r.money(charges)), fact("To pay", r.money(value.Add(charges)))}
	return out, nil
}

func checkCharge(_ *reader, c content) error {
	to, kind := c.text("applies_to"), c.text("type")
	if to != "loan" && (kind == "interest" || kind == "installment") {
		return wrong("content.type", "field_wrong", "only a loan has interest and installments")
	}
	if to == "client" && kind != "flat" {
		return wrong("content.type", "field_wrong", "a charge for a client is a flat amount")
	}
	if to != "loan" && to != "savings" && c.yes("penalty") {
		return wrong("content.penalty", "field_wrong", "only loans and savings have penalties")
	}
	return order(c, "least", "most")
}

func tryCharge(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	cost := r.cost(c, s.decimal("amount"), s.decimal("interest"), s.decimal("installment"))
	tax, facts, err := r.taxes(c.id("tax_group"), cost)
	out.Facts = append([]coreapi.ItemFact{fact("Charge", r.money(cost))}, facts...)
	out.Facts = append(out.Facts, fact("To pay", r.money(cost.Add(tax))))
	return out, err
}

func tryTax(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	r.places = 2
	on, all := s.decimal("amount"), decimal.Zero
	if c.has("percent") {
		all = r.round(on.Mul(c.decimal("percent")).Div(hundred))
	} else {
		for _, id := range c.ids("components") {
			_, t, err := latest(r.ctx, r.q, id)
			if err != nil {
				return out, err
			}
			tax := r.round(on.Mul(content(t.Content).decimal("percent")).Div(hundred))
			all, out.Facts = all.Add(tax), append(out.Facts, fact(t.Name, r.money(tax)))
		}
	}
	out.Facts = append(out.Facts, fact("Tax", r.money(all)), fact("After tax", r.money(on.Sub(all))))
	return out, nil
}

func checkFloating(r *reader, c content) error {
	if err := twice("content.periods.%d.from", column(c.rows("periods"), textIn("from")), "row_twice", "this date is there twice"); err != nil {
		return err
	}
	base, err := r.baseRate()
	if err != nil {
		return err
	}
	if c.yes("base") && base != nil {
		return wrong("content.base", "one_base_rate", base.Name+" is the base rate already")
	}
	for n, row := range c.rows("periods") {
		if row.yes("on_base") && (c.yes("base") || base == nil) {
			return wrong(fmt.Sprintf("content.periods.%d.on_base", n), "no_base_rate", "there is no other rate that is the base rate")
		}
	}
	return nil
}

// baseRate gives the active base rate, unless it is the record itself.
func (r *reader) baseRate() (*coreapi.Item, error) {
	list, err := active(r.ctx, r.q, floatingRate)
	for n := range list {
		if list[n].Id != r.self && content(list[n].Content).yes("base") {
			return &list[n], nil
		}
	}
	return nil, err
}

func (r *reader) rateOn(c content, on day.Date) (rate decimal.Decimal, err error) {
	var row content
	for _, p := range c.rows("periods") {
		if p.text("from") <= on.String() && (row == nil || p.text("from") > row.text("from")) {
			row = p
		}
	}
	if row == nil {
		return rate, wrong("sample.date", "no_rate", "the rate has no value on this day")
	}
	if row.yes("on_base") {
		base, err := r.baseRate()
		if err != nil {
			return rate, err
		}
		if base == nil {
			return rate, wrong("sample.date", "no_base_rate", "there is no base rate")
		}
		if rate, err = r.rateOn(content(base.Content), on); err != nil {
			return rate, err
		}
	}
	return rate.Add(row.decimal("rate")), nil
}

func tryFloating(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	r.places = 2
	rate, err := r.rateOn(c, s.date("date"))
	out.Facts = []coreapi.ItemFact{fact("Interest %", rate.String()), fact("Interest in one year", r.money(s.decimal("balance").Mul(rate).Div(hundred)))}
	return out, err
}

func checkTransferFee(r *reader, c content) error {
	if err := order(c, "amount_from", "amount_to"); err != nil {
		return err
	}
	list, err := active(r.ctx, r.q, transferFee)
	if err != nil {
		return err
	}
	for _, other := range list {
		o := content(other.Content)
		if other.Id != r.self && o.text("receiver") == c.text("receiver") && o.text("currency") == c.text("currency") &&
			(o.text("channel") == c.text("channel") || o.text("channel") == "all" || c.text("channel") == "all") && overlap(o, c, "amount_from", "amount_to") {
			return wrong("content.amount_from", "rows_overlap", other.Name+" counts for the same transfers")
		}
	}
	return nil
}

func tryTransferFee(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	amount := s.decimal("amount")
	if !holds(c, "amount_from", "amount_to", amount) {
		return out, wrong("sample.amount", "sample_outside", "this fee does not count for this amount")
	}
	out.Facts = []coreapi.ItemFact{fact("Fee", r.money(c.decimal("fee"))), fact("To pay", r.money(amount.Add(c.decimal("fee"))))}
	return out, nil
}

func tryRange(_ *reader, c, s content) (out coreapi.ItemResult, err error) {
	in := "No"
	if holds(c, "from", "to", figure(s, "days")) {
		in = "Yes"
	}
	out.Facts = []coreapi.ItemFact{fact("In this range", in)}
	return out, nil
}

// chain checks that ranges follow each other without a gap, up to no end.
func chain(path string, rows []content, first int) error {
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, func(a, b content) int { return cmp.Compare(a.number("from"), b.number("from")) })
	next, open := first, false
	for _, r := range rows {
		if open || r.number("from") != next || r.has("to") && r.number("to") < next {
			return wrong(path, "ranges_gap", fmt.Sprintf("the ranges must follow each other without a gap; day %d is wrong", next))
		}
		open, next = !r.has("to"), r.number("to")+1
	}
	if !open {
		return wrong(path, "ranges_end", "the last range must have no end")
	}
	return nil
}

func (r *reader) ranges(c content) ([]content, []string, error) {
	var rows []content
	var titles []string
	for _, id := range c.ids("ranges") {
		_, v, err := latest(r.ctx, r.q, id)
		if err != nil {
			return nil, nil, err
		}
		rows, titles = append(rows, content(v.Content)), append(titles, v.Name)
	}
	return rows, titles, nil
}

func checkBucket(r *reader, c content) error {
	rows, _, err := r.ranges(c)
	if err != nil {
		return err
	}
	return chain("content.ranges", rows, 1)
}

func tryBucket(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	rows, titles, err := r.ranges(c)
	if err != nil {
		return out, err
	}
	in := "Not late"
	for n, row := range rows {
		if holds(row, "from", "to", figure(s, "days")) {
			in = titles[n]
		}
	}
	out.Facts = []coreapi.ItemFact{fact("Range", in)}
	return out, nil
}

func checkProvisioning(r *reader, c content) error {
	rows := c.rows("categories")
	if err := twice("content.categories.%d.category", column(rows, textIn("category")), "row_twice", "this category is there twice"); err != nil {
		return err
	}
	if err := chain("content.categories", rows, 0); err != nil {
		return err
	}
	list, err := active(r.ctx, r.q, provisioning)
	if err != nil {
		return err
	}
	for _, other := range list {
		o := content(other.Content)
		mine, theirs := c.ids("products"), o.ids("products")
		both := mine == nil || theirs == nil || slices.ContainsFunc(mine, func(id uuid.UUID) bool { return slices.Contains(theirs, id) })
		if other.Id != r.self && o.text("counts_for") == c.text("counts_for") && both {
			return wrong("content.products", "criteria_twice", other.Name+" counts for the same loans")
		}
	}
	return nil
}

func tryProvisioning(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	r.places = 2
	for _, row := range c.rows("categories") {
		if !holds(row, "from", "to", figure(s, "days")) {
			continue
		}
		ids := []uuid.UUID{row.id("provision_account"), row.id("expense_account")}
		names, err := ledger.Names(r.ctx, r.q, ids)
		if err != nil {
			return out, err
		}
		out.Facts = []coreapi.ItemFact{fact("Category", row.text("category")), fact("Rate", row.text("rate")+"%"), fact("Provision", r.money(s.decimal("balance").Mul(row.decimal("rate")).Div(hundred))),
			fact("Debit", names[ids[1]]), fact("Credit", names[ids[0]])}
	}
	return out, nil
}

func tryCollateral(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	value := r.round(s.decimal("quantity").Mul(c.decimal("price")))
	out.Facts = []coreapi.ItemFact{fact("Value", r.money(value)), fact("Largest loan", r.money(value.Mul(c.decimal("share")).Div(hundred)))}
	return out, nil
}

func tryBreach(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	rule, share, name := c, hundred, "Breach"
	if c.text("type") == "warning" {
		_, of, err := latest(r.ctx, r.q, c.id("of"))
		if err != nil {
			return out, err
		}
		rule, share, name = content(of.Content), c.decimal("share"), "Early warning"
	}
	part := func(d decimal.Decimal) decimal.Decimal { return d.Mul(share).Div(hundred) }
	days := decimal.NewFromInt(int64(rule.number("days") + rule.number("grace")))
	reached := "No"
	if !figure(s, "days").LessThan(part(days)) && !s.decimal("amount").LessThan(part(rule.decimal("amount"))) {
		reached = "Yes"
	}
	out.Facts = []coreapi.ItemFact{fact(name, reached), fact("From day", part(days).Ceil().String()), fact("From amount", r.money(part(rule.decimal("amount"))))}
	return out, nil
}

func checkMix(_ *reader, c content) error {
	if slices.Contains(c.ids("never_with"), c.id("product")) {
		return wrong("content.never_with", "mix_itself", "a product cannot be on its own list")
	}
	return nil
}

func tryMix(_ *reader, c, s content) (out coreapi.ItemResult, err error) {
	may := "Yes"
	if slices.Contains(c.ids("never_with"), s.id("other")) {
		may = "No"
	}
	out.Facts = []coreapi.ItemFact{fact("The new loan may begin", may)}
	return out, nil
}

func checkValues(_ *reader, c content) error {
	lower := func(r content) string { return strings.ToLower(r.text("value")) }
	return twice("content.values.%d.value", column(c.rows("values"), lower), "row_twice", "this value is there twice")
}
