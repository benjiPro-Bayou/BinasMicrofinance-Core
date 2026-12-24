package products

import (
	"fmt"

	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/gen/coreapi"
)

// calculationRule says how loans are calculated. Many products can take one
// rule. It becomes active only when the program gives the results that somebody
// worked out in another way.
const calculationRule = "calculation_rule"

// knownLeast is how many known results a rule needs.
const knownLeast = 3

func ruleKind() kind {
	return kind{ItemDescription: coreapi.ItemDescription{Kind: calculationRule, Group: GroupPrice, Name: "Calculation rule", Plural: "Calculation rules", Columns: []string{"method", "amortization", "recount", "tests"},
		Note: ptr("One program calculates every loan, and a loan product can point to a rule. A change makes a new version; loans that run keep the one they began with. A rule becomes active only when all its known results match and a second person has approved it."),
		Sections: []coreapi.ItemSection{
			section("Interest",
				choice("method", "Method", []string{"declining: Declining balance", "flat: Flat, or a fixed markup"}, must),
				choice("days_year", "Days in a year", []string{"360: 360", "365: 365", "actual: Actual"}, must, start("360")),
				choice("days_month", "Days in a month", []string{"30: 30", "actual: Actual"}, must, start("30"), hint("With 30, twelve months are always one year")),
				yesNo("compound", "Interest that waits earns interest too"),
				item("interest_tax", "Tax on interest", taxGroup)),
			section("Payments",
				choice("amortization", "Payment method", []string{"installments: Equal installments", "principal: Equal principal", "steps: Installments that grow or fall", "balloon: Balloon at the end", "interest: Only interest, the loan at the end", "end: One payment at the end"}, must),
				percent("step_percent", "Change each step %", must, when("amortization=steps"), between("-50", "100"), hint("Below zero they fall")),
				number("step_every", "Installments in a step", 1, 600, must, when("amortization=steps"), start("12")),
				percent("balloon_percent", "Balloon, % of the loan", must, when("amortization=balloon"), between("1", "99")),
				choice("payment_day", "Payment day", []string{"same: Same day as the payout", "fixed: A fixed day of the month"}, must, start("same")),
				number("day_of_month", "Day of the month", 1, 31, must, when("payment_day=fixed"), hint("31 is always the last day")),
				yesNo("same_cost", "A payment that moves for a day off costs the same", start("true")),
				yesNo("down_payment", "Down payment"), percent("down_payment_percent", "Down payment %", must, when("down_payment=true"), between("0.01", "99")),
				choice("fees_from", "Fees at the payout are", []string{"apart: Paid apart", "deducted: Taken from the payout", "added: Added to the loan"}, must, start("apart"))),
			section("Grace",
				number("grace_principal", "No principal for, installments", 0, 100), number("grace_interest", "Interest is not paid for, installments", 0, 100), number("interest_free", "No interest is charged for, installments", 0, 100)),
			section("Payment order",
				choice("schedule", "Order", []string{"cumulative: The same for late and due amounts", "progressive: Set for each part"}, must, start("cumulative")),
				choice("order", "Paid first", []string{"penalty_fee_interest_principal: Penalties, fees, interest, principal", "interest_principal_penalty_fee: Interest, principal, penalties, fees",
					"principal_interest_penalty_fee: Principal, interest, penalties, fees"}, must, when("schedule=cumulative")),
				rows("order_rows", "What is paid first", 10, []field{choice("part", "Part", parts, must)}, must, when("schedule=progressive")),
				yesNo("oldest_first", "Oldest installment first", start("true")),
				choice("extra_money", "Extra money", []string{"next: Pays the next installments", "last: Makes the loan shorter", "all: Makes the installments smaller", "hold: Waits for the next due dates", "refund: Goes back to the client"}, must)),
			section("Early and late",
				choice("recount", "After an early or a late payment interest is counted", []string{"never: Not again", "daily: From the day of the payment", "installment: From the next due date"}, must),
				percent("early_percent", "Fee for closing early %", between("0", "100"), hint("Of the principal that is not due yet")),
				yesNo("early_all_interest", "Closing early costs the whole interest"),
				percent("penalty_rate", "Penalty % a year"),
				choice("penalty_on", "Penalty on", []string{"principal: Late principal", "principal_interest: Late principal and interest", "all: Late principal, interest and fees", "loan: The whole loan"}, start("principal")),
				percent("penalty_most", "Highest penalty, % of the loan", between("0", "100"), hint("Empty: no limit")),
				number("penalty_after", "Late days without a penalty", 0, 366),
				yesNo("penalty_from_due", "After them the penalty counts from the due date"),
				number("income_stops", "Interest is no income after late days", 0, 3660, hint("For example 90. Empty: it never stops")),
				number("cure_after", "Changed terms keep the late days until so many payments on time", 0, 60)),
			section("Known results",
				rows("tests", "Known results", 50, []field{
					text("name", "Name", 60, must), amount("amount", "Amount", must), number("count", "Installments", 1, 600, must), number("every", "Every", 1, 366, must, start("1")), choice("unit", "Unit", units, must, start("months")),
					percent("rate", "Interest % a year", must), dated("date", "Paid out on", must), amount("fee", "Fee at the payout"),
					amount("payment", "First payment", must), amount("last", "Last payment", must), amount("interest", "All interest", must), percent("cost_rate", "True cost % a year", hint("To two decimals")),
					text("source", "Where the results come from", 100, must)}, must, hint(fmt.Sprintf("At least %d, worked out apart from this program", knownLeast)))),
		},
		Sample: []field{amount("amount", "Amount", must, start("40000")), number("count", "Installments", 1, 600, must, start("12")), number("every", "Every", 1, 366, must, start("1")), choice("unit", "Unit", units, must, start("months")),
			percent("rate", "Interest % a year", must, start("18")), dated("date", "Paid out on", must)}},
		check: checkRule, try: tryRule}
}

