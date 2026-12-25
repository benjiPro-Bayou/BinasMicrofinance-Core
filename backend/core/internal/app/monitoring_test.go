package app

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/change"
)

// looks lets the rules see everything that was booked until now. Work of other
// tests on the same server can hold the reader back for a moment.
func (s tester) looks() {
	s.t.Helper()
	i := s.in()
	mark := func() (reads bool) {
		if err := s.copy.db.App.QueryRow(ctx, `SELECT until_id IS NOT NULL FROM monitoring.reader`).Scan(&reads); err != nil {
			s.t.Fatal(err)
		}
		return reads
	}
	// The first round may end one that began earlier, so there are two.
	for range 2 {
		s.until("the rules looked", func() bool {
			if err := s.app.lookAtPayments(ctx, i, time.Now().Add(time.Minute)); err != nil {
				s.t.Fatal(err)
			}
			return !mark()
		})
	}
}

func (s tester) staff(name, role string, more object) tester {
	s.t.Helper()
	_, code := s.newUser(name, with(object{"roles": []any{s.as(role)}}, more))
	return s.begin(name, code)
}

// alerts gives "rule amount payments" of each alert of a list.
func (s tester) alerts(query string) string {
	s.t.Helper()
	var out []string
	for _, a := range s.items("/monitoring/alerts" + query) {
		a := a.(object)
		out = append(out, words(a["rule"], a["amount"], a["payments"]))
	}
	return strings.Join(out, ", ")
}

