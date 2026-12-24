package app

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/platform/day"
)

func onDay(text string) day.Date {
	d, err := day.Parse(text)
	if err != nil {
		panic(err)
	}
	return d
}

// knownLoans are worked out by calculation/testdata/known_loans.py, apart from
// the program, and by the formula of equal installments.
func knownLoans() []object {
	loan := func(name, amount string, count int, rate, payment, last, interest string) object {
		return object{"name": name, "amount": amount, "count": count, "every": 1, "unit": "months", "rate": rate, "date": "2026-12-23", "payment": payment, "last": last, "interest": interest, "source": "Worked out by hand"}
	}
	return []object{loan("Small business", "40000", 12, "18", "3667.20", "3667.18", "4006.38"), loan("Without interest", "1000", 4, "0", "250", "250", "0"), loan("Two payments", "1000", 2, "12", "507.51", "507.51", "15.02")}
}

func ruleTerms() object {
	return object{"method": "declining", "days_year": "360", "days_month": "30", "amortization": "installments", "payment_day": "same", "fees_from": "deducted", "schedule": "cumulative",
		"order": "penalty_fee_interest_principal", "oldest_first": true, "extra_money": "last", "recount": "daily", "penalty_rate": "24", "penalty_on": "principal", "penalty_most": "10", "penalty_after": 3, "cure_after": 3, "tests": knownLoans()}
}

// Criterion A14.9: a rule starts only when its known results match, a second
// person approved it (as for every change, see TestApprovals), and its day has
// come. Loans that run keep the rule they began with.
func TestCalculationRules(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	terms, sample := ruleTerms(), object{"amount": "40000", "count": 12, "every": 1, "unit": "months", "rate": "18", "date": "2026-12-23"}
	path := "/prices/calculation_rule"

	result, facts := s.try(path, terms, sample, "")
	if facts["Results that match"] != "9 of 9" || facts["Largest difference"] != "0.00" || facts["First installment"] != "3667.20" {
		t.Errorf("known results: %v", facts)
	}
	// A wrong result is shown when somebody tries it, and refused at the start.
	wrong := knownLoans()
	wrong[0]["payment"] = "3667.21"
	bad := with(terms, object{"tests": wrong})
	result, facts = s.try(path, bad, sample, "")
	if facts["Results that match"] != "8 of 9" || facts["Largest difference"] != "0.01" {
		t.Errorf("a wrong result: %v", facts)
	}
	form := object{"name": "Standard monthly", "status": "active", "version": 0, "content": bad, "tested": object{"sample": sample, "result": result}}
	s.put(path+"/"+newID(), form, "test_failed")
	s.put(path+"/"+newID(), with(form, object{"status": "draft"}), "") // a draft may wait
	for expected, change := range map[string]object{
		"tests_few": {"tests": knownLoans()[:2]}, "field_missing": {"tests": nil}, "flat_recalculates": {"method": "flat"}, "row_twice": {"tests": append(knownLoans(), knownLoans()[0])},
		"sample_impossible": {"grace_principal": 2},
	} {
		s.try(path, with(terms, change), sample, expected)
	}
	rule := s.add(path, "Monthly, daily interest", terms, sample)

	fee := s.add("/prices/charge", "Service", object{"applies_to": "loan", "currency": "ETB", "loan_when": "disbursal", "type": "amount", "percent": "1", "paid_by": "regular"}, object{"amount": "10000"})
	loan := with(s.loanTerms(), object{"by_rule": true, "calculation_rule": rule, "charges": []string{fee}})
	for _, own := range []string{"amortization", "method", "calculated", "days_year", "days_month", "schedule", "order", "extra_money"} {
		delete(loan, own)
	}
	_, facts = s.try("/products/loan", loan, object{"date": "2026-12-23"}, "")
	// The service fee of 400.00 is taken from the payout.
	if facts["Installment"] != "3667.20" || facts["Paid out"] != "39600.00" || facts["Total cost"] != "4406.38" {
		t.Errorf("a loan by the rule: %v", facts)
	}
	product := s.add("/products/loan", "Rule loan", loan, object{"date": "2026-12-23"})
	key, today := uuid.MustParse(product), onDay("2026-12-23")
	ask := products.LoanAsk{Amount: decimal.NewFromInt(40000), Paid: today}
	first, from, err := products.LoanContract(ctx, s.copy.db.App, key, 0, today, ask)
	if err != nil || from.Version != 1 || from.RuleVersion != 1 || from.Rule.String() != rule || from.Currency != "ETB" || first.Penalty.On != calculation.OnPrincipal || first.Penalty.After != 3 {
		t.Fatalf("contract: %+v %+v %v", first, from, err)
	}

	// A new version counts from its day. The contract of a loan is a whole
	// record, so what was kept gives the same result ever after.
	kept, err := json.Marshal(first)
	if err != nil {
		t.Fatal(err)
	}
	other := with(terms, object{"extra_money": "all", "cure_after": 6})
	result, _ = s.try(path, other, sample, "")
	s.put(path+"/"+rule, object{"name": "Monthly, daily interest", "status": "active", "version": 1, "starts_on": "2026-12-25", "content": other, "tested": object{"sample": sample, "result": result}}, "")
	for date, version := range map[day.Date]int{today: 1, onDay("2026-12-24"): 1, onDay("2026-12-25"): 2} {
		c, from, err := products.LoanContract(ctx, s.copy.db.App, key, 0, date, ask)
		if err != nil || from.RuleVersion != version || (c.Extra == calculation.ExtraAll) != (version == 2) {
			t.Errorf("on %s: version %d, %s, %v", date, from.RuleVersion, c.Extra, err)
		}
	}
	var again calculation.Contract
	if err := json.Unmarshal(kept, &again); err != nil {
		t.Fatal(err)
	}
	events := []calculation.Event{{Date: onDay("2027-01-23"), Kind: calculation.Pay, Amount: decimal.NewFromInt(10000)}}
	a, errA := first.State(events, onDay("2027-03-01"))
	b, errB := again.State(events, onDay("2027-03-01"))
	if errA != nil || errB != nil || fmt.Sprint(a.Left, a.Earned, a.Late) != fmt.Sprint(b.Left, b.Earned, b.Late) {
		t.Errorf("the kept contract: %v %v, %v %v", a.Left, b.Left, errA, errB)
	}

	// A rule may not become one that its products cannot use.
	long := with(terms, object{"grace_principal": 12, "tests": func() []object {
		list := knownLoans()
		for _, x := range list {
			x["count"], x["amount"], x["rate"] = 13, "1200", "0"
			x["payment"], x["last"], x["interest"] = "1200", "1200", "0"
		}
		list[1]["amount"], list[1]["payment"], list[1]["last"] = "1300", "1300", "1300"
		list[2]["amount"], list[2]["payment"], list[2]["last"] = "1400", "1400", "1400"
		return list
	}()})
	result, _ = s.try(path, long, with(sample, object{"count": 24}), "")
	s.put(path+"/"+rule, object{"name": "Monthly, daily interest", "status": "active", "version": 2, "content": long, "tested": object{"sample": with(sample, object{"count": 24}), "result": result}}, "breaks_other")
	s.put(path+"/"+rule, object{"name": "Monthly, daily interest", "status": "closed", "version": 2, "content": other}, "breaks_other")
}

