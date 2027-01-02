package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// The next step of a late loan comes by its late days, a promise is checked in
// the night, and what somebody did ends the step (A16.4).
func TestLateLoans(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, hers := l.saver("Tigist")
	today := ""
	nights := func(until string) { l.nights(until); today = until }
	first, second := l.ready(almaz, "40000", nil), l.ready(tigist, "10000", nil)
	nights("2025-12-29")
	loan := l.paysOut(first, almaz, account, nil, "")
	other := l.paysOut(second, tigist, hers, nil, "")
	at := "/late-loans/" + loan
	next := func() string {
		t.Helper()
		late := l.read(at)["late"].(object)
		s, there := late["step"].(object)
		if !there {
			return "none"
		}
		return words(s["what"], s["who"], s["from"], s["before"])
	}
	says := func(more object, expected string) {
		t.Helper()
		l.does(at+"/contacts", with(object{"version": l.read(at)["late"].(object)["version"], "how": "call", "who": "client", "on": today, "at": "10:30", "said": "She pays soon"}, more), expected)
	}
	history := func() string { t.Helper(); return texts(l.read(at)["history"], "what") }
	told := func(kind string) int {
		return l.copy.db.Count(t, `SELECT count(*) FROM recovery.tell WHERE kind = 'recovery.`+kind+`'`)
	}
	numbers := func() string {
		n := l.read("/late-loans/numbers")
		return words(n["late"], n["to_do"], n["over"], n["promises"], n["kept"], n["broken"], n["decisions"])
	}

	nights("2026-01-29")
	l.ask("GET", at, nil, "not_found")
	l.paid(other, hers, "2026-01-29", "916.80", nil, "")

	// The system reminds on the first day, and the loan officer calls on the third.
	nights("2026-01-30")
	l.expect("the first day", next(), "call officer 2026-02-01 2026-02-03")
	if told("reminder") != 1 || history() != "message, late" || len(l.items("/late-loans")) != 0 || len(l.items("/late-loans?list=late")) != 1 {
		t.Errorf("the first day: %d reminders, %s", told("reminder"), history())
	}
	nights("2026-02-04")
	l.expect("numbers when the call is late", numbers(), "1 1 1 0 0 0 0")

	for _, wrong := range []struct {
		more object
		code string
	}{{object{"said": ""}, "field_missing"}, {object{"who": "family", "amount": "100", "pay_on": "2026-02-05"}, "promise_of_other"}, {object{"amount": "100"}, "field_missing"}, {object{"pay_on": "2026-02-05"}, "field_missing"},
		{object{"amount": "0", "pay_on": "2026-02-05"}, "amount_wrong"}, {object{"amount": "10", "pay_on": "2026-02-03"}, "day_outside"}, {object{"on": "2026-02-05"}, "day_outside"}, {object{"on": "2026-01-20"}, "day_outside"}, {object{"version": 77}, "changed_meanwhile"}} {
		says(wrong.more, wrong.code)
	}
	says(object{"who": "nobody", "said": ""}, "")
	l.expect("nobody was there", next(), "call officer 2026-02-01 2026-02-03")
	says(object{"at": "20:30", "amount": "2000", "pay_on": "2026-02-06", "remind": true, "reason": "bad_sales"}, "")
	l.expect("after the call", next(), "visit officer 2026-02-13 2026-02-18")
	if e := l.read(at)["history"].([]any)[0].(object); e["outside"] != true || words(e["how"], e["who"], e["reason"], e["time"], e["amount"], e["pay_on"]) != "call client bad_sales 20:30 2000.00 2026-02-06" {
		t.Errorf("the call: %v", e)
	}

	// A call does not spoil a decision that waits for a second person.
	if v := words(l.read(at)["late"].(object)["version"]); v != "1" {
		t.Errorf("version %v after calls", v)
	}

	// A promise that is not kept, and another one: the manager decides.
	nights("2026-02-05")
	if told("tomorrow") != 1 {
		t.Error("nobody was reminded of the promise")
	}
	nights("2026-02-06")
	l.expect("the day of the promise", numbers(), "1 0 0 1 0 0 0")
	nights("2026-02-07")
	l.expect("one broken promise", next(), "visit officer 2026-02-13 2026-02-18")
	says(object{"amount": "3000", "pay_on": "2026-02-07"}, "")
	nights("2026-02-09")
	l.expect("two broken promises", next(), "decision manager 2026-02-08 2026-02-13")
	l.expect("their numbers", numbers(), "1 1 0 0 0 2 1")
	decides := func(decision string, more object, expected string) {
		t.Helper()
		l.does(at+"/decisions", with(object{"version": l.read(at)["late"].(object)["version"], "decision": decision, "why": "The harvest comes", "files": []any{}}, more), expected)
	}
	decides("wait", nil, "field_missing")
	decides("wait", object{"until": "2026-02-09"}, "day_outside")
	paper := l.upload("harvest.pdf", "%PDF-1.7 harvest", "")
	decides("wait", object{"until": "2026-02-20", "files": []any{paper}}, "")
	l.expect("after the decision", next(), "visit officer 2026-02-20 2026-02-25")
	if code, content := l.file("GET", at+"/files/"+paper, ""); code != 200 || !strings.Contains(content, "harvest") {
		t.Errorf("the paper of the decision: %d", code)
	}
	l.ask("GET", at+"/files/"+newID(), nil, "not_found")

	// Letters.
	writes := func(letter, to, way, expected string) {
		t.Helper()
		l.does(at+"/letters", object{"version": l.read(at)["late"].(object)["version"], "letter": letter, "to": to, "way": way}, expected)
	}
	text := l.read(at + "/letter-text?letter=second&to=" + almaz)
	if !strings.Contains(text["body"].(string), "is 11 days late") || !strings.Contains(text["body"].(string), "ETB 3,667.20") && !strings.Contains(text["body"].(string), "ETB 3667.20") || fmt.Sprint(text["languages"]) != "[en]" {
		t.Errorf("the letter: %v", text)
	}
	writes("first", tigist, "paper", "letter_to_client")
	writes("guarantor", tigist, "paper", "not_guarantor")
	writes("second", almaz, "paper", "")
	writes("last", almaz, "sms", "")
	if n := l.copy.db.Count(t, `SELECT count(*) FROM messages.outgoing WHERE kind = 'recovery.letter_last'`); n != 1 {
		t.Errorf("%d letters by SMS", n)
	}
	if list := l.items("/late-loans/letters"); texts(list, "letter") != "last, second" || list[0].(object)["to"].(object)["name"] != list[0].(object)["client"].(object)["name"] {
		t.Errorf("the letters: %v", list)
	}
	l.put("/complaints/"+newID(), object{"client_id": almaz, "came": "branch", "about": "loan", "way": "sms", "said": "I paid already", "owner_id": l.user, "files": []any{}}, "")
	writes("second", almaz, "paper", "complaint_open")

	// A letter ends the step of the letter, and later steps follow.
	nights("2026-03-02")
	l.expect("a month later", next(), "letter manager 2026-02-28 2026-03-05")
	if l.read(at)["late"].(object)["complaint"] != true {
		t.Error("the page does not say that there is a complaint")
	}

	// A kept promise, and the end.
	owes := l.read("/loans/" + loan)["loan"].(object)["late"].(string)
	l.deposits(account, "20000", nil, "")
	says(object{"how": "visit", "amount": owes, "pay_on": "2026-03-03"}, "")
	l.paid(loan, account, "2026-03-02", owes, nil, "")
	nights("2026-03-03")
	says(nil, "not_late")
	l.expect("paid, and Tigist is late now", numbers(), "1 1 0 0 1 0 0")
	if h := history(); !strings.HasPrefix(h, "over, promise_kept, contact") {
		t.Errorf("the history: %s", h)
	}
	if p := l.items("/late-loans/promises"); texts(p, "state") != "kept, broken, broken" || p[0].(object)["paid"] != owes {
		t.Errorf("the promises: %v", p)
	}
	l.troubles(0)
}