func TestRulesThatLookAtPayments(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	rahel, dawit := s.staff("rahel.watch", "Compliance officer", nil), s.staff("dawit.watch", "Compliance officer", nil)
	rahel.second = &dawit

	// A rule changes in the portal with a second person (A15.4).
	list := rahel.items("/monitoring/rules")
	if texts(list, "rule") != "unusual, many_small, in_and_out, slept, large_cash, hold_new, hold_fast, hold_slept, hold_sent" || texts(list, "active") != "true, true, true, true, true, false, false, false, false" {
		t.Fatalf("the samples: %v", list)
	}
	rule := func(kind string, version int, more object, expected string) {
		t.Helper()
		rahel.put("/monitoring/rules/"+kind, with(object{"version": version, "active": true, "amount": "100000", "days": 7, "reason": "The board wants it"}, more), expected)
	}
	rule("unusual", 1, nil, "field_missing")
	rule("unusual", 1, object{"times": 3, "percent": 10}, "field_wrong")
	rule("unusual", 1, object{"times": 3, "amount": "0"}, "amount_wrong")
	rule("unusual", 0, object{"times": 3}, "changed_meanwhile")
	alone := rahel.alone()
	form := object{"version": 1, "active": true, "amount": "50000", "times": 4, "days": 60, "reason": "The board wants it"}
	asked := alone.waits("PUT", "/monitoring/rules/unusual", form)
	alone.says(asked, "approve", "", 409, "own_request")
	dawit.says(asked, "approve", "", 200, "approved")
	if r := rahel.items("/monitoring/rules")[0].(object); words(r["amount"], r["times"], r["days"], r["version"]) != "50000.00 4 60 2" {
		t.Errorf("the new rule: %v", r)
	}
	if d := rahel.read("/monitoring/days"); words(d["alerts"], d["cases"], d["version"]) != "2 10 1" {
		t.Errorf("the days: %v", d)
	}
	rahel.put("/monitoring/days", object{"version": 1, "alerts": 1, "cases": 5}, "")

	// Payments go through as always; the rules look afterwards.
	marta, small := s.saver(s.bole, "Marta", "100")
	hana, fast := s.saver(s.bole, "Hana", "100")
	yonas, plain := s.saver(s.merkato, "Yonas", "40000")
	*s.at = s.bole
	cash := object{"payment_type_id": s.cash()}
	for range 3 {
		s.deposits(small, "101000", cash, "")
	}
	s.deposits(fast, "200000", nil, "")
	s.withdraws(fast, "170000", nil, "")
	s.deposits(plain, "10000", nil, "")
	s.looks()
	of := func(client string) string { t.Helper(); return rahel.alerts("?client=" + client) }
	s.expect("many small ones", of(marta), "unusual 303100.00 4, many_small 303000.00 3")
	s.expect("in and out", of(hana), "unusual 200100.00 3, in_and_out 200100.00 3")
	s.expect("the usual", of(yonas), "unusual 50000.00 2")

	// The same thing is told once, and a payment that was taken back does not count.
	back := s.deposits(small, "101000", cash, "")
	s.does("/account-entries/"+back["entry_id"].(string)+"/undoing", object{"reason": "Wrong client"}, "")
	s.looks()
	s.expect("told once", of(marta), "unusual 303100.00 4, many_small 303000.00 3")
	id := rahel.items("/monitoring/alerts?rule=many_small")[0].(object)["id"].(string)
	full := rahel.read("/monitoring/alerts/" + id)
	if got := texts(full["payments"], "amount"); got != "101000.00, 101000.00, 101000.00, 100.00" {
		t.Errorf("the payments behind it: %s", got)
	}
	if p := full["payments"].([]any)[0].(object); words(p["kind"], p["cash"], p["office"]) != "deposit true Bole" {
		t.Errorf("a payment: %v", p)
	}

	// Somebody with a usual day of 100,000 may bring 300,000 but not 900,000.
	s.copy.db.Exec(t, `UPDATE monitoring.alert SET until_day = until_day - 100 WHERE client_id = $1`, yonas)
	s.copy.db.Exec(t, `INSERT INTO monitoring.day (client_id, currency, on_day, money_in, money_out, cash_in, cash_out, lent, payments) SELECT $1, 'ETB', date '2026-12-22' - n, 100000, 0, 0, 0, 0, 1 FROM generate_series(1, 5) n`, yonas)
	s.deposits(plain, "250000", nil, "")
	s.looks()
	s.expect("not far from the usual", of(yonas), "unusual 50000.00 2")
	s.deposits(plain, "600000", nil, "")
	s.looks()
	s.expect("far from the usual", of(yonas), "unusual 50000.00 2, unusual 900000.00 4")

	// An account that slept.
	sara, slept := s.saver(s.bole, "Sara", "900")
	card := newID()
	s.put("/clients/"+sara+"/papers/"+card, s.idCard("AA-7001"), "")
	s.copy.db.Exec(t, `UPDATE accounts.account SET status = 'dormant' WHERE id = $1`, slept)
	photo := newID()
	s.put("/clients/"+sara+"/papers/"+photo, s.paper("photo", nil), "")
	s.about(slept, "status", object{"what": "wake", "reason": "The client came", "paper_id": card, "seen": true}, "")
	s.looks()
	s.expect("only awake", of(sara), "")
	s.withdraws(slept, "800", nil, "")
	s.looks()
	s.expect("awake and used", of(sara), "slept 800.00 1")

	// Each alert has an owner, who was told; the work is shared.
	if n := s.copy.db.Count(t, `SELECT count(*) FROM monitoring.alert WHERE owner_id IS NULL`); n != 0 {
		t.Errorf("%d alerts without an owner", n)
	}
	a, b := len(rahel.items("/monitoring/alerts?list=mine")), len(dawit.items("/monitoring/alerts?list=mine"))
	if a+b != 7 || a-b > 1 || b-a > 1 || !strings.Contains(rahel.notices(), "Something new for you") {
		t.Errorf("%d and %d alerts, %s", a, b, rahel.notices())
	}

	// Late ones are told once a day.
	late := func(who tester) int { return strings.Count(who.notices(), "Something of yours is late") }
	s.looks()
	before := late(rahel)
	s.moveBusinessDate("2026-12-29")
	s.looks()
	s.looks()
	if before != 0 || late(rahel) != 1 {
		t.Errorf("told %d times too early, then %d times", before, late(rahel))
	}
	if n := rahel.read("/monitoring/numbers"); words(n["alerts"], n["alerts_late"], n["cases"]) != "7 7 0" {
		t.Errorf("the numbers: %v", n)
	}

	// Two records that are joined keep their alerts, and the sums are one.
	twin := s.people(s.bole, "Zewditu")[0].(string)
	s.copy.db.Exec(t, `UPDATE monitoring.alert SET client_id = $2 WHERE client_id = $1`, sara, twin)
	s.copy.db.Exec(t, `INSERT INTO monitoring.day (client_id, currency, on_day, money_in, money_out, cash_in, cash_out, lent, payments) VALUES ($1, 'ETB', '2026-12-22', 7, 0, 0, 0, 0, 1)`, twin)
	s.joins(twin, marta)
	s.expect("after the joining", of(marta), "unusual 303100.00 4, many_small 303000.00 3, slept 800.00 1")
	if n := s.copy.db.Count(t, `SELECT payments FROM monitoring.day WHERE client_id = $1 AND on_day = '2026-12-22'`, marta); n != 5 {
		t.Errorf("%d payments of both", n)
	}
	s.moveBusinessDate("2027-12-29")
	if err := pgx.BeginFunc(ctx, s.in().Pool, func(tx pgx.Tx) error { return forgetPayments(ctx, tx, change.Record{}) }); err != nil {
		t.Fatal(err)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM monitoring.day`); n != 0 {
		t.Errorf("%d old sums are left", n)
	}
}

// An alert is decided with a reason, and a case holds what was found out. Who
// is not in the compliance office hears nothing of it (A15.4).
func TestCasesThatNobodyElseSees(t *testing.T) {
	t.Parallel()
	s := withLimits(t)
	rahel, dawit := s.staff("rahel.watch", "Compliance officer", nil), s.staff("dawit.watch", "Compliance officer", nil)
	rahel.second, dawit.second = &dawit, &rahel
	officer, manager, _ := s.staffOf(s.bole, "bole")
	teller := s.staff("abel.teller", "Teller", object{"office_id": s.bole, "roles": []any{s.as("Teller", object{"office_id": s.bole})}})
	auditor := s.staff("audit.one", "Auditor", nil)
	marta, _ := s.saver(s.bole, "Marta", "500000")
	hana, _ := s.saver(s.merkato, "Hana", "500000")
	s.looks()

	who := map[string]tester{"rahel watch": rahel, "dawit watch": dawit}
	alert := func(client string) (string, tester) {
		t.Helper()
		a := rahel.items("/monitoring/alerts?client=" + client)[0].(object)
		return a["id"].(string), who[a["owner"].(object)["name"].(string)]
	}
	first, owner := alert(marta)
	other := rahel
	if owner.user == rahel.user {
		other = dawit
	}
	s.expect("who can have it", texts(rahel.items("/monitoring/people?office="+s.bole), "name"), "dawit watch, rahel watch")
	path := "/monitoring/alerts/" + first
	caseID := newID()
	decide := object{"version": 1, "state": "case", "case_id": caseID, "reason": "She has no such income"}
	other.does(path+"/decision", decide, "not_your_case")
	owner.does(path+"/decision", object{"version": 1, "state": "case", "reason": "x"}, "field_missing")
	owner.does(path+"/owner", object{"version": 1, "owner_id": manager.user, "note": "Please look"}, "owner_cannot_decide")
	owner.does(path+"/owner", object{"version": 1, "owner_id": owner.user, "note": "Please look"}, "same_person")
	owner.does(path+"/owner", object{"version": 1, "owner_id": other.user, "note": "Please look"}, "")
	owner, other = other, owner
	owner.does(path+"/decision", decide, "changed_meanwhile")
	decide["version"] = 2
	alone := owner.alone()
	asked := alone.waits("POST", path+"/decision", decide)
	if w := owner.read(path)["alert"].(object)["waits"]; w == nil {
		t.Error("the page does not say that the decision waits")
	}
	for name, x := range map[string]tester{"the administrator": s.tester, "the manager": manager, "the auditor": auditor} {
		x.ask("GET", "/requests/"+asked, nil, "not_found")
		if strings.Contains(string(jsonOf(t, x.read("/requests?list=to_check"))), asked) {
			t.Errorf("%s sees the request", name)
		}
	}
	other.says(asked, "approve", "", 200, "approved")
	owner.does(path+"/decision", with(decide, object{"version": 3}), "alert_decided")
	full := owner.read(path)
	if a := full["alert"].(object); words(a["state"], a["reason"], a["case"].(object)["name"]) != "case She has no such income K-1" || a["decided_by"] == nil {
		t.Errorf("the decided alert: %v", a)
	}

	// The case: notes, papers, another owner, a report and its receipt.
	at := "/monitoring/cases/" + caseID
	second, has := alert(hana)
	has.does("/monitoring/alerts/"+second+"/decision", object{"version": 1, "state": "case", "case_id": caseID, "reason": "The same"}, "case_of_other")
	has.does("/monitoring/alerts/"+second+"/decision", object{"version": 1, "state": "nothing", "reason": "She sold a house"}, "")
	paper := owner.upload("letter.pdf", "%PDF-1.7 letter", "")
	owner.does(at+"/notes", object{"note": "Her employer\nsays no", "files": []any{paper}}, "")
	owner.does(at+"/notes", object{"note": " ", "files": []any{}}, "field_missing")
	if code, content := other.file("GET", at+"/files/"+paper, ""); code != 200 || !strings.Contains(content, "letter") {
		t.Errorf("the paper of the case: %d", code)
	}
	other.ask("GET", at+"/files/"+newID(), nil, "not_found")
	choose := func(x tester, version int, choice string, more object, expected string) {
		t.Helper()
		x.does(at+"/decision", with(object{"version": version, "choice": choice, "reason": "We talked with her"}, more), expected)
	}
	owner.does(at+"/receipt", object{"version": 1, "sent_on": "2026-12-22", "receipt": "FIS-77"}, "no_report")
	choose(other, 1, "nothing", nil, "not_your_case")
	choose(owner, 1, "papers", nil, "field_missing")
	choose(owner, 1, "papers", object{"until": "2026-12-01"}, "date_past")
	choose(owner, 1, "papers", object{"until": "2026-12-30"}, "")
	choose(owner, 2, "risk", object{"report": "x"}, "field_wrong")
	owner.does(at+"/owner", object{"version": 2, "owner_id": other.user, "note": "I am away"}, "")
	owner, other = other, owner
	choose(owner, 3, "report", nil, "field_missing")
	choose(owner, 3, "report", object{"report": "She paid in 500,000.\nNobody knows from where."}, "")
	choose(owner, 4, "nothing", nil, "case_reporting")
	owner.does(at+"/receipt", object{"version": 4, "sent_on": "2026-12-23", "receipt": "FIS-77"}, "date_wrong")
	owner.does(at+"/receipt", object{"version": 4, "sent_on": "2026-12-22", "receipt": "FIS-77"}, "")
	owner.does(at+"/notes", object{"note": "More", "files": []any{}}, "case_closed")
	c := owner.read(at)
	if words(c["case"].(object)["state"], c["receipt"], c["sent_on"], len(c["files"].([]any)), len(c["alerts"].([]any)), c["may_decide"]) != "closed FIS-77 2026-12-22 1 1 false" || c["made_by"] == nil || c["approved_by"] == nil || c["made_by"] == c["approved_by"] {
		t.Errorf("the case that is over: %v", c)
	}
	s.expect("its history", owner.what(c["history"]), "receipt, decided, passed, decided, note, alert, opened")
	free := newID()
	owner.put("/monitoring/cases/"+free, object{"client_id": newID(), "reason": "A call from the police"}, "client_unknown")
	owner.put("/monitoring/cases/"+free, object{"client_id": hana, "reason": "A call from the police"}, "")
	for query, want := range map[string]string{"": "K-2", "?list=reported": "K-1", "?list=closed": "K-1", "?list=mine": "K-2", "?list=late": "", "?search=K-1&list=closed": "K-1", "?search=hana": "K-2", "?client=" + marta: ""} {
		s.expect("cases "+query, owner.sees("/monitoring/cases"+query, "number"), want)
	}
	s.expect("decided alerts", owner.alerts("?list=decided&search=marta"), "unusual 500000.00 1")

	// Administrators give this right to others, never to themselves.
	s.cells("own_access", [3]string{"Administrator", "monitoring.case.decide", "both"})
	s.cells("", [3]string{"Back office", "monitoring.case.note", "both"}, [3]string{"Back office", "monitoring.alert.pass", "see"})

	s.put("/emergency-access/"+newID(), object{"user_id": s.user, "action": "monitoring.case.note", "hours": 1, "why": "Curious"}, "action_not_here")

	// Nobody else hears of it: not on a page, not in the trail, not in a
	// report, not in a message.
	for name, x := range map[string]tester{"the teller": teller, "the officer": officer, "the manager": manager, "the administrator": s.tester, "the auditor": auditor} {
		x.second = nil
		for _, p := range []string{"/monitoring/numbers", "/monitoring/alerts", path, "/monitoring/cases", at, at + "/files/" + paper, "/monitoring/people?office=" + s.bole} {
			x.refused(p, "not_allowed")
		}
		x.post403(at+"/notes", object{"note": "Hello", "files": []any{}}, "not_allowed")
		x.post403(path+"/decision", decide, "not_allowed")
		if code, _ := x.file("GET", "/files/"+paper, ""); code == 200 {
			t.Errorf("%s opened the paper", name)
		}
		for _, p := range []string{"/clients/" + marta, "/me/notices", "/requests?list=to_check", "/requests/numbers"} {
			if code, a := x.sendOnly("GET", p, nil, uuid.Nil); code == 200 {
				if text := string(jsonOf(t, a)); strings.Contains(text, "monitoring") || strings.Contains(text, "K-1") || strings.Contains(text, caseID) {
					t.Errorf("%s hears of the case in %s: %s", name, p, text)
				}
			}
		}
	}
	trail := func(x tester) string {
		return string(jsonOf(t, x.read("/audit-trail?limit=200"))) + string(jsonOf(t, x.read("/audit-trail?record=monitoring.case"))) + string(jsonOf(t, x.read("/audit-trail?record=monitoring.alert&record_id="+first)))
	}
	line := owner.items("/audit-trail?record=monitoring.case")[0].(object)["id"].(string)
	for name, x := range map[string]tester{"the administrator": s.tester, "the auditor": auditor} {
		if text := trail(x); strings.Contains(text, "monitoring.case") || strings.Contains(text, "monitoring.alert") || strings.Contains(text, "K-1") {
			t.Errorf("%s reads of the case in the trail", name)
		}
		x.ask("GET", "/audit-trail/"+line, nil, "not_found")
		if code, text := x.file("GET", "/audit-trail/export?record=monitoring.case", ""); code == 200 && strings.Contains(text, "K-1") {
			t.Errorf("%s takes the case out in a file", name)
		}
	}
	if text := string(jsonOf(t, s.read("/approval-report"))); strings.Contains(text, "case") || strings.Contains(text, "watch") {
		t.Errorf("the report about requests tells of the case: %s", text)
	}
	if text := string(jsonOf(t, owner.read("/me/notices"))); !strings.Contains(text, "Something new for you") || strings.Contains(text, "K-1") || strings.Contains(text, "Marta") {
		t.Errorf("the messages of the owner: %s", text)
	}
}

// monitors sets one of the rules with the version of now.
func (s tester) monitors(kind string, more object) {
	s.t.Helper()
	for _, r := range s.items("/monitoring/rules") {
		if r := r.(object); r["rule"] == kind {
			s.put("/monitoring/rules/"+kind, with(object{"version": r["version"], "active": true, "days": 1, "reason": "A test"}, more), "")
		}
	}
}

// Cash above the legal amount on one day, over all branches and ways, gives
// one report with the facts (15.7). The first and the corrected file both stay
// (A15.8).
func TestLargeCash(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	_, _, loan, _ := x.borrows()
	rahel, dawit := x.staff("rahel.watch", "Compliance officer", nil), x.staff("dawit.watch", "Compliance officer", nil)
	rahel.second, dawit.second = &dawit, &rahel
	rahel.monitors("large_cash", object{"amount": "10000"})
	yared := x.teller(x.merkato, "yared.teller")

	x.looks()
	x.expect("a transfer from a bank is no cash", rahel.sees("/monitoring/large-cash", "cash_in"), "")
	x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": "3000", "person": "Her brother Dawit"}, "")
	yared.does("/counter/deposits", object{"account_id": x.savings, "amount": "2500"}, "")
	x.abel.does("/counter/loans", object{"loan_id": loan, "what": "pay", "amount": "4000"}, "")
	x.looks()
	x.expect("9,500 is below", rahel.sees("/monitoring/large-cash", "cash_in"), "")
	x.remits(x.abel, "1000", object{"name": "Lulit Abera"}, "")
	x.out(x.abel, x.savings, "700", nil, "")
	x.looks()
	list := rahel.items("/monitoring/large-cash")
	if len(list) != 1 {
		t.Fatalf("large cash: %v", list)
	}
	first := list[0].(object)
	path := "/monitoring/large-cash/" + first["id"].(string)
	x.expect("the day", words(first["client"].(object)["name"], first["cash_in"], first["cash_out"], first["day"], first["state"], first["late"]), "Marta Of Marta 10515.00 700.00 2026-12-24 open false")
	full := rahel.read(path)
	x.expect("the payments", texts(full["payments"], "what")+" / "+texts(full["payments"], "office"), "deposit, deposit, loan_payment, remittance, withdrawal / Bole, Merkato, Bole, Bole, Bole")
	x.expect("what is missing", strings.Join(strings.Fields(words(full["missing"])), " "), "[address identity]")

	// The file needs the ID and the address, and a second person.
	facts := object{"version": 1, "origin": "She sold a cow", "purpose": "To pay back her loan", "person": ""}
	rahel.does(path+"/facts", facts, "client_facts_missing")
	x.put("/clients/"+x.marta+"/papers/"+newID(), x.idCard("AA-7001"), "")
	form := x.client(x.marta)
	details := form["details"].(object)
	details["version"], details["addresses"] = form["version"], []any{object{"type": "home", "current": true, "city": "Addis Ababa", "street": "Bole road"}}
	x.put("/clients/"+x.marta, details, "")
	receipt := func(version int, on, expected string) {
		t.Helper()
		rahel.does(path+"/receipt", object{"version": version, "sent_on": on, "receipt": "FIS-" + on}, expected)
	}
	receipt(1, "2026-12-24", "no_file")
	alone := rahel.alone()
	asked := alone.waits("POST", path+"/facts", facts)
	alone.says(asked, "approve", "", 409, "own_request")
	dawit.says(asked, "approve", "", 200, "approved")
	receipt(2, "2026-12-23", "date_wrong")
	receipt(2, "2026-12-24", "")
	code, one := rahel.file("GET", path+"/files/1", "")
	for _, want := range []string{"Marta Of Marta", "AA-7001", "Bole road", "She sold a cow", "10515.00", "Her brother Dawit", "Merkato", "loan payment"} {
		if code != 200 || !strings.Contains(one, want) {
			t.Errorf("%d: the file does not say %s: %s", code, want, one)
		}
	}
	rahel.does(path+"/facts", with(facts, object{"version": 3}), "large_done")

	// More cash on the same day: a new file, and the old one stays.
	last := x.abel.does("/counter/deposits", object{"account_id": x.savings, "amount": "500"}, "")
	x.looks()
	again := rahel.read(path)["large"].(object)
	x.expect("after one more payment", words(again["state"], again["cash_in"], again["version"]), "open 11015.00 4")
	rahel.does(path+"/facts", with(facts, object{"version": 4, "person": "Her brother"}), "")
	receipt(5, "2026-12-24", "")
	full = rahel.read(path)
	x.expect("both files", texts(full["files"], "cash_in")+" / "+texts(full["files"], "made_by")+" / "+texts(full["files"], "approved_by")+" / "+texts(full["files"], "receipt"),
		"11015.00, 10515.00 / rahel watch, rahel watch / dawit watch, dawit watch / FIS-2026-12-24, FIS-2026-12-24")
	if _, old := rahel.file("GET", path+"/files/1", ""); old != one {
		t.Error("the first file changed")
	}
	rahel.ask("GET", path+"/files/3", nil, "not_found")
	x.abel.does("/counter/payments/"+last["id"].(string)+"/undoing", object{"reason": "The wrong client"}, "")
	x.looks()
	x.expect("taken back after it was sent", rahel.sees("/monitoring/large-cash", "cash_in"), "10515.00")

	// Late ones are told, and nobody else sees any of it.
	x.moveBusinessDate("2026-12-31")
	x.looks()
	if !strings.Contains(rahel.notices(), "A report about large cash is late") || !strings.Contains(dawit.notices(), "A report about large cash is late") {
		t.Errorf("not told: %s", rahel.notices())
	}
	for _, who := range []tester{x.tester, *x.manager, x.abel} {
		for _, p := range []string{"/monitoring/large-cash", path, path + "/files/1", "/monitoring/payments", "/monitoring/rules"} {
			if p != "/monitoring/rules" || who.user != x.user {
				who.refused(p, "not_allowed")
			}
		}
	}
	if text := string(jsonOf(t, x.read("/audit-trail?limit=200"))); strings.Contains(text, "monitoring.large") {
		t.Error("the administrator reads of large cash in the trail")
	}
}

// A risky payment waits before any money leaves (A15.5), and the teller does
// not hear why.
func TestRiskyPaymentsWait(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	rahel, dawit := x.staff("rahel.watch", "Compliance officer", nil), x.staff("dawit.watch", "Compliance officer", nil)
	rahel.second, dawit.second = &dawit, &rahel
	x.out(x.abel, x.savings, "2000", nil, "") // a sample stops nothing by itself
	rahel.monitors("hold_new", object{"amount": "5000", "days": 7})

	before, cash := x.money(x.savings), cashAt(x.abel)
	refused := x.out(x.abel, x.savings, "3000", nil, "payment_waits") // with the 2,000 of today
	if text := string(jsonOf(t, refused)); strings.Contains(text, "new") || strings.Contains(text, "rule") {
		t.Errorf("the teller hears why: %s", text)
	}
	x.out(x.abel, x.savings, "3000", nil, "payment_waits")
	if x.money(x.savings) != before || cashAt(x.abel) != cash {
		t.Error("money left")
	}
	x.out(x.abel, x.savings, "100", nil, "")
	x.looks()
	list := rahel.items("/monitoring/payments")
	if len(list) != 1 || !strings.Contains(dawit.notices(), "A payment waits for you") {
		t.Fatalf("what waits: %v, %s", list, dawit.notices())
	}
	h := list[0].(object)
	x.expect("the payment", words(h["rule"], h["kind"], h["amount"], h["asked_by"], h["office"].(object)["name"], h["client"].(object)["name"], h["state"]), "hold_new withdrawal 3000.00 abel teller Bole Marta Of Marta waiting")
	answer := func(id any, free bool, expected string) {
		t.Helper()
		rahel.does("/monitoring/payments/"+id.(string)+"/decision", object{"version": 1, "let_go": free, "reason": "She called us"}, expected)
	}
	answer(h["id"], true, "")
	answer(h["id"], false, "payment_decided")
	if !strings.Contains(x.abel.notices(), "The payment can be done now") {
		t.Errorf("the teller: %s", x.abel.notices())
	}
	x.out(x.abel, x.savings, "3001", nil, "payment_waits") // only this amount
	x.out(x.abel, x.savings, "3000", nil, "")
	x.out(x.abel, x.savings, "3000", nil, "payment_waits") // only once
	for _, h := range rahel.items("/monitoring/payments") {
		answer(h.(object)["id"], false, "")
	}
	x.out(x.abel, x.savings, "3000", nil, "payment_refused")
	x.expect("the answers", rahel.sees("/monitoring/payments?list=decided", "state"), "refused, refused, used")

	// Without an answer the time is over, and the next try asks again.
	x.out(x.abel, x.savings, "3500", nil, "payment_waits")
	x.copy.db.Exec(t, `UPDATE monitoring.held SET held_at = held_at - interval '5 hours' WHERE state = 'waiting'`)
	x.expect("nothing waits", rahel.sees("/monitoring/payments", "amount"), "")
	x.out(x.abel, x.savings, "3500", nil, "payment_waits")
	x.expect("it waits again", rahel.sees("/monitoring/payments", "amount"), "3500.00")

	// To another client, and between the own accounts.
	x.copy.db.Exec(t, `UPDATE accounts.account SET active_on = '2026-01-01'`)
	rahel.monitors("hold_fast", object{"amount": "50000", "percent": 60, "days": 1})
	x.abel.does("/counter/transfers", object{"account_id": x.savings, "to_id": x.other, "amount": "60000", "seen": true}, "payment_waits")
	own := x.opens(x.marta, x.product, nil, "")
	x.abel.does("/counter/transfers", object{"account_id": x.savings, "to_id": own, "amount": "60000", "seen": true}, "")

	// An account that was just woken.
	card := newID()
	x.put("/clients/"+x.marta+"/papers/"+card, x.idCard("AA-7001"), "")
	x.copy.db.Exec(t, `UPDATE accounts.account SET status = 'dormant' WHERE id = $1`, x.savings)
	x.about(x.savings, "status", object{"what": "wake", "reason": "The client came", "paper_id": card, "seen": true}, "")
	x.out(x.abel, x.savings, "150", nil, "")
	rahel.monitors("hold_slept", object{"amount": "0", "days": 7})
	x.out(x.abel, x.savings, "150", nil, "payment_waits")
	x.expect("the rules", rahel.sees("/monitoring/payments", "rule"), "hold_new, hold_fast, hold_slept")

	// Money sent by name that is fetched on the same day.
	yared := x.teller(x.merkato, "yared.teller")
	id := x.remits(x.abel, "7850", object{"name": "Lulit Abera"}, "")
	reference := x.abel.read("/remittances/" + id)["reference"]
	rahel.monitors("hold_sent", object{"amount": "5000"})
	had := cashAt(yared)
	yared.does("/remittances/"+id+"/payout", paper(reference, "Lulit Abera", "AA-1"), "payment_waits")
	if cashAt(yared) != had || x.abel.read("/remittances/" + id)["state"] != "ready" {
		t.Error("the money left")
	}
	waits := rahel.items("/monitoring/payments")
	answer(waits[len(waits)-1].(object)["id"], true, "")
	yared.does("/remittances/"+id+"/payout", paper(reference, "Lulit Abera", "AA-1"), "")
	x.booksFit()
}
