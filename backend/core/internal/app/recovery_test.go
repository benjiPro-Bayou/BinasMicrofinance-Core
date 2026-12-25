package app

import (
	"fmt"
	"strings"
	"testing"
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
	if e := l.read(at)["history"].([]any)[0].(object); e["outside"] != true || words(e["how"], e["who"], e["reason"], e["time"]) != "call client bad_sales 20:30" {
		t.Errorf("the call: %v", e)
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