// Each setting of a product reaches the contract.
func TestLoanContract(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	charge := func(name string, change object) string {
		return s.add("/prices/charge", name, with(object{"applies_to": "loan", "currency": "ETB", "loan_when": "installment", "type": "flat", "amount": "10", "paid_by": "regular"}, change), object{"amount": "10000"})
	}
	life, late := charge("Life cover", object{"optional": true}), charge("Late fee", object{"loan_when": "overdue", "type": "installment", "amount": nil, "percent": "2", "least": "5"})
	visit := charge("Farm visit", object{"loan_when": "date"})
	terms := with(s.loanTerms(), object{"charges": []string{life, late, visit}, "days_before_arrears": 5, "recalculates": true, "grace_principal": 2, "down_payment": true, "down_payment_percent": "10", "rate_per": "month", "rate_least": "1", "rate_usual": "1.5", "rate_most": "2"})
	_, facts := s.try("/products/loan", terms, object{"date": "2026-12-23"}, "")
	// The down payment is 4,000.00. Then two payments of 1.5% of 36,000.00 and the cover.
	if facts["Installment"] != "4000.00" || facts["Interest % a year"] != "18" || facts["Not in this test"] != "Farm visit" || facts["Charges"] != "0.00" || facts["Charges that the client can refuse"] != "120.00" {
		t.Errorf("facts: %v", facts)
	}
	product := uuid.MustParse(s.add("/products/loan", "Farm loan", terms, object{"date": "2026-12-23"}))
	today := onDay("2026-12-23")
	rate := decimal.RequireFromString("2")
	c, from, err := products.LoanContract(ctx, s.copy.db.App, product, 1, today, products.LoanAsk{Amount: decimal.NewFromInt(50000), Count: 6, Rate: &rate, Paid: today, First: onDay("2027-02-05"),
		Move: func(d day.Date) (day.Date, bool, error) { return d.Add(1), false, nil }})
	if err != nil {
		t.Fatal(err)
	}
	o, err := c.Terms.Offer()
	if err != nil {
		t.Fatal(err)
	}
	if o.Plan[0].Total().String() != "5000" || o.Plan[1].Due != onDay("2027-02-06") || o.Plan[6].Due != onDay("2027-07-06") || c.Recount != calculation.ByPayments || c.Terms.Loan.Rate.String() != "24" || fmt.Sprint(from.Later) != "[Farm visit]" {
		t.Errorf("contract: %+v, plan %v", c, o.Plan)
	}
	if p := c.Penalty; p.After != 5 || p.On != calculation.OnBoth || p.Percent.String() != "2" || p.OnceLeast.String() != "5" {
		t.Errorf("penalty: %+v", p)
	}
	three := decimal.NewFromInt(3)
	for _, ask := range []products.LoanAsk{{Amount: decimal.NewFromInt(1)}, {Amount: decimal.NewFromInt(50000), Count: 25}, {Amount: decimal.NewFromInt(50000), Rate: &three}} {
		ask.Paid = today
		if _, _, err := products.LoanContract(ctx, s.copy.db.App, product, 0, today, ask); err == nil {
			t.Errorf("outside of the limits: %+v", ask)
		}
	}
	if _, _, err := products.LoanContract(ctx, s.copy.db.App, product, 0, today.Add(-1), products.LoanAsk{Amount: decimal.NewFromInt(50000), Paid: today}); err == nil {
		t.Error("before its first day")
	}
}
