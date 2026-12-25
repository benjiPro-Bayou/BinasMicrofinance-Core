package app

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
)

// people registers clients who are alike in nothing, by their first names.
func (s tester) people(office string, first ...string) (ids []any) {
	s.t.Helper()
	for _, name := range first {
		ids = append(ids, s.registers(person(office, name, "Of "+name, "09"+name4(name), nil)))
	}
	return ids
}

// name4 makes the end of a phone number out of a name.
func name4(name string) string {
	n := 0
	for _, r := range name {
		n = (n*31 + int(r)) % 100_000_000
	}
	return strings.Repeat("0", 8-len(words(n))) + words(n)
}

// group makes a group with members.
func (s tester) group(office, name string, members []any, more object) string {
	s.t.Helper()
	id := newID()
	s.put("/groups/"+id, with(object{"version": 0, "kind": "group", "name": name, "office_id": office, "members": members}, more), "")
	return id
}

func (s tester) readGroup(id string) object { s.t.Helper(); return s.read("/groups/" + id) }

// changes sends something about a group with its version of now.
func (s tester) changes(method, group, what string, body object, expected string) object {
	s.t.Helper()
	body = with(body, object{"version": s.readGroup(group)["version"]})
	if method == "PUT" {
		return s.put("/groups/"+group+what, body, expected)
	}
	return s.does("/groups/"+group+what, body, expected)
}

func every(n int, unit, from, at string) object {
	return object{"starts_on": from, "time": at, "repeats": unit, "every": n}
}