func checkRule(r *reader, c content) error {
	r.places = 2 // a rule has no currency
	if err := checkWay(c); err != nil {
		return err
	}
	if c.decimal("penalty_rate").IsPositive() && !c.has("penalty_on") {
		return wrong("content.penalty_on", "field_missing", "say what the penalty counts on")
	}
	if c.text("fees_from") == "added" && c.yes("down_payment") {
		return wrong("content.fees_from", "field_wrong", "with a down payment, fees cannot be added to the loan")
	}
	rows := c.rows("tests")
	if len(rows) < knownLeast {
		return wrong("content.tests", "tests_few", fmt.Sprintf("a rule needs at least %d known results", knownLeast))
	}
	seen := map[string]bool{}
	for n, row := range rows {
		path := fmt.Sprintf("content.tests.%d.", n)
		terms := fmt.Sprint(row.text("amount"), " ", row.number("count"), " ", row.number("every"), row.text("unit"), " ", row.text("rate"), " ", row.text("date"), " ", row.text("fee"))
		if seen[terms] {
			return wrong(path+"amount", "row_twice", "this loan is there twice; take other terms")
		}
		seen[terms] = true
		results, err := r.known(c, row)
		if err != nil {
			return wrong(path+"amount", "sample_impossible", "no loan can be made with these values")
		}
		for _, x := range results {
			// When somebody only tries the rule, the result shows the difference.
			if !r.trying && !x.ours.Equal(x.expected) {
				return wrong(path+x.field, "test_failed", fmt.Sprintf("%s: %s expected, the program gives %s", row.text("name"), x.expected.StringFixed(2), x.ours.StringFixed(2)))
			}
		}
	}
	return nil
}

type knownResult struct {
	field, name    string
	expected, ours decimal.Decimal
}

// known works out one of the known results.
func (r *reader) known(rule, row content) ([]knownResult, error) {
	l, err := r.loan(row.on(rule))
	if err != nil {
		return nil, err
	}
	if row.decimal("fee").IsPositive() {
		l.fees = append(l.fees, calculation.Fee{Name: "Fee", When: calculation.AtPayout, Of: calculation.NothingElse, Amount: row.decimal("fee")})
	}
	contract, err := l.contract(LoanAsk{Amount: row.decimal("amount"), Count: row.number("count"), Rate: ptr(row.decimal("rate")), Paid: row.date("date")})
	if err != nil {
		return nil, err
	}
	o, err := contract.Terms.Offer()
	if err != nil {
		return nil, err
	}
	first := o.Plan[0]
	if first.Number == 0 && len(o.Plan) > 1 { // the down payment
		first = o.Plan[1]
	}
	out := []knownResult{{"payment", "First payment", row.decimal("payment"), first.Total()}, {"last", "Last payment", row.decimal("last"), o.Plan[len(o.Plan)-1].Total()}, {"interest", "All interest", row.decimal("interest"), o.Interest}}
	if row.has("cost_rate") {
		out = append(out, knownResult{"cost_rate", "True cost %", row.decimal("cost_rate"), o.Rate.Round(2)})
	}
	return out, nil
}

func tryRule(r *reader, c, s content) (out coreapi.ItemResult, err error) {
	matched, all, most := 0, 0, decimal.Zero
	out.Columns = []string{"Test", "Result", "Expected", "Program", "Matches"}
	for _, row := range c.rows("tests") {
		results, err := r.known(c, row)
		if err != nil {
			return out, err
		}
		for _, x := range results {
			fits := "No"
			if all++; x.ours.Equal(x.expected) {
				fits, matched = "Yes", matched+1
			}
			most = decimal.Max(most, x.ours.Sub(x.expected).Abs())
			out.Rows = append(out.Rows, []string{row.text("name"), x.name, x.expected.StringFixed(2), x.ours.StringFixed(2), fits})
		}
	}
	l, err := r.loan(s.on(c))
	if err != nil {
		return out, err
	}
	contract, err := l.contract(LoanAsk{Amount: s.decimal("amount"), Count: s.number("count"), Rate: ptr(s.decimal("rate")), Paid: s.date("date")})
	if err != nil {
		return out, err
	}
	o, err := contract.Terms.Offer()
	if err != nil {
		return out, noLoan
	}
	out.Facts = []coreapi.ItemFact{fact("Results that match", fmt.Sprintf("%d of %d", matched, all)), fact("Largest difference", r.money(most)),
		fact("First installment", r.money(o.Plan[0].Total())), fact("Last installment", r.money(o.Plan[len(o.Plan)-1].Total())), fact("Interest", r.money(o.Interest)), fact("True cost % a year", o.Rate.StringFixed(2))}
	return out, nil
}

// on puts the terms of a sample on those of a rule.
func (c content) on(rule content) content {
	out := content{"rate_kind": "fixed", "rate_per": "year"}
	for name, v := range rule {
		out[name] = v
	}
	for _, name := range []string{"every", "unit"} {
		out[name] = c[name]
	}
	return out
}
