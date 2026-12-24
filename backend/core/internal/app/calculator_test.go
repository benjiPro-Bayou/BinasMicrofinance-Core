package app

import (
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
)

// calculate sends a question to the calculator.
func (s tester) calculate(path string, question object, expected, field string) object {
	s.t.Helper()
	status, out := s.sendOnly("POST", "/loan-calculator"+path, question, uuid.Nil)
	if expected == "" && status != 200 || expected != "" && (out["code"] != expected || out["field"] != field) {
		s.t.Errorf("%s %v: %d %v, expected %q in %q", path, question, status, out, expected, field)
	}
	return out
}

// without leaves out fields.
func without(o object, names ...string) object {
	o = with(o, nil)
	for _, name := range names {
		delete(o, name)
	}
	return o
}

// The same loan in five ways. The figures come from the script that made the
// approved screens, which shares nothing with the program.
func TestCompareLoans(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	ways := [][6]string{
		{"installments", "3667.20", "3667.18", "4006.38", "19.94", "21.87"}, {"principal", "3933.33", "3383.37", "3900.00", "19.99", "21.93"}, {"flat", "3933.33", "3933.37", "7200.00", "33.72", "39.45"},
		{"balloon", "2747.04", "14747.05", "4964.49", "19.58", "21.44"}, {"interest", "600.00", "40600.00", "7200.00", "19.11", "20.87"},
	}
	own := func(way string) object {
		o := object{"currency": "ETB", "every": 1, "unit": "months", "method": "declining", "amortization": way, "fee": "400"}
		switch way {
		case "flat":
			o["method"], o["amortization"] = "flat", "installments"
		case "balloon":
			o["balloon_percent"] = "30"
		}
		return o
	}
	question := func(way string) object {
		return object{"own": own(way), "amount": "40000", "count": 12, "rate": "18", "date": "2026-12-23"}
	}
	var loans []object
	for _, w := range ways {
		loans = append(loans, question(w[0]))
	}
	answers := s.calculate("", object{"loans": loans}, "", "")["loans"].([]any)
	for n, w := range ways {
		a := answers[n].(object)
		plan := a["installments"].([]any)
		first, last := plan[0].(object), plan[len(plan)-1].(object)
		if got := [6]string{w[0], first["payment"].(string), last["payment"].(string), a["interest"].(string), a["true_rate"].(string), a["effective_rate"].(string)}; got != w || len(plan) != 12 || last["left"] != "0.00" {
			t.Errorf("%v, expected %v", got, w)
		}
		if a["fees"] != "400.00" || a["apart"] != "400.00" || a["payout"] != "40000.00" {
			t.Errorf("fee: %v", a)
		}
	}

	first := func(change object, leave ...string) object {
		return object{"loans": []object{with(without(question("installments"), leave...), change)}}
	}
	s.calculate("", first(nil, "own"), "field_missing", "loans.0.product_id")
	s.calculate("", first(nil, "amount"), "field_missing", "loans.0.amount")
	s.calculate("", first(object{"amount": "1.001"}), "too_many_decimals", "loans.0.amount")
	s.calculate("", first(nil, "count"), "field_missing", "loans.0.count")
	s.calculate("", first(object{"date": "0001-01-01"}), "sample_impossible", "loans.0.amount")
	s.calculate("", first(object{"count": 600, "own": with(own("installments"), object{"every": 12})}), "sample_impossible", "loans.0.amount")
	s.calculate("", first(object{"own": with(own("installments"), object{"amortization": "balloon"})}), "field_missing", "loans.0.own.balloon_percent")
	s.calculate("", first(object{"own": with(own("installments"), object{"amortization": "end", "method": "flat"})}), "field_wrong", "loans.0.own.amortization")
	s.calculate("", first(object{"own": with(own("installments"), object{"currency": "XXX"})}), "currency_not_active", "loans.0.own.currency")
	s.calculate("", first(object{"product_id": newID()}, "own"), "item_not_active", "loans.0.product_id")
	s.calculate("", first(object{"office_id": newID()}), "not_found", "loans.0.office_id")
	s.calculate("", first(object{"first": "2026-12-23"}), "sample_impossible", "loans.0.amount")

	// The approved screen: 9,000.00 are left, 40% of it are 3,600.00.
	means := object{"loan": object{"own": without(own("installments"), "fee"), "count": 12, "rate": "18", "date": "2026-12-23"}, "income": "24000", "expenses": "13500", "other_loans": "1500", "share_of_free": "40"}
	a := s.calculate("/capacity", means, "", "")
	if a["free"] != "9000.00" || a["room"] != "3600.00" || a["amount"] != "39267.00" || a["loan"].(object)["installments"].([]any)[0].(object)["payment"] != "3600.00" {
		t.Errorf("capacity: %v", a)
	}
	a = s.calculate("/capacity", with(means, object{"security": "50000", "security_share": "70"}), "", "")
	if a["by_income"] != "39267.00" || a["by_security"] != "35000.00" || a["amount"] != "35000.00" {
		t.Errorf("capacity with a security: %v", a)
	}
	if a = s.calculate("/capacity", with(means, object{"expenses": "30000"}), "", ""); a["amount"] != "0.00" || a["loan"] != nil {
		t.Errorf("no room: %v", a)
	}
	s.calculate("/capacity", with(means, object{"security": "50000"}), "field_missing", "security_share")
	s.calculate("/capacity", with(means, object{"share_of_free": "101"}), "out_of_range", "share_of_free")
	s.calculate("/capacity", with(means, object{"loan": with(means["loan"].(object), object{"own": own("balloon")})}), "sample_impossible", "loan.product_id")

	// After the payment of 23 January 36,932.80 are left. 10,000.00 more make it
	// 26,932.80: at 3,667.20 a month that is 8 payments in place of 11, with
	// 1,819.49 of interest to come in place of 3,406.38. 1,586.89 are saved.
	early := object{"loan": question("installments"), "date": "2027-01-23", "amount": "10000", "then": "last"}
	a = s.calculate("/early", early, "", "")
	before, after := a["before"].(object), a["after"].(object)
	if fmt.Sprint(before["count"], " ", before["payment"], " ", before["left"]) != "11 3667.20 36932.80" || fmt.Sprint(after["count"], " ", after["payment"], " ", after["left"], " ", after["last"]) != "8 3667.20 26932.80 2027-09-23" {
		t.Errorf("shorter: %v", a)
	}
	if a["saved"] != "1586.89" || before["interest"] != "4006.38" || after["interest"] != "2419.49" || a["close"] != "36932.80" || a["back"] != "0.00" {
		t.Errorf("saved: %v", a)
	}
	a = s.calculate("/early", with(early, object{"then": "all"}), "", "")
	// 26,932.80 in 11 payments at 1.5%: 2,674.26.
	if after = a["after"].(object); fmt.Sprint(after["count"], " ", after["payment"]) != "11 2674.26" {
		t.Errorf("smaller: %v", a)
	}
	if a = s.calculate("/early", with(early, object{"amount": "40000"}), "", ""); a["back"] != "3067.20" || fmt.Sprint(a["after"].(object)["count"]) != "0" {
		t.Errorf("more than the loan: %v", a)
	}
	s.calculate("/early", with(early, object{"date": "2027-12-23"}), "out_of_range", "date")
	s.calculate("/early", with(early, object{"amount": "0"}), "field_missing", "amount")
}

