package app

import (
	"strings"
	"testing"
)

// Guarantees, letters of credit and credit lines stand under the balance
// sheet and count in the lending limits (A4.11).
func TestPossibleDebts(t *testing.T) {
	t.Parallel()
	l := lends(t)
	people := l.people(l.bole, "Almaz", "Tigist")
	almaz, tigist := people[0].(string), people[1].(string)
	today := l.read("/system")["business_date"].(string)
	id := newID()
	path := "/possible-debts/" + id
	form := object{"version": 0, "kind": "guarantee", "client_id": almaz, "beneficiary": "Road authority", "currency": "ETB", "amount": "60000", "security": "20000", "security_is": "A blocked account", "starts_on": today, "ends_on": "2027-06-30"}
	for field, change := range map[string]object{
		"date_future": {"starts_on": "2027-01-10"}, "due_past": {"starts_on": "2026-01-01", "ends_on": "2026-02-01"}, "field_wrong": {"amount": "1.234"},
		"above_one_client": {"amount": "100000.01"}, "field_missing": {"security_is": ""}, "not_found": {"client_id": newID()},
	} {
		l.put(path, with(form, change), field)
	}
	l.put(path, form, "")
	l.put(path, with(form, object{"version": 1, "client_id": tigist}), "possible_fixed")
	sums := func(more string) string {
		t.Helper()
		return possibleSums(l.read("/possible-debts/sums?currency=ETB&until=" + today + more))
	}
	l.expect("under the balance sheet", sums("&compare_until=2026-11-30"), "guarantee 1 60000.00 20000.00 0.00; letter_of_credit 0 0.00 0.00 0.00; credit_line 0 0.00 0.00 0.00; loan_parts 0 0.00 0.00; total 60000.00 0.00")

	// 100,000 is the most for one client, so 40,000 is left for a loan.
	ask := func(amount, expected string) {
		t.Helper()
		l.approves(l.asks(l.form(almaz, amount, object{"members": []object{{"client_id": almaz, "amount": amount, "income": "900000"}}})), expected)
	}
	ask("40000.01", "above_one_client")
	ask("30000", "")
	l.put("/possible-debts/"+newID(), with(form, object{"amount": "10000.01"}), "above_one_client")
	line := newID()
	l.put("/possible-debts/"+line, with(form, object{"kind": "credit_line", "beneficiary": "x", "amount": "10000", "security": "0", "security_is": ""}), "")
	if x := l.read("/loan-limits")["items"].([]any)[0].(object); words(x["what"], x["used"]) != "one_client 100000.00" {
		t.Errorf("the client with the most: %v", x)
	}

	// Connected clients count together.
	l.officer.put("/clients/"+almaz+"/connections/"+newID(), object{"version": 0, "why": "family", "ended": false, "with_id": tigist}, "")
	l.put("/possible-debts/"+newID(), with(form, object{"client_id": tigist, "kind": "letter_of_credit", "amount": "100000"}), "")
	l.put("/possible-debts/"+newID(), with(form, object{"client_id": tigist, "kind": "letter_of_credit", "amount": "1"}), "above_one_client")

	l.does(path+"/use", object{"version": 1, "amount": "60000.01", "note": "The road is late"}, "too_much")
	l.does(path+"/use", object{"version": 1, "amount": "15000", "note": "The road is late"}, "")
	l.put(path, with(form, object{"version": 2, "amount": "15000"}), "too_little")
	l.does("/possible-debts/"+line+"/use", object{"version": 1, "amount": "10000", "note": "All of it"}, "")
	l.does("/possible-debts/"+line+"/end", object{"version": 2, "note": "Again"}, "possible_closed")
	l.expect("after some was used", sums(""), "guarantee 1 45000.00 20000.00; letter_of_credit 1 100000.00 20000.00; credit_line 0 0.00 0.00; loan_parts 0 0.00; total 145000.00")
	full := l.read(path)
	if d := full["debt"].(object); words(d["state"], d["used"], d["left"], texts(full["steps"], "what"), full["steps"].([]any)[0].(object)["amount"]) != "open 15000.00 45000.00 used, written 15000.00" {
		t.Errorf("the guarantee: %v", full)
	}

	if got := l.does("/clients/"+tigist+"/status", object{"version": l.version(tigist), "status": "closed", "reason": "Moved away"}, "client_holds"); !strings.Contains(words(got["message"]), "letter of credit P-") {
		t.Errorf("a client with a possible debt: %v", got)
	}
	l.does(path+"/end", object{"version": 2, "note": "The letter came back"}, "")
	if got := len(l.items("/possible-debts")); got != 1 {
		t.Errorf("open: %d", got)
	}
	if got := texts(l.items("/possible-debts?list=closed&client="+almaz), "state"); got != "ended, used" && got != "used, ended" {
		t.Errorf("closed: %s", got)
	}
	if got := len(l.items("/possible-debts?list=over&kind=guarantee&search=" + full["debt"].(object)["number"].(string))); got != 0 {
		t.Errorf("over: %d", got)
	}
}

func possibleSums(s object) string {
	out := ""
	for _, x := range s["items"].([]any) {
		x := x.(object)
		out += words(present(x["kind"], x["count"], x["amount"], x["security"], x["before"])...) + "; "
	}
	return out + words(append([]any{"total"}, present(s["total"], s["before"])...)...)
}

// present leaves out what is not there.
func present(list ...any) (out []any) {
	for _, x := range list {
		if x != nil {
			out = append(out, x)
		}
	}
	return out
}