func TestGroups(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24") // a Thursday
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	all := s.people(bole, "Marta", "Tigist", "Hanna", "Yonas", "Dawit", "Kidane", "Ruth")
	other := s.people(piassa, "Lemlem")
	marta, tigist, hanna, yonas, dawit, kidane, ruth := all[0], all[1], all[2], all[3], all[4], all[5], all[6]

	// What cannot be a group.
	path := "/groups/" + newID()
	form := object{"version": 0, "kind": "group", "name": "Selam traders", "office_id": bole, "members": all[:4],
		"roles":    []any{object{"member_id": marta, "role": "Leader"}, object{"member_id": tigist, "role": "Treasurer"}},
		"schedule": with(every(1, "week", "2026-12-02", "09:00"), object{"place": "Kebele hall"})}
	for field, x := range map[string]struct {
		change object
		code   string
	}{
		"members":               {object{"members": all[:2]}, "group_small"},
		"members.3":             {object{"members": []any{marta, tigist, hanna, marta}}, "twice"},
		"members.2":             {object{"members": []any{marta, tigist, newID()}}, "not_found"},
		"members.0":             {object{"members": []any{other[0], marta, tigist}}, "other_office"},
		"office_id":             {object{"office_id": s.top(), "members": []any{}}, "group_small"},
		"roles.0":               {object{"roles": []any{object{"member_id": dawit, "role": "Leader"}}}, "not_member"},
		"roles.1":               {object{"roles": []any{object{"member_id": marta, "role": "Leader"}, object{"member_id": tigist, "role": "Boss"}}}, "not_in_list"},
		"schedule.starts_on":    {object{"schedule": every(1, "week", "2026-12-27", "09:00")}, "day_off"},
		"schedule.same_weekday": {object{"schedule": with(every(1, "week", "2026-12-02", "09:00"), object{"same_weekday": true})}, "field_wrong"},
		"center_id":             {object{"center_id": newID()}, "not_found"},
		"name":                  {object{"name": "  "}, "field_missing"},
	} {
		if a := s.put(path, with(form, x.change), x.code); a["field"] != field && x.code != "group_small" {
			t.Errorf("%s: %v", field, a)
		}
	}
	s.put(path, with(form, object{"schedule": every(1, "week", "2024-12-02", "09:00")}), "date_wrong")

	s.put(path, form, "")
	id := strings.TrimPrefix(path, "/groups/")
	g := s.readGroup(id)
	short := g["group"].(object)
	if words(short["name"], short["kind"], short["status"], short["members"], short["next_meeting"], short["time"], g["version"], g["few_members"], g["may_change"]) != "Selam traders group active 4 2026-12-30 09:00 1 false true" ||
		texts(g["members"], "name") != "Hanna Of Hanna, Marta Of Marta, Tigist Of Tigist, Yonas Of Yonas" || texts(g["members"], "roles") != "[], [Leader], [Treasurer], []" ||
		words(g["next_meetings"]) != "[2026-12-30 2027-01-06 2027-01-13 2027-01-20 2027-01-27]" || words(g["missing_lists"]) != "[]" || g["with_center"] != nil {
		t.Errorf("the new group: %v", g)
	}
	if c := s.client(marta.(string)); words(c["groups"].([]any)[0].(object)["name"], c["groups"].([]any)[0].(object)["roles"]) != "Selam traders [Leader]" {
		t.Errorf("the group of a client: %v", c["groups"])
	}
	s.put("/groups/"+newID(), with(without(form, "roles", "schedule"), object{"members": []any{dawit, kidane, ruth}, "name": "SELAM Traders"}), "name_used")
	s.put("/groups/"+newID(), with(without(form, "roles", "schedule"), object{"members": []any{dawit, kidane, marta}, "name": "Abay"}), "in_group")
	s.put(path, form, "changed_meanwhile")

	// Another name. The office stays.
	s.changes("PUT", id, "", with(form, object{"name": "Selam", "external_id": "G-7"}), "")
	s.changes("PUT", id, "", with(form, object{"office_id": piassa}), "office_stays")
	s.changes("PUT", id, "", with(form, object{"kind": "center"}), "not_found")
	if g = s.readGroup(id); words(g["group"].(object)["name"], g["external_id"], len(g["members"].([]any))) != "Selam G-7 4" {
		t.Errorf("after the new name: %v", g)
	}

	// Members come and go (A1.4). A group loan holds them.
	s.changes("POST", id, "/members", object{"add": []any{}, "remove": []any{}}, "same")
	s.changes("POST", id, "/members", object{"add": []any{dawit}, "remove": []any{marta}}, "field_missing")
	s.changes("POST", id, "/members", object{"add": []any{}, "remove": []any{ruth}, "reason": "Left"}, "not_member")
	s.changes("POST", id, "/members", object{"add": []any{yonas}, "remove": []any{}}, "member_already")
	gone := s.people(bole, "Gone")[0].(string)
	s.does("/clients/"+gone+"/status", object{"version": s.version(gone), "status": "closed", "reason": "Moved away"}, "")
	s.changes("POST", id, "/members", object{"add": []any{gone}, "remove": []any{}}, "client_not_active")
	s.app.groups.Bound = append(s.app.groups.Bound, func(_ context.Context, _ database.Querier, group uuid.UUID, members []uuid.UUID) error {
		if group.String() == id && members[0].String() == hanna {
			return httpapi.Problem{Status: 409, Code: "group_loan_open", Message: "the group has an open loan"}
		}
		return nil
	})
	s.changes("POST", id, "/members", object{"add": []any{}, "remove": []any{hanna}, "reason": "Left"}, "group_loan_open")
	s.changes("POST", id, "/members", object{"add": []any{dawit}, "remove": []any{marta}, "reason": "Moved to another town"}, "")
	g = s.readGroup(id)
	if texts(g["members"], "name") != "Dawit Of Dawit, Hanna Of Hanna, Tigist Of Tigist, Yonas Of Yonas" || texts(g["members"], "roles") != "[], [], [Treasurer], []" {
		t.Errorf("after the change: %v", g["members"])
	}
	if c := s.client(marta.(string))["groups"].([]any)[0].(object); words(c["name"], c["since"], c["until"], c["roles"]) != "Selam 2026-12-24 2026-12-24 []" {
		t.Errorf("a former member: %v", c)
	}

	// Who leads.
	roles := object{"roles": []any{object{"member_id": tigist, "role": "Treasurer"}, object{"member_id": dawit, "role": "Leader"}}}
	s.changes("PUT", id, "/roles", object{"roles": []any{object{"member_id": tigist, "role": "Treasurer"}}}, "same")
	s.changes("PUT", id, "/roles", object{"roles": []any{object{"member_id": marta, "role": "Leader"}}}, "not_member")
	s.changes("PUT", id, "/roles", roles, "")
	if g = s.readGroup(id); texts(g["members"], "roles") != "[Leader], [], [Treasurer], []" {
		t.Errorf("the roles: %v", g["members"])
	}

	// From one group to another.
	abay := s.group(bole, "Abay", []any{marta, kidane, ruth}, nil)
	move := object{"to": abay, "members": []any{dawit, yonas}, "reason": "Live closer"}
	s.changes("POST", id, "/moved-members", with(move, object{"to": id}), "same")
	s.changes("POST", id, "/moved-members", with(move, object{"to": newID()}), "not_found")
	s.changes("POST", id, "/moved-members", with(move, object{"members": []any{hanna}}), "group_loan_open")
	s.changes("POST", id, "/moved-members", move, "")
	if a, b := s.readGroup(id), s.readGroup(abay); texts(a["members"], "name") != "Hanna Of Hanna, Tigist Of Tigist" || a["few_members"] != true || b["group"].(object)["members"] != number(5) || b["version"] != number(2) {
		t.Errorf("after the move: %v, %v", a, b)
	}
	s.changes("PUT", abay, "/roles", object{"roles": []any{object{"member_id": dawit, "role": "Leader"}}}, "")
	rules := s.read("/client-rules")
	s.put("/client-rules", with(rules, object{"group_least": 6, "group_most": 5}), "order_wrong")
	s.put("/client-rules", with(rules, object{"group_most": 5}), "")
	s.changes("POST", id, "/moved-members", with(move, object{"members": []any{tigist}}), "group_full")

	// What only a whole group does.
	s.does("/clients/"+dawit.(string)+"/office", object{"version": s.version(dawit.(string)), "office_id": piassa, "reason": "Moved"}, "in_group")
	if a := s.does("/clients/"+dawit.(string)+"/status", object{"version": s.version(dawit.(string)), "status": "closed", "reason": "Moved away"}, "client_holds"); !strings.Contains(words(a["message"]), "a member of Abay") {
		t.Errorf("why not: %v", a["message"])
	}
	sara := s.employee("Sara", bole)
	s.does("/clients/"+ruth.(string)+"/staff", object{"version": s.version(ruth.(string)), "staff_id": sara}, "")
	selam := s.employee("Selam", bole)
	s.does("/clients/"+abay+"/staff", object{"version": s.readGroup(abay)["version"], "staff_id": selam}, "")
	if got := names(s.items("/clients?staff=" + selam)); got != "Dawit Of Dawit, Kidane Of Kidane, Marta Of Marta, Yonas Of Yonas" {
		t.Errorf("the members keep their own officer or go along: %s", got)
	}
	if got := names(s.items("/groups?kind=group&staff=" + selam)); got != "Abay" {
		t.Errorf("groups of Selam: %s", got)
	}
	s.does("/clients/"+abay+"/office", object{"version": s.readGroup(abay)["version"], "office_id": piassa, "reason": "The branch is closer"}, "")
	if got := names(s.items("/clients?below=" + piassa)); got != "Dawit Of Dawit, Kidane Of Kidane, Lemlem Of Lemlem, Marta Of Marta, Ruth Of Ruth, Yonas Of Yonas" {
		t.Errorf("clients of the other office: %s", got)
	}
	if g = s.readGroup(abay); words(g["group"].(object)["office"].(object)["name"], g["group"].(object)["staff"], texts(g["staff_history"], "name")) != "Piassa <nil> Piassa, Selam Test, Bole" {
		t.Errorf("after the move: %v", g)
	}

	// Two records of the same member.
	double := s.registers(with(person(piassa, "Dawiit", "Of Dawitt", "0933445566", nil), object{"seen": []any{dawit}}))
	s.does("/clients/"+dawit.(string)+"/merge", object{"version": s.version(dawit.(string)), "into": double, "reason": "Registered twice"}, "")
	if g = s.readGroup(abay); texts(g["members"], "name") != "Dawiit Of Dawitt, Kidane Of Kidane, Marta Of Marta, Ruth Of Ruth, Yonas Of Yonas" || texts(g["members"], "roles") != "[Leader], [], [], [], []" {
		t.Errorf("after joining two records: %v", g["members"])
	}

	// Closing. The members stay clients.
	closing := object{"status": "closed", "reason": "The members left"}
	s.does("/clients/"+abay+"/status", with(closing, object{"version": s.readGroup(abay)["version"], "reason": "Moved away"}), "not_in_list")
	s.does("/clients/"+abay+"/status", with(closing, object{"version": s.readGroup(abay)["version"]}), "")
	if g = s.readGroup(abay); words(g["group"].(object)["status"], len(g["members"].([]any)), g["reason"], g["closed_on"], g["may_change"]) != "closed 0 The members left 2026-12-24 false" {
		t.Errorf("a closed group: %v", g)
	}
	s.changes("POST", abay, "/members", object{"add": []any{marta}, "remove": []any{}}, "group_over")
	if c := s.client(marta.(string)); c["client"].(object)["status"] != "active" || texts(c["groups"], "name") != "Abay, Selam" || c["groups"].([]any)[0].(object)["until"] != "2026-12-24" {
		t.Errorf("a client of a closed group: %v", c["groups"])
	}
	if got := names(s.items("/groups?kind=group")); got != "Selam" {
		t.Errorf("open groups: %s", got)
	}
	if got := names(s.items("/groups?kind=group&status=closed")); got != "Abay" {
		t.Errorf("closed groups: %s", got)
	}
	s.does("/clients/"+abay+"/status", object{"version": s.readGroup(abay)["version"], "status": "active", "reason": "Closed by mistake"}, "")
	s.changes("POST", abay, "/members", object{"add": []any{marta, ruth}, "remove": []any{}}, "")
	if g = s.readGroup(abay); g["few_members"] != true || g["group"].(object)["status"] != "active" {
		t.Errorf("open again: %v", g)
	}
	// A person is not a group.
	s.ask("GET", "/groups/"+marta.(string), nil, "not_found")
	s.ask("GET", "/groups/"+newID(), nil, "not_found")
}