// Criterion A14.8, the part that exists: the test of a product, the calculator
// and the contract of a loan give the same result, also with holidays.
func TestCalculatorIsTheContract(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-23", true)
	testSenders(s)
	fee := s.add("/prices/charge", "Service", object{"applies_to": "loan", "currency": "ETB", "loan_when": "disbursal", "type": "amount", "percent": "1", "paid_by": "regular"}, object{"amount": "10000"})
	terms := with(s.loanTerms(), object{"charges": []string{fee}})
	tried, facts := s.try("/products/loan", terms, object{"date": "2026-12-23"}, "")
	product := s.add("/products/loan", "Small business loan", terms, object{"date": "2026-12-23"})
	s.put("/products/loan/"+newID(), object{"name": "Draft", "short_name": "DRFT", "status": "draft", "content": object{"currency": "ETB"}, "version": 0}, "")

	list := s.items("/loan-calculator")
	if len(list) != 1 || list[0].(object)["id"] != product || list[0].(object)["amount_most"] != "100000" || list[0].(object)["rate_per"] != "year" {
		t.Errorf("products: %v", list)
	}
	question := object{"product_id": product, "date": "2026-12-23"}
	a := s.calculate("", object{"loans": []object{question}}, "", "")["loans"].([]any)[0].(object)
	for name, field := range map[string]string{"Total cost": "cost", "Interest": "interest", "True cost % a year": "true_rate", "Paid at disbursal": "apart"} {
		if facts[name] != a[field] {
			t.Errorf("%s: %s in the test, %v in the calculator", name, facts[name], a[field])
		}
	}
	for n, row := range tried["rows"].([]any) {
		i, r := a["installments"].([]any)[n].(object), row.([]any)
		if fmt.Sprint(i["number"], i["due"], i["payment"], i["left"]) != fmt.Sprint(r[0], r[1], r[5], r[6]) {
			t.Errorf("row %v, in the calculator %v", r, i)
		}
	}
	if a["product"] != "Small business loan" || fmt.Sprint(a["version"]) != "1" {
		t.Errorf("product: %v", a)
	}

	// 23 May 2027 is a Sunday.
	office := s.office("Bole", "BL", "Branch", s.office("District East", "DE", "District", s.top()))
	a = s.calculate("", object{"loans": []object{with(question, object{"office_id": office, "amount": "30000"})}}, "", "")["loans"].([]any)[0].(object)
	if due := a["installments"].([]any)[4].(object)["due"]; due != "2027-05-24" {
		t.Errorf("a day off: %v", due)
	}
	calendar, err := organisation.ReadCalendar(ctx, s.copy.db.App, uuid.MustParse(office), onDay("2026-12-23"))
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := products.LoanContract(ctx, s.copy.db.App, uuid.MustParse(product), 1, onDay("2026-12-23"), products.LoanAsk{Amount: decimal.NewFromInt(30000), Paid: onDay("2026-12-23"), Move: calendar.Due})
	if err != nil {
		t.Fatal(err)
	}
	o, err := c.Terms.Offer()
	if err != nil {
		t.Fatal(err)
	}
	state, err := c.State(nil, onDay("2026-12-24"))
	if err != nil {
		t.Fatal(err)
	}
	for n, i := range o.Plan {
		shown := a["installments"].([]any)[n].(object)
		if fmt.Sprint(shown["due"], shown["payment"], shown["interest"]) != fmt.Sprint(i.Due, i.Total().StringFixed(2), i.Interest.StringFixed(2)) || !state.Future[n].Total().Equal(i.Total()) || state.Future[n].On != i.Due {
			t.Errorf("installment %d: calculator %v, offer %v, loan %v", n+1, shown, i, state.Future[n])
		}
	}
	s.calculate("", object{"loans": []object{with(question, object{"amount": "100001"})}}, "sample_outside", "loans.0.amount")
	s.calculate("", object{"loans": []object{with(question, object{"count": 2})}}, "sample_outside", "loans.0.count")
	s.calculate("", object{"loans": []object{with(question, object{"rate": "25"})}}, "sample_outside", "loans.0.rate")
	// The product lends 100,000.00 at most, also when the client has more room.
	if x := s.calculate("/capacity", object{"loan": question, "income": "900000", "expenses": "0", "other_loans": "0", "share_of_free": "50"}, "", ""); x["amount"] != "100000.00" || x["by_income"] == x["amount"] {
		t.Errorf("limit of the product: %v", x)
	}

	// A loan officer may use the calculator and nothing else of the products.
	_, code := s.newUser("bole.officer", object{"office_id": office, "roles": []any{s.as("Loan officer", object{"office_id": office})}})
	officer := s.begin("bole.officer", code)
	if got := officer.items("/loan-calculator"); len(got) != 1 {
		t.Errorf("a loan officer sees: %v", got)
	}
	officer.calculate("", object{"loans": []object{question}}, "", "")
	officer.refused("/products/loan", "not_allowed")
}
