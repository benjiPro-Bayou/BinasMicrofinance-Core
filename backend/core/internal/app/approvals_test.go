package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"go.yaml.in/yaml/v4"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/reach"
)

// waits sends a change that must wait, and gives the request.
func (s tester) waits(method, path string, body any) string {
	s.t.Helper()
	code, a := s.sendOnly(method, path, body, uuid.Must(uuid.NewV7()))
	if code != 202 {
		s.t.Fatalf("%s %s: %d %v, expected to wait", method, path, code, a)
	}
	return a["request_id"].(string)
}

func (s tester) says(request, answer, reason string, status int, expected string) object {
	s.t.Helper()
	code, a := s.answer(request, answer, reason)
	got, _ := a["code"].(string)
	if status == 200 {
		got, _ = a["state"].(string)
	}
	if code != status || got != expected {
		s.t.Errorf("%s: %d %v, expected %d %q", answer, code, a, status, expected)
	}
	return a
}

func (s tester) fund(name string) (path string, form object) {
	return "/funds/" + newID(), object{"version": 0, "name": name, "status": "active"}
}

func (s tester) numbers(what string) string {
	s.t.Helper()
	return fmt.Sprint(s.read("/requests/numbers")[what])
}

func (s tester) keepRequests() {
	s.t.Helper()
	if err := s.app.approvals.Keep(ctx, s.in()); err != nil {
		s.t.Fatal(err)
	}
}

// These are all the actions that nobody checks before they happen. A new one
// here is a decision, not an accident (A25.1, A25.4).
func TestWhatNeedsNoApprovalBefore(t *testing.T) {
	catalogue, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	var list []string
	for _, d := range catalogue.Rows() {
		if (d.Kind == action.Change || d.Kind == action.Money) && d.Check != action.Before {
			list = append(list, string(d.Name)+" "+string(d.Check))
		}
		// A small withdrawal, and cash that a teller counts because somebody else wrote the sheet.
		if d.Kind == action.Money && d.Check != action.Before && d.Name != "counter.withdrawal.make" && d.Name != "collections.sheet.receive" && d.Name != "field.cash.save" {
			t.Errorf("%s moves money without a second person", d.Name)
		}
	}
	slices.Sort(list)
	if want := []string{"access.emergency.agree apart", "access.emergency.ask apart", "access.review.answer apart", "access.session.end afterwards", "access.system.stop_key afterwards",
		"access.user.sign_out afterwards", "authority.report.make apart", "bulk.automatic.stop afterwards", "bulk.message.stop afterwards", "bulk.message.test apart", "cash.counter.accept apart", "cash.counter.count apart", "cash.counter.refuse apart", "collections.sheet.receive apart", "collections.sheet.save apart", "complaints.complaint.take afterwards", "counter.unchecked.read apart", "counter.withdrawal.make small", "devices.registration.block afterwards", "field.cash.save apart", "field.phone.approve apart", "field.phone.block afterwards", "field.visit.save apart", "limits.block.start afterwards",
		"limits.special.stop afterwards", "matching.source.run apart", "messages.connection.test apart", "miniapps.app.stop afterwards", "monitoring.case.note afterwards", "partners.partner.stop afterwards", "phoneloans.offer.stop afterwards", "recovery.contact.make afterwards"}; !slices.Equal(list, want) {
		t.Errorf("without a check before: %v", list)
	}
}

// Every operation of the agreement that changes something runs through
// changed: it answers "waits", or belongs to the list above or to the own
// account (A25.1).
func TestEveryChangeCanWait(t *testing.T) {
	catalogue, err := Catalogue()
	if err != nil {
		t.Fatal(err)
	}
	var agreement struct {
		Paths map[string]map[string]struct {
			Action    action.Name    `yaml:"x-action"`
			Responses map[string]any `yaml:"responses"`
		} `yaml:"paths"`
	}
	if err := yaml.Unmarshal(coreapi.Spec, &agreement); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, methods := range agreement.Paths {
		for method, o := range methods {
			d, _ := catalogue.Find(o.Action)
			_, waits := o.Responses["202"]
			if must := (d.Kind == action.Change || d.Kind == action.Money) && (d.Check == action.Before || d.Check == action.Small); must != waits {
				t.Errorf("%s %s (%s): waits %v", method, path, o.Action, waits)
			} else if must {
				n++
			}
		}
	}
	if n < 30 {
		t.Errorf("only %d changes", n)
	}
}

