package app

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func (s tester) role(name string) object {
	s.t.Helper()
	for _, r := range s.read("/role-matrix")["roles"].([]any) {
		if r := r.(object); r["name"] == name {
			return r
		}
	}
	s.t.Fatalf("no role %s", name)
	return nil
}

// as is one line of the roles of a user.
func (s tester) as(name string, more ...object) object {
	line := object{"role_id": s.role(name)["id"], "starts_on": "2020-01-01"}
	for _, m := range more {
		line = with(line, m)
	}
	return line
}

// cells changes the matrix: role, action, level; no level takes the right away.
func (s tester) cells(expected string, list ...[3]string) object {
	s.t.Helper()
	matrix := s.read("/role-matrix")
	var cells []object
	for _, c := range list {
		cell := object{"role_id": s.role(c[0])["id"], "action": c[1]}
		if c[2] != "" {
			cell["level"] = c[2]
		}
		cells = append(cells, cell)
	}
	return s.put("/role-matrix", object{"version": matrix["version"], "cells": cells}, expected)
}

func (s tester) refused(path, expected string) {
	s.t.Helper()
	if code, a := s.send("GET", path, nil, uuid.Nil); code != 403 || a["code"] != expected {
		s.t.Errorf("%s: %d %v, expected %s", path, code, a, expected)
	}
}

var roleForm = object{"version": 0, "name": "Office helper", "description": "", "offices": "below", "working_hours": false, "known_network": false,
	"needs_app": false, "exports": false, "status": "active"}