// Groups that belong to a center meet with it.
func TestCenters(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	a := s.people(bole, "Marta", "Tigist", "Hanna")
	b := s.people(bole, "Yonas", "Dawit", "Kidane")
	selam, abay := s.group(bole, "Selam", a, nil), s.group(bole, "Abay", b, object{"schedule": every(1, "week", "2026-12-22", "14:00")})
	center := object{"version": 0, "kind": "center", "name": "Merkato", "office_id": bole, "members": []any{selam}, "schedule": with(every(2, "week", "2026-12-16", "08:30"), object{"place": "Kebele hall"})}
	s.put("/groups/"+newID(), with(center, object{"members": []any{a[0]}}), "other_kind")
	s.put("/groups/"+newID(), with(center, object{"roles": []any{object{"member_id": selam, "role": "Leader"}}}), "only_groups")
	id := newID()
	s.put("/groups/"+id, center, "")
	s.put("/groups/"+newID(), with(without(center, "schedule"), object{"members": []any{}, "name": "Sidist", "center_id": id}), "other_kind")

	c := s.readGroup(id)
	if g := c["group"].(object); words(g["name"], g["members"], g["groups"], g["next_meeting"], g["time"], texts(c["members"], "members"), c["few_members"], c["missing_lists"]) != "Merkato 3 1 2026-12-30 08:30 3 false []" {
		t.Errorf("the center: %v", c)
	}
	g := s.readGroup(selam)
	if short := g["group"].(object); words(short["center"].(object)["name"], short["next_meeting"], short["time"], g["with_center"], g["schedule"]) != "Merkato 2026-12-30 08:30 true <nil>" {
		t.Errorf("a group of the center: %v", g)
	}

	// The own schedule stands before the one of the center.
	s.changes("POST", id, "/members", object{"add": []any{abay}, "remove": []any{}}, "")
	if g := s.readGroup(abay); words(g["with_center"], g["group"].(object)["time"], g["next_meetings"].([]any)[0]) != "<nil> 14:00 2026-12-29" {
		t.Errorf("a group with an own schedule: %v", g)
	}
	s.changes("PUT", abay, "/schedule", object{"schedule": every(1, "week", "2026-12-23", "10:00")}, "date_past")
	s.changes("PUT", abay, "/schedule", object{"schedule": every(1, "month", "2027-01-11", "10:00")}, "")
	if g := s.readGroup(abay); words(g["schedule"].(object)["time"], g["goes_on"], g["later_schedule"].(object)["time"], g["next_meetings"]) != "14:00 2026-12-29 10:00 [2026-12-29 2027-01-05 2027-01-11 2027-02-11 2027-03-11]" {
		t.Errorf("another schedule later: %v", g)
	}
	s.changes("PUT", abay, "/schedule", object{}, "")
	s.changes("PUT", abay, "/schedule", object{}, "same")
	if g := s.readGroup(abay); words(g["with_center"], g["group"].(object)["time"], g["later_schedule"], g["next_meetings"].([]any)[0]) != "true 08:30 <nil> 2026-12-30" {
		t.Errorf("without an own schedule: %v", g)
	}

	// Lists.
	for path, want := range map[string]string{
		"/groups?kind=center":                                                  "Merkato",
		"/groups?kind=group":                                                   "Abay, Selam",
		"/groups?kind=group&center=" + id:                                      "Abay, Selam",
		"/groups?kind=group&center=none":                                       "",
		"/groups?kind=group&search=sel":                                        "Selam",
		"/groups?kind=group&below=" + piassa:                                   "",
		"/groups?kind=group&staff=nobody":                                      "Abay, Selam",
		"/groups?kind=center&search=" + c["group"].(object)["number"].(string): "Merkato",
	} {
		if got := names(s.items(path)); got != want {
			t.Errorf("%s: %s, expected %s", path, got, want)
		}
	}
	first := s.read("/groups?kind=group&limit=1")
	second := s.read("/groups?kind=group&limit=1&cursor=" + first["next"].(string))
	if words(names(first["items"].([]any)), first["count"], names(second["items"].([]any)), second["next"]) != "Abay 2 Selam <nil>" {
		t.Errorf("pages: %v then %v", first, second)
	}
	s.ask("GET", "/groups?kind=group&center=x", nil, "field_wrong")
	s.ask("GET", "/groups?kind=center&center="+id, nil, "field_wrong")

	// A group of a center moves only with all of it.
	s.does("/clients/"+selam+"/office", object{"version": s.readGroup(selam)["version"], "office_id": piassa, "reason": "Closer"}, "in_group")
	s.does("/clients/"+id+"/office", object{"version": s.readGroup(id)["version"], "office_id": piassa, "reason": "Closer"}, "")
	if got := names(s.items("/clients?below=" + piassa)); got != "Dawit Of Dawit, Hanna Of Hanna, Kidane Of Kidane, Marta Of Marta, Tigist Of Tigist, Yonas Of Yonas" {
		t.Errorf("everybody goes along: %s", got)
	}
	// All of them get the same officer.
	sara := s.employee("Sara", piassa)
	s.does("/clients/"+id+"/staff", object{"version": s.readGroup(id)["version"], "staff_id": sara}, "")
	if n := len(s.items("/clients?staff=" + sara)); n != 6 {
		t.Errorf("clients of Sara: %d", n)
	}
	// A closed group leaves its center.
	s.does("/clients/"+selam+"/status", object{"version": s.readGroup(selam)["version"], "status": "closed", "reason": "Other"}, "")
	if got := texts(s.readGroup(id)["members"], "name"); got != "Abay" {
		t.Errorf("after closing a group: %s", got)
	}
}