func TestMakerAndChecker(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	hana := *s.second

	// Nothing happens before the yes (A10.3, A25.1).
	path, form := s.fund("Donor A")
	s.header = map[string]string{"Request-Note": "Please+look%21"}
	number := uuid.Must(uuid.NewV7())
	code, first := s.sendOnly("PUT", path, form, number)
	again, same := s.sendOnly("PUT", path, form, number)
	if code != 202 || again != 202 || first["request_id"] != same["request_id"] || first["number"] == nil {
		t.Fatalf("asked twice: %d %v, %d %v", code, first, again, same)
	}
	s.header = nil
	id := first["request_id"].(string)
	if len(s.items("/funds")) != 0 {
		t.Error("the fund is there before the yes")
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.change WHERE action = 'organisation.fund.save'`); n != 0 {
		t.Errorf("%d changes are recorded before the yes", n)
	}

	// The maker sees it as the own one and cannot answer; the checker sees
	// what it would do (A25.2, A25.6).
	if s.numbers("waiting") != "1" || s.numbers("to_check") != "0" || hana.numbers("to_check") != "1" {
		t.Errorf("numbers: %v %v", s.read("/requests/numbers"), hana.read("/requests/numbers"))
	}
	if l := s.items("/requests?list=to_check"); len(l) != 0 {
		t.Errorf("the maker has it to check: %v", l)
	}
	for query, n := range map[string]int{"": 1, "&search=donor+abel": 1, "&search=nobody": 0, "&search=" + fmt.Sprint(first["number"]): 1, "&action=organisation.office.save": 0} {
		if l := hana.items("/requests?list=to_check" + query); len(l) != n {
			t.Errorf("%q finds %d", query, len(l))
		}
	}
	s.says(id, "approve", "", 409, "own_request")
	r := hana.read("/requests/" + id)
	line := r["lines"].([]any)[0].(object)
	if r["may_answer"] != true || r["note"] != "Please look!" || r["request"].(object)["maker"] != "abel desta" || !strings.Contains(string(jsonOf(t, line)), "Donor A") {
		t.Errorf("the request: %v", r)
	}
	if mine := s.read("/requests/" + id); mine["may_answer"] != false || mine["why_not"] != "own_request" || mine["may_take_back"] != true {
		t.Errorf("for the maker: %v", mine)
	}

	// A no and a send back need a reason (A25.6).
	hana.says(id, "reject", "", 422, "field_missing")
	hana.says(id, "send_back", " ", 422, "field_missing")

	// The yes, from three clicks at once, does it once, for the maker.
	var wait sync.WaitGroup
	for range 3 {
		wait.Go(func() { hana.says(id, "approve", "", 200, "approved") })
	}
	wait.Wait()
	if got := names(s.items("/funds")); got != "Donor A" {
		t.Errorf("funds: %q", got)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line l JOIN platform.change c ON c.id = l.change_id
		WHERE l.action = 'organisation.fund.save' AND l.actor_id = $1 AND c.approval_id = $2 AND l.origin = '10.0.0.7'`, s.user, id); n != 1 {
		t.Errorf("%d audit lines", n)
	}
	hana.says(id, "reject", "Too late", 409, "request_over")
	entry := s.items("/audit-trail?action=organisation.fund.save")[0].(object)
	if full := s.read("/audit-trail/" + entry["id"].(string)); full["request_id"] != id || full["approved_by"].([]any)[0] != "hana tesfaye" {
		t.Errorf("on the trail: %v", full)
	}
	if hana.items("/requests?list=done")[0].(object)["id"] != id || s.items("/requests?list=mine")[0].(object)["id"] != id {
		t.Error("the lists after the answer")
	}

	// Sent back, corrected, and looked at again (A25.8).
	path, form = s.fund("Donor B")
	id = s.waits("PUT", path, form)
	hana.says(id, "send_back", "Wrong name", 200, "sent_back")
	r = s.read("/requests/" + id)
	if r["may_correct"] != true || r["content"].(object)["name"] != "Donor B" || r["address"] != "/v1"+path {
		t.Errorf("to correct: %v", r)
	}
	if r := hana.read("/requests/" + id); r["content"] != nil {
		t.Error("the checker gets the whole form")
	}
	s.header = map[string]string{"Request-Corrects": id}
	next := s.waits("PUT", path, with(form, object{"name": "Donor C"}))
	if code, a := s.sendOnly("PUT", path, form, uuid.Must(uuid.NewV7())); code != 409 || a["code"] != "request_over" {
		t.Errorf("corrected twice: %d %v", code, a)
	}
	s.header = nil
	if r := s.read("/requests/" + id); r["request"].(object)["state"] != "corrected" || r["corrected_by"] != next {
		t.Errorf("the old request: %v", r)
	}
	if got := names(s.items("/funds")); got != "Donor A" {
		t.Errorf("a corrected request counts without a new yes: %q", got)
	}

	// Taken back by its maker only.
	if code, a := hana.sendOnly("POST", "/requests/"+next+"/take-back", nil, uuid.Must(uuid.NewV7())); code != 403 || a["code"] != "not_yours" {
		t.Errorf("taken back by another: %d %v", code, a)
	}
	if code, a := s.sendOnly("POST", "/requests/"+next+"/take-back", nil, uuid.Must(uuid.NewV7())); code != 200 {
		t.Errorf("taken back: %d %v", code, a)
	}
	hana.says(next, "approve", "", 409, "request_over")

	// What changed since is found at the yes, and the request keeps waiting (A25.7).
	path, form = s.fund("Donor D")
	one := s.waits("PUT", path, form)
	other, _ := s.fund("")
	two := s.waits("PUT", other, form)
	hana.says(one, "approve", "", 200, "approved")
	hana.says(two, "approve", "", 422, "name_used")
	if r := hana.read("/requests/" + two); r["request"].(object)["state"] != "waiting" || len(r["request"].(object)["yes"].([]any)) != 0 {
		t.Errorf("after a yes that could not be: %v", r)
	}
	hana.says(two, "reject", "There is one", 200, "rejected")

	// The database refuses what the program should never try.
	for _, sql := range []string{
		`INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, approval_id) SELECT uuidv7(), action, actor_kind, actor_id, business_date, '` + two + `' FROM platform.change LIMIT 1`,
		`INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, no_approval_reason) SELECT uuidv7(), 'access.session.end', actor_kind, actor_id, business_date, 'stop_first' FROM platform.change LIMIT 1`,
		`INSERT INTO approvals.step (request_id, what, user_id, reason) SELECT id, 'approved', maker_id, '' FROM approvals.request LIMIT 1`,
		`UPDATE approvals.request SET state = 'approved', change_id = uuidv7() WHERE id = '` + two + `'`,
		`UPDATE approvals.request SET note = 'x'`, `DELETE FROM approvals.step`, `DELETE FROM approvals.request`,
	} {
		if _, err := s.copy.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("the database accepts: %s", sql)
		}
	}

	// The report counts the same as the audit trail (A25.10).
	report := s.read("/approval-report")
	asked := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE record_type = 'approvals.request' AND action = 'approvals.request.send'`)
	all := report["all"].(object)
	if fmt.Sprint(all["asked"]) != fmt.Sprint(asked) || fmt.Sprint(all["rejected"]) != "1" || fmt.Sprint(all["taken_back"]) != "1" || fmt.Sprint(all["sent_back"]) != "1" {
		t.Errorf("report: %v, trail %d", all, asked)
	}
	if p := report["pairs"].([]any)[0].(object); p["maker"] != "abel desta" || p["checker"] != "hana tesfaye" {
		t.Errorf("pairs: %v", p)
	}
}

func TestNobodyChecksTheOwnWork(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	hana := *s.second

	// A second user name of the same person: the same phone (A25.2).
	_, code := s.newUser("abel.second", object{"phone": "0911234567", "roles": []any{s.as("Administrator")}})
	twin := s.begin("abel.second", code)
	path, form := s.fund("Donor A")
	id := s.waits("PUT", path, form)
	twin.says(id, "approve", "", 409, "own_request")
	if len(twin.items("/requests?list=to_check")) != 0 {
		t.Error("the same person has it to check")
	}

	// A right to make is none to check, and nobody outside sees it.
	_, code = s.newUser("sara.bekele", object{"roles": []any{s.as("Teller")}})
	sara := s.begin("sara.bekele", code)
	if code, _ := sara.send("GET", "/requests/"+id, nil, uuid.Nil); code != 404 {
		t.Errorf("somebody else reads it: %d", code)
	}
	sara.says(id, "approve", "", 403, "not_allowed")

	// Somebody checks for a person who is away, but not the person's own work.
	stand := newID()
	period := object{"version": 0, "away_id": hana.user, "user_id": sara.user, "starts_on": "2026-12-01", "ends_on": "2027-02-01", "reason": "Leave", "status": "active"}
	s.put("/stand-ins/"+newID(), with(period, object{"ends_on": "2027-06-01"}), "stand_in_long")
	s.put("/stand-ins/"+newID(), with(period, object{"user_id": hana.user}), "same_person")
	hana.put("/stand-ins/"+stand, period, "")
	if list := s.items("/stand-ins"); len(list) != 1 || list[0].(object)["counts"] != true {
		t.Errorf("stand-ins: %v", list)
	}
	own, form2 := s.fund("Donor B")
	ofHana := hana.waits("PUT", own, form2)
	sara.says(ofHana, "approve", "", 403, "not_allowed")
	if len(sara.items("/requests?list=to_check")) != 1 {
		t.Errorf("to check for hana: %v", sara.items("/requests?list=to_check"))
	}
	sara.says(id, "approve", "", 200, "approved")
	if h := s.read("/requests/" + id)["history"].([]any); h[len(h)-1].(object)["by"] != "sara bekele" || h[len(h)-1].(object)["for"] != "hana tesfaye" {
		t.Errorf("history: %v", h)
	}
	s.moveBusinessDate("2027-02-02")
	s.says(ofHana, "approve", "", 200, "approved")

	// A change about the checker is not for that checker.
	about := s.waits("POST", "/users/"+hana.user.String()+"/reset", object{"checked": "call"})
	hana.says(about, "approve", "", 409, "about_you")

	// A maker who lost the right meanwhile.
	s.cells("", [3]string{"Teller", "organisation.employee.save", "make"})
	id = sara.waits("PUT", "/employees/"+newID(), object{"version": 0, "first_name": "Kidist", "last_name": "Alemu", "office_id": s.top(), "loan_officer": false,
		"joined_on": "2020-01-01", "status": "active"})
	s.cells("", [3]string{"Teller", "organisation.employee.save", ""})
	hana.says(id, "approve", "", 409, "maker_lost_right")

	// The code for a new user goes out only after the yes.
	user := newID()
	code2, a := s.sendOnly("PUT", "/users/"+user, object{"version": 0, "username": "dawit.lemma", "first_name": "Dawit", "last_name": "Lemma", "phone": nextPhone(),
		"office_id": s.top(), "needs_app": false, "starts_on": "2020-01-01", "status": "active"}, uuid.Must(uuid.NewV7()))
	if code2 != 202 || a["test_code"] != nil {
		t.Fatalf("a new user: %d %v", code2, a)
	}
	if got := hana.says(a["request_id"].(string), "approve", "", 200, "approved"); got["code_sent"] != true || len(got["test_code"].(string)) != 8 {
		t.Errorf("the first code: %v", got)
	}
}

func TestRulesForCheckers(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	hana := *s.second
	east := s.office("District East", "DE", "District", s.top())
	bole := s.office("Bole", "BL", "Branch", east)
	megenagna := s.office("Megenagna", "MG", "Branch", east)
	meron := s.third("meron.kassa")

	who := func(list ...object) []object { return []object{{"from_amount": "0", "who": list}} }
	rule := object{"version": 0, "action": "organisation.employee.save", "office_id": bole, "steps": who(object{"kind": "right"}, object{"kind": "user", "id": meron.user}),
		"then_higher": true, "reason": "New people twice", "status": "active"}
	s.put("/approval-rules/"+newID(), with(rule, object{"steps": []object{}}), "field_wrong")
	s.put("/approval-rules/"+newID(), with(rule, object{"steps": []object{{"from_amount": "0", "who": []object{}}}}), "field_wrong")
	s.put("/approval-rules/"+newID(), with(rule, object{"steps": []object{{"from_amount": "10", "who": []object{{"kind": "right"}}}}}), "first_from_zero")
	s.put("/approval-rules/"+newID(), with(rule, object{"action": "access.session.end"}), "rule_not_here")
	s.put("/approval-rules/"+newID(), with(rule, object{"action": "approvals.request.send"}), "rule_not_here")
	person := func(office string) string {
		return s.waits("PUT", "/employees/"+newID(), object{"version": 0, "first_name": "Kidist", "last_name": "Alemu", "office_id": office, "loan_officer": false,
			"joined_on": "2020-01-01", "status": "active"})
	}
	before := person(bole)

	// The rule waits for a checker itself, and counts from its time (A25.3).
	ruleID := newID()
	waiting := s.waits("PUT", "/approval-rules/"+ruleID, with(rule, object{"starts_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)}))
	if len(s.read("/approval-rules")["rules"].([]any)) != 0 {
		t.Error("the rule is there before the yes")
	}
	hana.says(waiting, "approve", "", 200, "approved")
	early := person(bole)
	s.copy.db.Exec(t, `UPDATE approvals.rule SET starts_at = clock_timestamp()`)
	two, elsewhere := person(bole), person(megenagna)
	for _, id := range []string{before, early, elsewhere} {
		hana.says(id, "approve", "", 200, "approved")
	}
	// Two people: anybody with the right and meron, in any order.
	hana.says(two, "approve", "", 200, "waiting")
	hana.says(two, "reject", "Changed my mind", 409, "answered_already")
	if r := meron.read("/requests/" + two); len(r["who"].([]any)) != 2 || r["who"].([]any)[1] != "meron kassa" || r["may_answer"] != true {
		t.Errorf("for two people: %v", r)
	}
	meron.says(two, "approve", "", 200, "approved")
	two = person(bole)
	meron.says(two, "approve", "", 200, "waiting")
	// A yes of somebody who lost the right since does not count any more.
	other := s.third("almaz.tadesse")
	s.copy.db.Exec(t, `UPDATE access.user_account SET status = 'disabled' WHERE id = $1`, meron.user)
	other.says(two, "approve", "", 200, "waiting")

	// Amounts: straight into the module, because no action moves money yet.
	s.copy.db.Exec(t, `UPDATE approvals.rule SET action = 'organisation.fund.save', steps = '[{"from_amount": "0", "who": [{"kind": "right"}]},
		{"from_amount": "1000.00", "who": [{"kind": "right"}, {"kind": "higher"}]}]'`)
	keys, err := s.in().Keys(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for amount, want := range map[string]int{"999.99": 1, "1000.00": 2} {
		var sent coreapi.Waits
		if err := pgx.BeginFunc(ctx, s.in().Pool, func(tx pgx.Tx) error {
			q := change.Request{Number: uuid.Must(uuid.NewV7()), Action: "organisation.fund.save", Kind: action.Change, Actor: change.Actor{Kind: change.User, ID: s.user}, Content: []byte("PUT /x\n{}")}
			date, _ := day.Parse("2026-12-24")
			c, err := change.Direct(ctx, tx, "approvals.request.send", q.Actor, date, change.ApprovalStep)
			if err != nil {
				return err
			}
			sent, err = s.app.approvals.Send(reach.Without(ctx), tx, keys, c, q, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
				c.Moves(decimal.RequireFromString(amount))
				return audit.Changed(ctx, tx, c, audit.Line{Record: "organisation.fund", ID: uuid.New(), Office: uuid.MustParse(bole), New: object{"name": "x"}})
			})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if r := s.read("/requests/" + sent.RequestId.String()); len(r["who"].([]any)) != want {
			t.Errorf("%s: %v", amount, r["who"])
		}
	}
}

func TestWaitingTooLong(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	hana := *s.second
	path, form := s.fund("Donor A")
	id := s.waits("PUT", path, form)
	past := func(field string) {
		s.copy.db.Exec(t, `UPDATE approvals.request SET `+field+` = clock_timestamp() - interval '1 second' WHERE id = $1`, id)
		s.keepRequests()
		s.keepRequests()
	}
	past("remind_at")
	if n := hana.notices(); !strings.HasPrefix(n, "A request waits for you") || strings.Count(n, "waits") != 1 {
		t.Errorf("reminded: %q", n)
	}
	past("raise_at")
	if n := hana.notices(); strings.Count(n, "A request needs you") != 1 {
		t.Errorf("raised: %q", n)
	}
	past("ends_at")
	if r := s.read("/requests/" + id); r["request"].(object)["state"] != "ended" || len(r["history"].([]any)) != 4 {
		t.Errorf("at the end: %v", r)
	}
	if n := s.notices(); !strings.HasPrefix(n, "Your request ended") {
		t.Errorf("the maker hears: %q", n)
	}
	hana.says(id, "approve", "", 409, "request_over")
	if len(s.items("/funds")) != 0 {
		t.Error("it was done without an answer")
	}

	// The end is on the third working day, without Saturday and Sunday.
	path, form = s.fund("Donor B")
	r := s.read("/requests/" + s.waits("PUT", path, form))
	ends, _ := time.Parse(time.RFC3339, r["ends_at"].(string))
	if days := time.Until(ends).Hours() / 24; days < 3 || days > 9 {
		t.Errorf("ends in %d days", int(days))
	}
	times := s.read("/approval-times")
	s.put("/approval-times", object{"version": 0, "times": with(times["times"].(object), object{"higher_minutes": 30})}, "times_order")
	s.put("/approval-times", object{"version": 0, "times": with(times["times"].(object), object{"stop_minutes": 30})}, "")
}

// What is dangerous stops at once and is checked afterwards (A25.12 for the
// stops that exist so far).
func TestStopFirst(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	hana := *s.second
	_, code := s.newUser("sara.bekele", object{"roles": []any{s.as("Teller")}})
	sara := s.begin("sara.bekele", code)
	out := func() string {
		t.Helper()
		if code, a := s.sendOnly("POST", "/users/"+sara.user.String()+"/sign-out", nil, uuid.Must(uuid.NewV7())); code != 200 {
			t.Fatalf("sign out: %d %v", code, a)
		}
		sara.ask("GET", "/me", nil, "not_signed_in")
		l := hana.items("/requests?list=to_check")
		return l[len(l)-1].(object)["id"].(string)
	}
	id := out()
	if r := hana.read("/requests/" + id)["request"].(object); r["afterwards"] != true || r["state"] != "waiting" || r["name"] != "sara bekele" {
		t.Errorf("to check afterwards: %v", r)
	}
	s.says(id, "approve", "", 409, "own_request")
	hana.says(id, "send_back", "?", 409, "done_already")
	if code, _ := s.sendOnly("POST", "/requests/"+id+"/take-back", nil, uuid.Must(uuid.NewV7())); code != 409 {
		t.Error("what was done cannot be taken back")
	}
	hana.says(id, "approve", "", 200, "approved")
	id = out()
	s.copy.db.Exec(t, `UPDATE approvals.request SET raise_at = clock_timestamp() WHERE id = $1`, id)
	s.keepRequests()
	s.keepRequests()
	if n := hana.notices(); strings.Count(n, "Nobody checked a stop") != 1 {
		t.Errorf("the alert: %q", n)
	}
	hana.says(id, "reject", "No reason to", 200, "rejected")
}

func TestNobodyLeftToCheck(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	s.copy.db.Exec(t, `UPDATE access.user_account SET status = 'disabled' WHERE id = $1`, s.second.user)
	path, form := s.fund("Donor A")
	if code, a := s.sendOnly("PUT", path, form, uuid.Must(uuid.NewV7())); code != 409 || a["code"] != "nobody_checks" {
		t.Errorf("%d %v", code, a)
	}
}

func TestTheme(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	b := s.browser() // everybody sees it, also before the sign in
	if a := b.read("/theme"); a["version"] != number(0) || a["name"] != "Sample Microfinance" || a["logo"] != nil {
		t.Errorf("at the start: %v", a)
	}
	picture := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
	s.put("/theme", object{"version": 0, "color": "#1A7F37", "logo": strings.Replace(picture, "png", "jpeg", 1)}, "picture_wrong")
	s.put("/theme", object{"version": 0, "color": "red"}, "field_wrong")
	id := s.waits("PUT", "/theme", object{"version": 0, "color": "#1A7F37", "logo": picture})
	if a := b.read("/theme"); a["version"] != number(0) {
		t.Errorf("before the yes: %v", a)
	}
	if r := s.second.read("/requests/" + id); r["content"].(object)["logo"] != picture {
		t.Error("the checker does not see the picture")
	}
	s.second.says(id, "approve", "", 200, "approved")
	if a := b.read("/theme"); a["color"] != "#1a7f37" || a["logo"] != picture {
		t.Errorf("after the yes: %v", a)
	}
	var kept string
	if err := s.copy.db.App.QueryRow(ctx, `SELECT new_values::text FROM platform.audit_line WHERE record_type = 'organisation.theme'`).Scan(&kept); err != nil || strings.Contains(kept, "base64") || !json.Valid([]byte(kept)) {
		t.Errorf("on the trail: %s %v", kept, err)
	}
}

// Who decides reads names, not keys.
func TestRequestShowsNames(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	user, _ := s.newUser("liya.bekele", object{})
	for _, c := range []struct {
		path string
		body object
		name string
	}{
		{"/users/" + user + "/roles", object{"version": 1, "roles": []any{s.as("Administrator")}}, "Administrator"},
		{"/users/" + newID(), object{"version": 0, "username": "sami.tola", "first_name": "Sami", "last_name": "Tola", "email": "sami@binas.test", "phone": nextPhone(),
			"office_id": s.top(), "needs_app": false, "starts_on": "2020-01-01", "status": "active"}, s.read("/offices/" + s.top())["name"].(string)},
		{"/users/" + user + "/phone", object{"version": 1, "phone": "0911223344"}, "3344"},
	} {
		if values := s.say(s.waits("PUT", c.path, c.body)); !strings.Contains(values, c.name) || strings.Contains(values, s.top()) {
			t.Errorf("%q is missing, or a key is shown: %s", c.name, values)
		}
	}
}

// say gives the values in a request as text.
func (s tester) say(id string) string {
	var values []any
	for _, l := range s.read("/requests/" + id)["lines"].([]any) {
		values = append(values, l.(object)["values"])
	}
	b, _ := json.Marshal(values)
	return string(b)
}