// Everybody can set the own steps, and wrong ones are refused.
func TestStepsForLateLoans(t *testing.T) {
	t.Parallel()
	s, _ := withStaff(t, "2026-12-24")
	at := "/late-loans/rule"
	rule := s.read(at)
	if words(rule["version"], rule["broken"], rule["from"], rule["until"], len(rule["steps"].([]any))) != "0 2 08:00 20:00 6" {
		t.Errorf("the rule at the start: %v", rule)
	}
	step := func(days int, what, who string) object {
		return object{"days": days, "what": what, "who": who, "within": 3}
	}
	steps := func(list ...any) object { return with(rule, object{"steps": list}) }
	s.put(at, steps(step(5, "call", "officer"), step(5, "visit", "officer")), "steps_order")
	s.put(at, steps(step(5, "message", "officer")), "step_who")
	s.put(at, steps(step(5, "call", "system")), "step_who")
	s.put(at, with(rule, object{"until": "07:00"}), "time_wrong")
	s.put(at, steps(step(2, "message", "system"), step(5, "call", "officer")), "")
	if got := s.read(at); words(got["version"], len(got["steps"].([]any))) != "1 2" {
		t.Errorf("the new rule: %v", got)
	}
}

// The money from a security pays the costs, then the loan, and what is left
// goes back to the owner (A16.4).
func TestSellingASecurity(t *testing.T) {
	t.Parallel()
	l := pays(t)
	gold := l.add("/risk-rules/collateral_type", "Gold", object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "1000", "share": "80"}, object{"quantity": "10"})
	pledges := func(client string) (item, application string) {
		t.Helper()
		item = newID()
		l.officer.put("/clients/"+client+"/collateral/"+item, object{"version": 0, "type_id": gold, "name": "Gold chain", "quantity": "70", "files": []any{}, "status": "here"}, "")
		return item, l.ready(client, "40000", object{"security": []object{{"client_id": client, "item_id": item, "amount": "40000"}}})
	}
	almaz, account := l.saver("Almaz")
	tigist, hers := l.saver("Tigist")
	chain, first := pledges(almaz)
	ring, second := pledges(tigist)
	l.nights("2025-12-29")
	loan := l.paysOut(first, almaz, account, nil, "")
	other := l.paysOut(second, tigist, hers, nil, "")
	l.nights("2026-02-02")

	about := func(loan, path string) string { return "/late-loans/" + loan + path }
	late := func(loan string) object { t.Helper(); return l.read(about(loan, "")) }
	thing := func(loan string) object { t.Helper(); return late(loan)["securities"].([]any)[0].(object) }
	takes := func(loan, item, expected string) {
		t.Helper()
		l.does(about(loan, "/securities/"+item+"/taking"), object{"version": thing(loan)["version"], "note": "In the safe, seen by two", "files": []any{}}, expected)
	}
	decides := func(loan, what string) {
		t.Helper()
		l.does(about(loan, "/decisions"), object{"version": late(loan)["late"].(object)["version"], "decision": what, "why": "She does not answer", "files": []any{}}, "")
	}
	takes(loan, chain, "security_not_decided")
	decides(loan, "security")
	takes(loan, ring, "not_found")
	takes(loan, chain, "")
	takes(loan, chain, "security_state")
	l.does(about(loan, "/securities/"+chain+"/return"), object{"version": 1, "reason": "She promised to pay"}, "")
	takes(loan, chain, "")
	x := thing(loan)
	if words(x["state"], x["version"], x["name"], x["amount"], len(x["accounts"].([]any))) != "taken 3 Gold chain 40000.00 1" {
		t.Fatalf("the security: %v", x)
	}

	// The court.
	court := func(more object, expected string) {
		t.Helper()
		l.put(about(loan, "/court"), with(object{"version": 0, "court": "Bole first instance court", "number": "221/2018", "state": "open", "next_on": "2026-02-20", "costs": "350", "files": []any{}}, more), expected)
	}
	court(object{"next_on": "2026-02-01"}, "date_wrong")
	court(object{"costs": "1.005"}, "amount_wrong")
	court(nil, "")
	court(nil, "changed_meanwhile")
	court(object{"version": 1, "state": "won", "note": "The chain is sold"}, "")
	if c := late(loan)["court"].(object); words(c["state"], c["version"], c["next_on"], c["number"]) != words("won", 2, nil, "221/2018") {
		t.Errorf("the court: %v", c)
	}

	// More money than the loan needs.
	sale := "/securities/" + chain + "/sale"
	sells := func(more object, expected string) {
		t.Helper()
		l.does(about(loan, sale), with(object{"version": 3, "buyer": "Abebe Gold Shop", "price": "60000", "costs": "2000", "account_id": account, "files": []any{}}, more), expected)
	}
	// What the client may hold does not keep back money that is owed to them.
	rules := l.read("/client-rules")
	for _, level := range rules["levels"].([]any) {
		level.(object)["most"] = "50000"
	}
	l.put("/client-rules", rules, "")
	before := l.balance("10200")
	p := l.read(about(loan, sale+"?price=60000&costs=2000"))
	sells(object{"costs": "60000"}, "costs_too_high")
	sells(object{"price": "0"}, "amount_wrong")
	sells(object{"account_id": hers}, "account_of_other")
	sells(object{"version": 1}, "changed_meanwhile")
	sells(nil, "")
	sells(object{"version": 4}, "not_late")
	got := thing(loan)["sale"].(object)
	if words(got) != words(p) || got["price"] != "60000.00" || got["back"] == "0.00" {
		t.Errorf("the sale %v is not what the page showed: %v", got, p)
	}
	if s := l.read("/loans/" + loan)["loan"].(object); s["status"] != "closed" {
		t.Errorf("the loan: %v", s)
	}
	moves := l.items("/accounts/" + account + "/movements")
	if a, b := moves[0].(object), moves[1].(object); words(a["kind"], a["amount"], b["kind"], b["amount"]) != words("loan_payment", "-"+got["to_loan"].(string), "security_sale", "58000.00") || a["balance"] != decimal.RequireFromString("40100").Add(decimal.RequireFromString(got["back"].(string))).StringFixed(2) {
		t.Errorf("the account: %v %v", a, b)
	}
	if l.balance("10200") == before {
		t.Error("the bank did not get the money")
	}
	if item := l.items("/clients/" + almaz + "/collateral")[0].(object); item["status"] != "gone" {
		t.Errorf("the chain: %v", item)
	}

	// Less than the loan needs: all of it pays, and the loan is late still.
	decides(other, "court")
	takes(other, ring, "")
	l.does(about(other, "/securities/"+ring+"/sale"), object{"version": 1, "buyer": "Abebe Gold Shop", "price": "3000", "costs": "0", "account_id": hers, "files": []any{}}, "")
	if s := thing(other)["sale"].(object); words(s["to_loan"], s["back"]) != "3000.00 0.00" {
		t.Errorf("a small sale: %v", s)
	}
	l.expect("her money", l.money(hers), "40100.00 40100.00")
	l.nights("2026-02-03")
	if len(l.items("/late-loans?list=late")) != 1 {
		t.Error("the loan that is not paid back is not late")
	}
	l.balanced()
	l.troubles(0)
}