func TestRoles(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	east := s.office("District East", "DE", "District", s.top())
	west := s.office("District West", "DW", "District", s.top())
	bole := s.office("Bole", "BL", "Branch", east)

	// A new role starts with nothing and works without a new release.
	helper := newID()
	s.put("/roles/"+helper, roleForm, "")
	if r := s.role("Office helper"); len(r["rights"].([]any)) != 0 {
		t.Errorf("a new role has rights: %v", r)
	}
	id, code := s.newUser("sara.bekele", object{"office_id": east, "roles": []any{s.as("Office helper")}})
	sara := s.begin("sara.bekele", code)
	sara.refused("/offices", "not_allowed")
	s.cells("", [3]string{"Office helper", "organisation.office.save", "make"}, [3]string{"Office helper", "organisation.employee.save", "make"},
		[3]string{"Office helper", "organisation.office.move", "make"})

	// The next click counts, without a new sign in. A change brings its views.
	if got := names(sara.items("/offices")); got != "Bole, District East" {
		t.Errorf("offices in reach: %q", got)
	}
	sara.read("/levels")
	sara.read("/offices/" + bole)
	sara.refused("/offices/"+west, "outside_office")
	sara.refused("/users", "not_allowed")
	if me := sara.read("/me"); me["rights"].(object)["organisation.office.save"] != "make" || me["rights"].(object)["organisation.level.view"] != "see" ||
		me["administrator"] != false || me["roles"].([]any)[0] != "Office helper" {
		t.Errorf("me: %v", me)
	}

	// Only in the own offices: new, changed, moved in and moved out.
	office := func(id, parent string) object {
		return object{"version": 0, "name": "New " + id[30:], "external_id": strings.ToUpper(id[30:]), "level_id": s.level("Branch"), "country_code": "ET",
			"opened_on": "2020-01-01", "parent_id": parent, "details": object{}}
	}
	n := newID()
	sara.put("/offices/"+n, office(n, east), "")
	n = newID()
	sara.put("/offices/"+n, office(n, west), "outside_office")
	sara.put("/offices/"+bole+"/move", object{"version": 1, "parent_id": west, "from": "2027-01-15"}, "outside_office")
	person := object{"version": 0, "first_name": "Kidist", "last_name": "Alemu", "office_id": west, "loan_officer": false, "joined_on": "2020-01-01", "status": "active"}
	kidist := newID()
	sara.put("/employees/"+kidist, person, "outside_office")
	s.put("/employees/"+kidist, person, "")
	sara.put("/employees/"+kidist, with(person, object{"version": 1, "office_id": bole}), "outside_office")
	if len(sara.items("/employees")) != 0 {
		t.Error("staff of another district is shown")
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'refused' AND actor_id = $1 AND action = 'access.user.view'`, id); n != 1 {
		t.Errorf("%d refused tries are noted", n)
	}

	// From make to see: the next click is refused.
	s.cells("", [3]string{"Office helper", "organisation.office.save", "see"})
	n = newID()
	sara.put("/offices/"+n, office(n, east), "not_allowed")
	sara.read("/offices")

	// Working hours, network and the last day.
	r := s.role("Office helper")
	form := with(roleForm, object{"version": r["version"]})
	s.put("/roles/"+helper, with(form, object{"known_network": true}), "networks_missing")
	rules := s.read("/security-settings")
	now := time.Now().In(time.FixedZone("", 3*3600))
	change := func(more object) object {
		rules = s.read("/security-settings")
		return object{"version": rules["version"], "rules": with(rules["rules"].(object), more)}
	}
	s.put("/security-settings", change(object{"work_from": "19:00", "work_until": "07:00"}), "hours_wrong")
	s.put("/security-settings", change(object{"networks_for": "roles", "networks": []object{{"name": "Head office", "range": "10.0.0.0/24"}}}), "")
	s.put("/roles/"+helper, with(form, object{"known_network": true}), "")
	sara.read("/offices")
	s.put("/security-settings", change(object{"networks": []object{}}), "networks_used")
	s.copy.db.Exec(t, `UPDATE access.security_setting SET rules = jsonb_set(rules, '{networks,0,range}', '"192.168.0.0/16"')`)
	time.Sleep(5100 * time.Millisecond)
	sara.refused("/offices", "network_not_allowed")
	sara.read("/me") // the own account stays open
	s.read("/offices")
	r = s.role("Office helper")
	s.put("/roles/"+helper, with(form, object{"version": r["version"], "known_network": false, "working_hours": true}), "")
	// A time that is not now, on both sides of midnight.
	from, until := now.Add(-3*time.Hour).Format("15:04"), now.Add(-2*time.Hour).Format("15:04")
	if from > until {
		from, until = "00:00", "00:01"
	}
	s.copy.db.Exec(t, `UPDATE access.security_setting SET rules = rules || jsonb_build_object('work_from', $1::text, 'work_until', $2::text)`, from, until)
	time.Sleep(5100 * time.Millisecond)
	sara.refused("/offices", "outside_hours")
	r = s.role("Office helper")
	s.put("/roles/"+helper, with(form, object{"version": r["version"]}), "")
	sara.read("/offices")
	version := func(id string) any { return s.read("/users/" + id)["version"] }
	s.put("/users/"+id+"/roles", object{"version": version(id), "roles": []any{s.as("Office helper", object{"ends_on": "2020-12-31"})}}, "date_past")
	s.put("/users/"+id+"/roles", object{"version": version(id), "roles": []any{s.as("Office helper"), s.as("Office helper", object{"ends_on": "2030-12-31"})}}, "role_twice")
	s.put("/users/"+id+"/roles", object{"version": version(id), "roles": []any{s.as("Office helper", object{"ends_on": "2030-12-31"})}}, "")
	s.copy.db.Exec(t, `UPDATE access.user_role SET ends_on = '2025-12-31' WHERE user_id = $1`, id)
	sara.refused("/offices", "not_allowed")

	// A role in another office than the own.
	s.put("/users/"+id+"/roles", object{"version": version(id), "roles": []any{s.as("Office helper", object{"office_id": west})}}, "")
	if got := names(sara.items("/offices")); got != "District West" {
		t.Errorf("offices of the assignment: %q", got)
	}

	// A member of staff who leaves takes the user along.
	s.put("/users/"+id, with(object{"version": version(id), "username": "sara.bekele", "first_name": "Sara", "last_name": "Bekele", "office_id": east,
		"needs_app": false, "starts_on": "2020-01-01", "status": "active", "employee_id": kidist}, nil), "")
	s.put("/employees/"+kidist, with(person, object{"version": 1, "status": "inactive"}), "")
	sara.ask("GET", "/me", nil, "not_signed_in")
	if u := s.read("/users/" + id); u["state"] != "disabled" {
		t.Errorf("the user of somebody who left: %v", u)
	}
}

func (s tester) post403(path string, body object, expected string) {
	s.t.Helper()
	if code, a := s.post(path, body); code != 403 || a["code"] != expected {
		s.t.Errorf("%s: %d %v", path, code, a)
	}
}

func TestNobodyGivesMoreThanTheyHave(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	east := s.office("District East", "DE", "District", s.top())
	west := s.office("District West", "DW", "District", s.top())
	s.put("/roles/"+newID(), with(roleForm, object{"name": "People", "offices": "below"}), "")
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Rights", "offices": "all"}), "")
	s.cells("", [3]string{"People", "access.user.save", "make"}, [3]string{"People", "access.user.give_roles", "make"}, [3]string{"People", "access.user.reset_password", "make"},
		[3]string{"People", "access.user.change_phone", "make"}, [3]string{"People", "organisation.holiday.save", "see"},
		[3]string{"Rights", "access.matrix.save", "make"}, [3]string{"Rights", "access.role.save", "make"})
	id, code := s.newUser("sara.bekele", object{"office_id": east, "roles": []any{s.as("People")}})
	sara := s.begin("sara.bekele", code)
	_, code = s.newUser("rahel.girma", object{"roles": []any{s.as("Rights")}})
	rahel := s.begin("rahel.girma", code)
	other, _ := s.newUser("dawit.lemma", object{"office_id": east})
	far, _ := s.newUser("robel.haile", object{"office_id": west})

	give := func(who tester, id string, expected string, lines ...any) {
		t.Helper()
		who.put("/users/"+id+"/roles", object{"version": s.read("/users/" + id)["version"], "roles": lines}, expected)
	}
	give(sara, other, "right_not_yours", s.as("Administrator"))
	give(sara, other, "right_not_yours", s.as("Teller")) // organisation.office only as a view that comes along
	give(sara, other, "right_not_yours", s.as("People", object{"office_id": west}))
	give(sara, other, "", s.as("People"))
	give(sara, far, "outside_office", s.as("People"))
	give(sara, id, "own_access", s.as("People"))
	give(s, s.user.String(), "own_access", s.as("Teller"))

	// Rights: not more than the own, but the first use of a new action.
	rahel.cells("right_not_yours", [3]string{"People", "organisation.fund.save", "make"})
	rahel.cells("right_not_yours", [3]string{"Rights", "access.user.give_roles", "both"})
	rahel.cells("", [3]string{"People", "access.role.save", "make"})
	rahel.cells("", [3]string{"People", "organisation.holiday.save", ""})
	s.copy.db.Exec(t, `DELETE FROM access.role_right WHERE action = 'organisation.fund.save'`) // as if a release brought it now
	for _, a := range s.read("/role-matrix")["actions"].([]any) {
		if a := a.(object); (a["action"] == "organisation.fund.save") == a["given"].(bool) {
			t.Errorf("given: %v", a)
		}
	}
	rahel.cells("", [3]string{"People", "organisation.fund.save", "make"})
	teller := s.role("Auditor")
	wider := with(roleForm, object{"version": teller["version"], "name": "Auditor", "offices": "below"})
	rahel.put("/roles/"+teller["id"].(string), wider, "right_not_yours")
	rahel.put("/roles/"+newID(), with(roleForm, object{"name": "Copy", "copy_of": teller["id"]}), "right_not_yours")
	rahel.put("/roles/"+newID(), with(roleForm, object{"name": "Copy", "exports": true}), "right_not_yours")
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Copy", "copy_of": teller["id"]}), "")
	if a, b := s.role("Copy")["rights"].([]any), teller["rights"].([]any); len(a) != len(b) || len(a) == 0 {
		t.Errorf("a copy has %d rights of %d", len(a), len(b))
	}
	s.put("/roles/"+newID(), with(roleForm, object{"name": "copy"}), "name_taken")

	// Whoever may give a new password to somebody stronger would get their rights.
	boss, _ := s.newUser("almaz.boss", object{"office_id": east, "roles": []any{s.as("Administrator")}})
	sara.put("/users/"+boss+"/phone", object{"version": 2, "phone": "0922334455"}, "stronger_user")
	sara.post403("/users/"+boss+"/reset", object{"checked": "call"}, "stronger_user")
	if _, a := sara.post("/users/"+other+"/reset", object{"checked": "call"}); a["sent"] != true {
		t.Errorf("reset of an equal: %v", a)
	}
	// Two administrators stay, whatever way the rights go.
	s.cells("last_administrators", [3]string{"Administrator", "access.matrix.save", "see"})
	admin := s.role("Administrator")
	s.put("/roles/"+admin["id"].(string), with(roleForm, object{"version": admin["version"], "name": "Administrator", "exports": true, "offices": "all", "status": "disabled"}), "last_administrators")

	// The database itself keeps the history.
	for _, sql := range []string{`UPDATE access.matrix_version SET number = 99 WHERE number = 1`, `DELETE FROM access.matrix_version`, `DELETE FROM access.role`,
		`UPDATE access.user_role SET role_id = role_id`} {
		if _, err := s.copy.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("allowed: %s", sql)
		}
	}
}

func TestVersionsAndConflicts(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	first := s.read("/role-matrix")["version"]
	s.cells("", [3]string{"Teller", "organisation.fund.save", "make"}, [3]string{"Teller", "organisation.office.save", ""})
	s.cells("nothing_changed", [3]string{"Teller", "organisation.fund.save", "make"})
	s.cells("level_wrong", [3]string{"Teller", "messages.delivery.view", "make"})
	s.cells("action_unknown", [3]string{"Teller", "access.own.view", "see"})
	teller := s.role("Teller")
	s.put("/role-matrix", object{"version": first, "cells": []object{{"role_id": teller["id"], "action": "organisation.fund.save"}}}, "changed_meanwhile")
	list := s.items("/role-matrix/versions")
	changes := list[0].(object)["changes"].([]any)
	if len(changes) != 2 || changes[0].(object)["what"] != "Add or change a money source" || changes[0].(object)["new"] != "Make" || changes[0].(object)["old"] != "None" ||
		list[0].(object)["made_by"] != "abel desta" {
		t.Errorf("the newest version: %v", list[0])
	}
	number := func(v any) string { return strings.TrimSuffix(string(jsonOf(t, v)), ".0") }
	if code, a := s.post("/role-matrix/versions/"+number(first)+"/use", object{"version": s.read("/role-matrix")["version"]}); code != 200 {
		t.Fatalf("use an older version: %v", a)
	}
	if a, b := string(jsonOf(t, s.role("Teller")["rights"])), `organisation.fund.save`; strings.Contains(a, b) {
		t.Errorf("rights after the older version: %s", a)
	}

	// Two rights that do not fit: first a warning, then never.
	id := newID()
	rule := object{"version": 0, "first_action": "organisation.fund.save", "first_level": "make", "second_action": "organisation.payment_type.save", "second_level": "make",
		"refuse": false, "why": "One person should not do both", "status": "active"}
	s.put("/conflicts/"+id, with(rule, object{"second_action": "organisation.fund.save"}), "same_right")
	s.put("/conflicts/"+id, rule, "")
	if w := s.cells("", [3]string{"Teller", "organisation.fund.save", "make"})["warnings"].([]any); len(w) != 0 {
		t.Errorf("a warning too early: %v", w)
	}
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Second"}), "")
	s.cells("", [3]string{"Second", "organisation.payment_type.save", "both"})
	dawit, _ := s.newUser("dawit.lemma", nil)
	both := object{"version": 1, "roles": []any{s.as("Teller"), s.as("Second")}}
	a := s.put("/users/"+dawit+"/roles", both, "")
	if w := a["warnings"].([]any); len(w) != 1 || w[0].(object)["who"] != "dawit lemma" {
		t.Errorf("warnings: %v", a)
	}
	found := false
	for _, who := range s.items("/conflicts")[0].(object)["who"].([]any) {
		found = found || who.(object)["name"] == "dawit lemma"
	}
	if !found {
		t.Error("the list does not say who has both")
	}
	s.put("/users/"+dawit+"/roles", object{"version": 2, "roles": []any{}}, "")
	s.put("/conflicts/"+id, with(rule, object{"version": 1, "refuse": true}), "")
	s.put("/users/"+dawit+"/roles", with(both, object{"version": 3}), "rights_conflict")
	s.cells("rights_conflict", [3]string{"Teller", "organisation.payment_type.save", "make"})
}

func TestAccessReview(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	east := s.office("District East", "DE", "District", s.top())
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Reviewer"}), "")
	s.cells("", [3]string{"Reviewer", "access.review.answer", "make"})
	id, code := s.newUser("sara.bekele", object{"office_id": east, "roles": []any{s.as("Reviewer")}})
	sara := s.begin("sara.bekele", code)
	dawit, _ := s.newUser("dawit.lemma", object{"office_id": east, "roles": []any{s.as("Teller"), s.as("Auditor")}})
	robel, _ := s.newUser("robel.haile", object{"office_id": east, "roles": []any{s.as("Teller")}})

	in, _ := s.app.institutions.ByCode(s.copy.config.Code)
	keep := func() {
		t.Helper()
		if err := s.app.access.KeepReviews(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	keep()
	other := signedIn(t, "2026-12-24") // a person can start one too
	if code, a := other.post("/access-review", nil); code != 200 || other.read("/access-review")["open"] != true {
		t.Errorf("started by hand: %d %v", code, a)
	}
	if v := s.read("/access-review"); v["open"] != false || v["every_months"] != number(3) {
		t.Errorf("before the first: %v", v)
	}
	s.copy.db.Exec(t, `ALTER TABLE access.matrix_version DISABLE TRIGGER USER; UPDATE access.matrix_version SET made_at = made_at - interval '4 months'`)
	keep()
	keep()
	if v := s.read("/access-review"); v["open"] != true || v["users"] != number(5) || v["answered"] != number(0) {
		t.Errorf("the review: %v", v)
	}
	if !strings.Contains(sara.notices(), "Confirm the roles of your people") {
		t.Errorf("notices of the reviewer: %s", sara.notices())
	}
	if code, a := s.post("/access-review", nil); code != 409 || a["code"] != "review_open" {
		t.Errorf("two reviews: %d %v", code, a)
	}
	list := sara.items("/access-review/users")
	if len(list) != 3 {
		t.Fatalf("users of the district: %v", list)
	}
	for _, u := range list {
		if u := u.(object); u["username"] == "dawit.lemma" && len(u["findings"].([]any)) != 2 || u["username"] == "sara.bekele" && u["own"] != true {
			t.Errorf("a user in the review: %v", u)
		}
	}
	sara.put("/access-review/users/"+id, object{"take": []any{}}, "own_access")
	sara.put("/access-review/users/"+s.user.String(), object{"take": []any{}}, "outside_office")
	sara.put("/access-review/users/"+dawit, object{"take": []any{s.role("Auditor")["id"]}, "note": "Only the counter"}, "")
	sara.put("/access-review/users/"+dawit, object{"take": []any{}}, "answered_already")
	if r := s.read("/users/" + dawit)["roles"].([]any); len(r) != 1 || r[0].(object)["role"].(object)["name"] != "Teller" {
		t.Errorf("roles after the answer: %v", r)
	}
	if v := sara.read("/access-review"); v["users"] != number(3) || v["answered"] != number(1) || v["taken"] != number(1) {
		t.Errorf("numbers: %v", v)
	}

	// After the last day the others end, but one administrator alone stays.
	s.copy.db.Exec(t, `UPDATE access.review SET starts_on = starts_on - 40, answers_until = answers_until - 40`)
	sara.put("/access-review/users/"+robel, object{"take": []any{}}, "review_closed")
	keep()
	if r := s.read("/users/" + robel)["roles"].([]any); len(r) != 0 {
		t.Errorf("roles without an answer: %v", r)
	}
	sara.refused("/access-review", "not_allowed")
	if v := s.read("/access-review"); v["open"] != false || v["answered"] != number(5) {
		t.Errorf("after the review: %v", v)
	}
	s.read("/users")
}

func TestEmergencyAccess(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	id, code := s.newUser("sara.bekele", object{"roles": []any{s.as("Teller")}})
	sara := s.begin("sara.bekele", code)
	admin := func(name string) tester {
		_, code := s.newUser(name, object{"roles": []any{s.as("Administrator")}})
		return s.begin(name, code)
	}
	hana, meron := *s.second, admin("meron.kassa")
	e := newID()
	ask := object{"user_id": id, "action": "organisation.fund.save", "hours": 2, "why": "The fund list is wrong at day end"}
	s.put("/emergency-access/"+e, with(ask, object{"action": "access.user.give_roles"}), "action_not_here")
	s.put("/emergency-access/"+e, with(ask, object{"hours": 13}), "field_wrong")
	s.put("/emergency-access/"+e, ask, "")
	fund := func(expected string) {
		t.Helper()
		sara.put("/funds/"+newID(), object{"version": 0, "name": "F " + newID()[24:], "status": "active"}, expected)
	}
	fund("not_allowed")
	answer := func(who tester, expected string, code int) {
		t.Helper()
		if got, a := who.post("/emergency-access/"+e+"/answer", object{"agree": true}); got != code || expected != "" && a["code"] != expected {
			t.Errorf("answer: %d %v", got, a)
		}
	}
	answer(s, "own_access", 409)
	answer(hana, "", 200)
	fund("not_allowed")
	answer(hana, "answered_already", 409)
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE access.emergency SET starts_at = now(), ends_at = now() + interval '1 hour'`); err == nil {
		t.Error("the database starts it with one yes")
	}
	answer(meron, "", 200)
	fund("")
	if l := s.items("/emergency-access")[0].(object); l["state"] != "active" || l["changes"] != number(1) || len(l["agreed_by"].([]any)) != 2 {
		t.Errorf("while it runs: %v", l)
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE access.emergency SET ends_at = ends_at + interval '1 minute'`); err == nil {
		t.Error("the database makes it longer")
	}
	s.copy.db.Exec(t, `ALTER TABLE access.emergency DISABLE TRIGGER USER;
		UPDATE access.emergency SET starts_at = starts_at - interval '3 hours', ends_at = ends_at - interval '3 hours'`)
	fund("not_allowed")
	if l := s.items("/emergency-access")[0].(object); l["state"] != "over" {
		t.Errorf("at the end: %v", l)
	}
	if code, a := s.post("/emergency-access/"+e+"/end", nil); code != 409 || a["code"] != "emergency_over" {
		t.Errorf("end it twice: %d %v", code, a)
	}
	e = newID()
	s.put("/emergency-access/"+e, ask, "")
	if code, a := s.post("/emergency-access/"+e+"/end", nil); code != 200 {
		t.Errorf("take it back: %d %v", code, a)
	}
	answer(hana, "answered_already", 409)
}

func TestAuditTrail(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	fund := newID()
	s.put("/funds/"+fund, object{"version": 0, "name": "=cmd|' /C calc'!A0", "status": "active"}, "")
	s.put("/funds/"+fund, object{"version": 1, "name": "Own money", "status": "active"}, "")
	list := s.items("/audit-trail?record=organisation.fund&record_id=" + fund)
	if len(list) != 2 {
		t.Fatalf("lines of the fund: %v", list)
	}
	line := list[0].(object)
	if line["name"] != "Own money" || line["by"] != "abel desta" || line["action_text"] != "Add or change a money source" || line["kind"] != "change" {
		t.Errorf("a line: %v", line)
	}
	full := s.read("/audit-trail/" + line["id"].(string))
	if got := string(jsonOf(t, full["values"])); !strings.Contains(got, `{"field":"name","new":"Own money","old":"=cmd|' /C calc'!A0"}`) {
		t.Errorf("values: %s", got)
	}
	s.put("/users/"+newID(), object{"version": 0, "username": "sara.bekele", "first_name": "Sara", "last_name": "Bekele", "phone": "0911234567", "office_id": east,
		"needs_app": false, "starts_on": "2020-01-01", "status": "active"}, "")
	user := s.items("/audit-trail?record=access.user_account&below=" + east)
	if len(user) != 1 {
		t.Fatalf("lines of the district: %v", user)
	}
	if got := string(jsonOf(t, s.read("/audit-trail/"+user[0].(object)["id"].(string)))); strings.Contains(got, "sealed") || strings.Contains(got, "1234567") || !strings.Contains(got, `•4567"`) {
		t.Errorf("a sealed value: %s", got)
	}
	if n := len(s.items("/audit-trail?search=desta+abel&action=organisation.fund.save")); n != 2 {
		t.Errorf("%d lines of the user", n)
	}
	if n := len(s.items("/audit-trail?search=nobody")); n != 0 {
		t.Errorf("%d lines of nobody", n)
	}
	page := s.read("/audit-trail?limit=1")
	if next := s.items("/audit-trail?limit=1&cursor=" + page["next"].(string)); next[0].(object)["id"] == page["items"].([]any)[0].(object)["id"] {
		t.Error("the second page is the first")
	}
	for query, code := range map[string]string{"?from=2026-01-01&until=2026-12-24": "range_too_long", "?from=2026-12-24&until=2026-12-01": "date_order"} {
		if got, a := s.send("GET", "/audit-trail"+query, nil, uuid.Nil); got != 422 || a["code"] != code {
			t.Errorf("%s: %d %v", query, got, a)
		}
	}
	// The file: no formulas, and the trail says who took it.
	if code, text := s.file("GET", "/audit-trail/export?record=organisation.fund", ""); code != 200 || strings.Count(text, "\n") != 3 || !strings.Contains(text, `'=cmd`) {
		t.Errorf("the file: %d %s", code, text)
	}
	if n := len(s.items("/audit-trail?kind=look&action=audit.line.export")); n != 1 {
		t.Errorf("%d notes about the file", n)
	}
}
