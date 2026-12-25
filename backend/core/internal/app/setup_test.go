package app

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func (s tester) step(name string) object {
	s.t.Helper()
	for _, x := range s.read("/setup")["steps"].([]any) {
		if x := x.(object); x["step"] == name {
			return x
		}
	}
	s.t.Fatalf("no step %s", name)
	return nil
}

func (s tester) stepIs(name, state, says string) object {
	s.t.Helper()
	x := s.step(name)
	if all := fmt.Sprint(x["found"], x["missing"], x["later"]); x["state"] != state || !strings.Contains(all, says) {
		s.t.Errorf("%s: %v, expected %s with %q", name, x, state, says)
	}
	return x
}

// An institution that has nothing but the file for its country goes through
// all 19 steps (A5.1). Each one says what it misses until it is there.
func TestSetupWizard(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-23", true)
	testSenders(s)
	all := s.read("/setup")
	if n := len(all["steps"].([]any)); n != 19 || all["next"] != "offices" {
		t.Fatalf("%d steps, next %v", n, all["next"])
	}
	yes := func(name string) {
		t.Helper()
		s.put("/setup/"+name, object{"version": 0, "confirmed": true}, "")
		if x := s.stepIs(name, "done", ""); x["confirmed_by"] == nil || x["confirmed_at"] == nil {
			t.Errorf("%s: who said yes? %v", name, x)
		}
	}

	s.stepIs("offices", "missing", "level Branch")
	s.put("/setup/offices", object{"version": 0, "confirmed": true}, "step_not_ready")
	district := s.office("East", "E", "District", s.top())
	s.stepIs("offices", "missing", "District: 1, Branch: 0")
	branch := s.office("Bole", "BLE", "Branch", district)
	s.stepIs("offices", "done", "Branch: 1")
	s.put("/setup/offices", object{"version": 0, "confirmed": true}, "step_by_itself")

	// A second person says yes too, and until then it is not done.
	s.stepIs("country", "missing", "Ethiopia has no tax and pension rates")
	s.put("/countries/ET/taxes/2026-01-01", object{"version": 0, "rules": object{"interest_tax": "5", "pension_staff": "7", "pension_company": "11", "income_bands": []object{{"above": "0", "rate": "0"}}}}, "")
	s.stepIs("country", "to_confirm", "Ethiopia")
	request := s.waits("PUT", "/setup/country", object{"version": 0, "confirmed": true})
	if x := s.stepIs("country", "to_confirm", ""); x["waits"] == nil || x["waits"].(object)["request_id"] != request {
		t.Errorf("no word of the request: %v", x)
	}
	if next := s.read("/setup")["next"]; next != "currencies" {
		t.Errorf("next %v, though the country only waits", next)
	}
	if r := s.second.read("/requests/" + request); !strings.Contains(fmt.Sprint(r), "Choose country and rules") {
		t.Errorf("the second person does not see which step: %v", r)
	}
	s.second.says(request, "approve", "", 200, "approved")
	if x := s.stepIs("country", "done", "Ethiopia"); x["waits"] != nil || fmt.Sprint(x["version"]) != "1" {
		t.Errorf("after the yes: %v", x)
	}

	yes("currencies")
	s.stepIs("exchange", "done", "one currency")
	s.stepIs("calendar", "missing", "No holiday")
	s.put("/holidays/"+newID(), object{"version": 0, "name": "Christmas", "description": "", "first_day": "2027-01-07", "last_day": "2027-01-07", "moves_to": "next_working_day", "office_id": s.top(), "status": "active"}, "")
	s.stepIs("calendar", "to_confirm", "Mon, Tue, Wed, Thu, Fri, Sat. 1 holiday ahead")
	yes("calendar")

	s.stepIs("employees", "missing", "0 employees")
	s.put("/employees/"+newID(), object{"version": 0, "first_name": "Kidist", "last_name": "Alemu", "office_id": branch, "loan_officer": false, "joined_on": "2026-01-01", "status": "active", "mobile": nextPhone()}, "")
	s.stepIs("employees", "done", "1 employee")
	s.stepIs("funds", "missing", "0 funds, 4 payment types")
	s.put("/funds/"+newID(), object{"version": 0, "name": "Own money", "status": "active"}, "")
	s.stepIs("funds", "done", "1 fund, ")
	yes("chart")
	yes("activities")
	yes("roles")

	s.stepIs("users", "missing", "Only administrators")
	_, code := s.newUser("almaz.bekele", object{"roles": []any{s.as("Teller")}})
	s.stepIs("users", "missing", "Only administrators") // no password yet
	teller := s.begin("almaz.bekele", code)
	s.stepIs("users", "done", "3 users can sign in, 2 administrators")
	teller.ask("GET", "/setup", nil, "not_allowed")
	yes("sign_in")

	s.stepIs("charges", "missing", "No charge")
	fee := s.add("/prices/charge", "Processing fee", object{"applies_to": "loan", "currency": "ETB", "loan_when": "disbursal", "type": "amount", "percent": "1", "paid_by": "regular"}, object{"amount": "10000"})
	s.stepIs("charges", "done", "1 charge ")
	terms := s.loanTerms()
	terms["charges"] = []string{fee}
	s.put("/products/loan/"+newID(), object{"name": "Farm loan", "short_name": "FARM", "status": "draft", "content": terms, "version": 0}, "")
	s.stepIs("loans", "missing", "A draft does not count")
	s.add("/products/loan", "Business loan", terms, object{"date": "2026-12-23"})
	s.stepIs("loans", "done", "1 loan product ")
	s.stepIs("savings", "missing", "No savings product")
	s.add("/products/savings", "Voluntary savings", object{"currency": "ETB", "rate": "7", "compounding": "monthly", "posted": "monthly", "calculated_on": "daily", "days_year": "365",
		"method_accounting": "cash", "control": s.account("21100"), "reference": s.account("10200"), "interest_expense": s.account("51100"), "fee_income": s.account("41200")},
		object{"balance": "10000", "date": "2027-01-01", "months": 1})
	s.stepIs("savings", "done", "1 savings product ")

	s.stepIs("clients", "missing", "has no names yet, so no client can become active")
	s.useNames(sanctionsList, watched())
	s.stepIs("clients", "to_confirm", "2 watch lists with 3 names")
	yes("clients")
	s.stepIs("maker_checker", "missing", "Give two people the role of the compliance office")
	s.staff("rahel.watch", "Compliance officer", nil)
	s.staff("dawit.watch", "Compliance officer", nil)
	yes("maker_checker")
	s.stepIs("jobs", "to_confirm", "Day end at 00:30")
	yes("jobs")
	if next := s.read("/setup")["next"]; next != "import" {
		t.Errorf("next %v before the last step", next)
	}
	yes("import")
	if all := s.read("/setup"); fmt.Sprint(all["done"]) != "19" || all["next"] != nil {
		t.Errorf("at the end: %v", all)
	}

	// What was right can be opened again, and something that goes missing
	// later opens its step by itself.
	s.put("/setup/roles", object{"version": 0, "confirmed": false}, "changed_meanwhile")
	s.put("/setup/roles", object{"version": 1, "confirmed": false}, "")
	s.stepIs("roles", "to_confirm", "")
	s.copy.db.Exec(t, `DELETE FROM ledger.mapping WHERE activity = 'fund_source'`)
	s.stepIs("activities", "missing", "Money for loans")
	s.put("/currencies/USD", object{"version": 0, "name": "US dollar", "symbol": "$", "decimals": 2, "rounding": "half_up", "cash_step": "1.00", "uses": []string{"exchange"}, "notes": []string{"100", "50", "20", "10", "5", "1"}, "status": "active"}, "")
	s.stepIs("exchange", "later", "USD")
	s.put("/setup/unknown", object{"version": 0, "confirmed": true}, "not_found")
}

// Without an SMS company nobody gets a code, and that must be said before the
// first day.
func TestSetupNeedsAnSmsCompany(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-23")
	s.stepIs("sign_in", "missing", "No SMS company")
	names := []string{}
	for _, x := range s.app.setupSteps() {
		names = append(names, x.Name)
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != 19 {
		t.Errorf("a name is used twice: %v", names)
	}
}