// lateLoans makes loans with a payment each day that nobody paid, for the
// browser tests. Each has a security and a guarantor.
func (s tester) lateLoans(names map[string]string) {
	s.t.Helper()
	today, office := s.businessDate(), s.item("/offices", "Bole")
	l := lent{lending: lending{tester: s, bole: office, payout: today}}
	l.officer, l.manager, l.employee = s.staffOf(office, "late")
	s.does("/ledger/entries", object{"office_id": office, "currency": "ETB", "comment": "Own capital", "debit": []object{part(s.account("10200"), "500000")}, "credit": []object{part(s.account("31100"), "500000")}}, "")
	l.simple = s.add("/products/loan", "Daily market loan", with(s.loanTerms(), object{"unit": "days", "changeable": true}), object{"date": today, "amount": "20000"})
	l.savings = s.savingsProduct("Market savings", object{"rate": "0"})
	gold := s.add("/risk-rules/collateral_type", "Market gold", object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "1000", "share": "80"}, object{"quantity": "10"})
	for name, friend := range names {
		client, account := l.saver(name)
		stands, item := s.people(office, friend)[0], newID()
		l.officer.put("/clients/"+client+"/collateral/"+item, object{"version": 0, "type_id": gold, "name": "Gold chain", "quantity": "30", "files": []any{}, "status": "here"}, "")
		id := l.ready(client, "20000", object{"security": []object{{"client_id": client, "item_id": item, "amount": "20000"}}, "members": []object{{"client_id": client, "amount": "20000", "income": "400000"}},
			"guarantors": []object{{"client_id": stands, "amount": "20000", "relationship": "Friend", "answer": "yes"}}})
		l.paysOut(id, client, account, nil, "")
	}
	s.fieldSamples(l)
	s.nights("2026-12-23")
}
