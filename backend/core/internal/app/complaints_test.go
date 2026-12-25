package app

import (
	"strings"
	"testing"
	"time"
)

// Each complaint has a number, one person who answers it and a last day. The
// person whom it is about never has it, sees it or checks it (A16.3).
func TestComplaints(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	x.put("/ledger/activities/money_back", object{"version": 0, "account_id": x.account("53100")}, "")
	selam := x.tester.employee("Selam", x.bole)
	_, code := x.newUser("selam.officer", object{"office_id": x.bole, "employee_id": selam, "roles": []any{x.as("Branch manager", object{"office_id": x.bole})}})
	officer := x.begin("selam.officer", code)
	officer.second = nil
	form := func(more object) object {
		return with(object{"client_id": x.marta, "came": "branch", "about": "fee", "way": "sms", "said": "You took the fee twice", "owner_id": x.manager.user, "files": []any{}}, more)
	}
	take := func(who tester, in object, expected string) string {
		t.Helper()
		id := newID()
		who.put("/complaints/"+id, in, expected)
		return id
	}
	answer := func(who tester, id string, version int, more object, expected string) {
		t.Helper()
		who.does("/complaints/"+id+"/answer", with(object{"version": version, "result": "right", "answer": "The fee was taken twice. We gave it back."}, more), expected)
	}
	texts := func(kind string) int {
		return x.copy.db.Count(t, `SELECT count(*) FROM messages.outgoing WHERE kind = '`+kind+`'`)
	}
	list := func(who tester, query string) string {
		var out []string
		for _, c := range who.items("/complaints" + query) {
			out = append(out, c.(object)["number"].(string))
		}
		return strings.Join(out, " ")
	}

	// It counts at once, and the client hears the number at once.
	paper := x.abel.upload("receipt.pdf", "%PDF-1.7 receipt", "")
	fee := take(x.abel, form(object{"files": []any{paper}}), "")
	got := x.manager.read("/complaints/" + fee)
	c := got["complaint"].(object)
	if words(c["number"], c["state"], c["late"], c["due_on"], got["may_answer"], len(got["files"].([]any))) != "C-1 open false 2027-01-05 true 1" {
		t.Errorf("a new complaint: %v", got)
	}
	if code, content := x.manager.file("GET", "/complaints/"+fee+"/files/"+paper, ""); code != 200 || !strings.Contains(content, "receipt") {
		t.Errorf("its paper: %d", code)
	}
	x.manager.ask("GET", "/complaints/"+fee+"/files/"+newID(), nil, "not_found")
	if texts("complaints.taken") != 1 || !strings.Contains(x.manager.notices(), "C-1 is yours") {
		t.Errorf("who heard of it: %d, %s", texts("complaints.taken"), x.manager.notices())
	}
	for _, wrong := range []struct {
		more object
		code string
	}{{object{"about": "person"}, "field_missing"}, {object{"about": "person", "person_id": newID()}, "employee_unknown"}, {object{"client_id": newID()}, "client_unknown"},
		{object{"said": " "}, "field_missing"}, {object{"owner_id": x.abel.user}, "owner_cannot"}, {object{"client_id": x.yonas}, "outside_office"}} {
		take(x.abel, form(wrong.more), wrong.code)
	}

	// About a member of staff.
	about := object{"about": "person", "person_id": selam, "said": "Selam shouted at me"}
	take(x.abel, form(with(about, object{"owner_id": officer.user})), "owner_about")
	take(officer, form(about), "complaint_about_you")
	rude := take(x.abel, form(about), "")
	if w := x.read("/complaints/" + rude)["complaint"].(object)["waits"]; w != nil {
		t.Error("a complaint that somebody only looks at afterwards seems to wait")
	}
	if a, b := list(*x.manager, ""), list(officer, ""); a != "C-1 C-2" || b != "C-1" {
		t.Errorf("the manager sees %s, Selam sees %s", a, b)
	}
	officer.ask("GET", "/complaints/"+rude, nil, "not_found")
	if n := x.read("/complaints/numbers"); words(n["open"], n["mine"], n["late"], n["answered"]) != "2 0 0 0" {
		t.Errorf("the numbers: %v", n)
	}
	people := func(query string) string { return x.manager.sees("/complaints/people?office="+x.bole+query, "name") }
	if a, b := people(""), people("&about="+selam); !strings.Contains(a, "selam officer") || strings.Contains(b, "selam officer") || !strings.Contains(b, "marta manager") {
		t.Errorf("who can answer: %s, about Selam: %s", a, b)
	}
	manager := *x.manager
	manager.second = nil
	x.manager.does("/complaints/"+rude+"/owner", object{"version": 1, "owner_id": officer.user, "note": "Please look"}, "owner_about")

	// The yes to an answer about Selam cannot come from Selam.
	asked := manager.waits("POST", "/complaints/"+rude+"/answer", object{"version": 1, "result": "partly", "answer": "We talked with Selam."})
	officer.says(asked, "approve", "", 409, "about_you")
	if got := officer.sees("/requests?list=to_check", "id"); strings.Contains(got, asked) {
		t.Error("Selam sees the request about the own complaint")
	}
	if w := x.manager.read("/complaints/" + rude)["complaint"].(object)["waits"]; w == nil {
		t.Error("the page does not say that the answer waits")
	}
	x.says(asked, "approve", "", 200, "approved")

	// Only the owner answers. Money goes back in the same step, to an account of
	// this client.
	manager.second = &officer
	answer(*x.boss, fee, 1, nil, "complaint_not_yours")
	manager.does("/complaints/"+fee+"/owner", object{"version": 1, "owner_id": x.manager.user, "note": "Again"}, "same_person")
	manager.does("/complaints/"+fee+"/owner", object{"version": 1, "owner_id": x.boss.user, "note": "You were there"}, "")
	boss := *x.boss
	boss.second = &officer
	back := object{"money_back": "15.00", "account_id": x.savings}
	answer(boss, fee, 1, back, "changed_meanwhile")
	answer(boss, fee, 2, with(back, object{"result": "not_right"}), "money_without_right")
	answer(boss, fee, 2, with(back, object{"account_id": x.other}), "account_of_other")
	answer(boss, fee, 2, with(back, object{"money_back": "15.005"}), "amount_wrong")
	answer(boss, fee, 2, object{"money_back": "15.00"}, "field_missing")
	before := x.balance("53100")
	paid := boss.waits("POST", "/complaints/"+fee+"/answer", with(object{"version": 2, "result": "right", "answer": "You are right."}, with(back, object{"lesson": "The program refuses a second fee"})))
	if w := x.manager.read("/complaints/" + fee)["complaint"].(object)["waits"]; w == nil {
		t.Error("the page does not say that the answer with money waits")
	}
	x.says(paid, "approve", "", 200, "approved")
	answer(boss, fee, 3, back, "complaint_over")
	if got := x.money(x.savings); got != "100015.00 100015.00" || x.balance("53100") == before {
		t.Errorf("after the money back: %s, cost %s", got, x.balance("53100"))
	}
	got = x.manager.read("/complaints/" + fee)
	if words(got["money_back"], got["currency"], got["complaint"].(object)["result"]) != "15.00 ETB right" {
		t.Errorf("the answer: %v", got)
	}
	x.expect("the history", x.manager.what(got["history"]), "answered, passed, taken")
	if texts("complaints.answered") != 2 {
		t.Errorf("%d answers went out", texts("complaints.answered"))
	}
	x.expect("the answered ones", list(manager, "?list=answered"), "C-2 C-1")
	x.booksFit()

	// A late one is told once, to the owner and to the managers there.
	days := x.read("/complaints/rule")
	x.put("/complaints/rule", with(days, object{"days": 61}), "field_wrong")
	x.put("/complaints/rule", with(days, object{"days": 1}), "")
	take(x.abel, form(object{"way": "letter", "about": "other", "said": "Long wait"}), "")
	if err := x.app.tellComplaints(ctx, x.in(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(x.manager.notices(), "is late") {
		t.Error("told too early")
	}
	x.moveBusinessDate("2026-12-29")
	for range 2 {
		if err := x.app.tellComplaints(ctx, x.in(), time.Now().Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Count(x.manager.notices(), "C-3 is late"); got == 0 {
		t.Error("nobody hears that the complaint is late")
	}
	x.expect("late", list(manager, "?list=late"), "C-3")
	x.expect("by number", list(manager, "?search=c-3"), "C-3")
	x.expect("by name", list(manager, "?search=marta&about=other&client="+x.marta+"&office="+x.bole), "C-3")
	x.expect("mine", list(manager, "?list=mine&limit=1"), "C-3")
}

// sees gives one field of every line of a list.
func (s tester) sees(path, field string) string {
	s.t.Helper()
	return texts(s.items(path), field)
}

// what gives the steps of a history.
func (s tester) what(history any) string { return texts(history, "what") }