// Who came to a meeting is known for every member (A1.4).
func TestMeetings(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2026-12-24")
	a := s.people(bole, "Marta", "Tigist", "Hanna", "Yonas")
	marta, tigist, hanna, yonas := a[0], a[1], a[2], a[3]
	ruth := s.people(bole, "Ruth", "Kidane", "Dawit")
	weekly := with(every(1, "week", "2026-12-24", "09:00"), object{"place": "Kebele hall"})
	selam := s.group(bole, "Selam", a, nil)
	abay := s.group(bole, "Abay", ruth, object{"schedule": every(1, "week", "2026-12-24", "07:00")})
	center := newID()
	s.put("/groups/"+center, object{"version": 0, "kind": "center", "name": "Merkato", "office_id": bole, "members": []any{selam}, "schedule": weekly}, "")

	came := func(list ...string) (members []any) {
		for n, how := range list {
			members = append(members, object{"id": a[n], "came": how})
		}
		return members
	}
	day := "/groups/" + selam + "/meetings/2026-12-24"
	if m := s.read(day); words(m["version"], m["planned"], texts(m["members"], "name"), texts(m["members"], "came")) != "0 true Hanna Of Hanna, Marta Of Marta, Tigist Of Tigist, Yonas Of Yonas <nil>, <nil>, <nil>, <nil>" {
		t.Errorf("before the meeting: %v", m)
	}
	s.put("/groups/"+selam+"/meetings/2026-12-31", object{"version": 0, "members": came("present", "present", "present", "present")}, "date_future")
	s.put("/groups/"+selam+"/meetings/2026-12-17", object{"version": 0, "members": came("present", "present", "present", "present")}, "no_members")
	s.put(day, object{"version": 0, "members": came("present", "present", "present")}, "member_missing")
	s.put(day, object{"version": 0, "members": append(came("present", "present", "present", "present"), object{"id": ruth[0], "came": "present"})}, "not_member")
	s.put(day, object{"version": 0, "members": append(came("present", "present", "present", "present"), object{"id": marta, "came": "late"})}, "twice")
	s.put("/groups/"+center+"/meetings/2026-12-24", object{"version": 0, "members": came("present")}, "only_groups")
	s.put(day, object{"version": 0, "members": came("present", "late", "absent", "leave"), "note": "Rain"}, "")
	s.put(day, object{"version": 0, "members": came("present", "late", "absent", "leave")}, "changed_meanwhile")
	if m := s.read(day); words(m["version"], m["note"], texts(m["members"], "came")) != "1 Rain absent, present, late, leave" {
		t.Errorf("after the meeting: %v", m)
	}

	// The day of a group and of a center.
	on := s.read("/meetings")
	if words(on["day"], on["more"], texts(on["items"], "time"), texts(on["items"], "has_list"), texts(on["items"], "with_center"), texts(on["items"], "place")) != "2026-12-24 false 07:00, 09:00 false, true <nil>, true <nil>, Kebele hall" {
		t.Errorf("the meetings of today: %v", on)
	}
	if m := s.read("/groups/" + center + "/meetings/2026-12-24"); words(texts(m["members"], "name"), texts(m["members"], "has_list")) != "Selam true" {
		t.Errorf("the center on that day: %v", m)
	}
	if got := s.items("/meetings?day=2026-12-25"); len(got) != 0 {
		t.Errorf("meetings on Friday: %v", got)
	}

	// Somebody who left on the day of the meeting stays in its list.
	s.changes("POST", selam, "/members", object{"add": []any{}, "remove": []any{yonas}, "reason": "Moved away"}, "")
	s.put(day, object{"version": 1, "members": came("present", "present", "absent", "leave")}, "")
	s.moveBusinessDate("2027-01-08")
	holiday := object{"version": 0, "name": "Genna", "description": "", "first_day": "2027-01-07", "last_day": "2027-01-07", "moves_to": "next_working_day", "office_id": s.top(), "status": "active"}
	s.put("/holidays/"+newID(), holiday, "")
	if g := s.readGroup(selam); words(g["missing_lists"], g["next_meetings"].([]any)[0]) != "[2026-12-31 2027-01-08] 2027-01-08" {
		t.Errorf("lists that are missing: %v", g)
	}
	s.put("/groups/"+selam+"/meetings/2026-12-31", object{"version": 0, "members": came("present", "present", "leave")}, "")
	s.put("/groups/"+selam+"/meetings/2027-01-05", object{"version": 0, "members": came("present", "present", "late"), "note": "One more"}, "")
	if g := s.readGroup(selam); words(g["missing_lists"]) != "[2027-01-08]" {
		t.Errorf("only the meeting of today has no list: %v", g)
	}
	if m := s.read("/groups/" + selam + "/meetings/2027-01-05"); m["planned"] != false {
		t.Errorf("a meeting that was not planned: %v", m)
	}
	first := s.read("/groups/" + selam + "/meetings?limit=2")
	rest := s.read("/groups/" + selam + "/meetings?limit=2&cursor=" + first["next"].(string))
	if words(texts(first["items"], "day"), texts(first["items"], "present"), texts(rest["items"], "day"), texts(rest["items"], "absent"), rest["next"]) != "2027-01-05, 2026-12-31 2, 2 2026-12-24 1 <nil>" {
		t.Errorf("the meetings of the group: %v then %v", first, rest)
	}
	if got := s.items("/groups/" + center + "/meetings"); texts(got, "day") != "2027-01-05, 2026-12-31, 2026-12-24" || texts(got, "groups") != "1, 1, 1" || texts(got, "leave") != "0, 1, 1" {
		t.Errorf("the meetings of the center: %v", got)
	}

	// Two records of one member: the meetings go along.
	double := s.registers(with(person(bole, "Hana", "Of Hanna", "0933445566", nil), object{"seen": []any{hanna}}))
	s.does("/clients/"+hanna.(string)+"/merge", object{"version": s.version(hanna.(string)), "into": double, "reason": "Registered twice"}, "")
	if m := s.read(day); texts(m["members"], "name") != "Hana Of Hanna, Marta Of Marta, Tigist Of Tigist, Yonas Of Yonas" || texts(m["members"], "came") != "absent, present, present, leave" {
		t.Errorf("after joining two records: %v", m)
	}
	_, _ = tigist, abay
}
