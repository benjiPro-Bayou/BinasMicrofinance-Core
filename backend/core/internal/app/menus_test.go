package app

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/inside"
)

func (s tester) menu(name string) object { s.t.Helper(); return s.read("/menus/" + name) }

// publishes sends a new version of a menu that begins at once.
func (s tester) publishes(name string, items []any, expected string) {
	s.t.Helper()
	s.does("/menus/"+name+"/versions", object{"number": s.menu(name)["newest"], "note": "Trial", "items": items}, expected)
}

// outline is a menu in one line, with groups in brackets.
func outline(items []any) string {
	var out []string
	for _, x := range items {
		x := x.(object)
		text := fmt.Sprint(x["name"])
		if x["name"] == nil {
			text = fmt.Sprint(x["names"].(object)["en"])
		}
		if x["off"] != nil {
			text += " (" + x["off"].(string) + ")"
		}
		if x["items"] != nil {
			text += " [" + outline(x["items"].([]any)) + "]"
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

func (s tester) mine(name string) (items string, refused []any) {
	s.t.Helper()
	for _, m := range s.items("/my-menus") {
		if m := m.(object); m["menu"] == name {
			return outline(m["items"].([]any)), m["refused"].([]any)
		}
	}
	return "its own", nil
}

func item(key, name string, more object) object {
	out := object{"key": key, "names": object{"en": name}, "icon": "Link"}
	maps.Copy(out, more)
	return out
}

func group(key, name string, items ...any) object {
	return item(key, name, object{"opens": "group", "items": items})
}

func screen(key, name, path string, more object) object {
	return item(key, name, with(object{"opens": "screen", "screen": path}, more))
}

func webLink(key, name string, more object) object {
	return item(key, name, with(object{"opens": "link", "link": "https://help.example.org/start"}, more))
}

// Items are added, moved and removed, a version begins at its time, and an
// older one comes back with one action (A20.1, A20.5).
func TestMenuVersions(t *testing.T) {
	t.Parallel()
	s, _ := withStaff(t, "2026-12-24")
	if got := s.sees("/menus", "menu"); got != "teller, supervisor, branch-manager, back-office, accounting, administration, compliance, client-app, online-banking, field-app, ussd" {
		t.Errorf("the menus: %s", got)
	}
	for _, m := range s.items("/menus") {
		m := m.(object)
		if name := m["menu"].(string); m["number"] != number(0) || m["pages"] == number(0) || m["not_used"] != number(0) {
			t.Errorf("%s does not begin with all its pages: %v", name, m)
		} else { // what the program brings must itself be allowed, or nobody could change one item of it
			s.publishes(name, s.menu(name)["items"].([]any), "")
		}
	}
	first := s.menu("supervisor")
	items := first["items"].([]any)
	if got, _ := s.mine("supervisor"); got != outline(items) {
		t.Errorf("the supervisor sees %s", got)
	}
	s.publishes("supervisor", []any{group("day", "The day", webLink("help", "Help", nil), screen("check", "Waiting", "/supervisor/to-check", nil))}, "")
	if got, _ := s.mine("supervisor"); got != "The day [Help, Waiting]" {
		t.Errorf("after the change: %s", got)
	}
	now := s.menu("supervisor")
	m := now["menu"].(object)
	if got := words(now["number"], now["newest"], m["pages"], m["not_used"], len(now["versions"].([]any))); got != "2 2 2 7 2" {
		t.Errorf("the page of the menu: %s", got)
	}

	// The next one waits for its time.
	later := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	s.does("/menus/supervisor/versions", object{"number": 2, "starts_at": later, "note": "For the new year", "items": items}, "")
	m = s.menu("supervisor")["menu"].(object)
	if got, _ := s.mine("supervisor"); got != "The day [Help, Waiting]" || m["next"].(object)["number"] != number(3) || m["number"] != number(2) {
		t.Errorf("before its time: %s, %v", got, m)
	}
	soon := time.Now().Add(1500 * time.Millisecond)
	s.does("/menus/supervisor/versions", object{"number": 3, "starts_at": soon.UTC().Format(time.RFC3339Nano), "note": "Soon", "items": items}, "")
	time.Sleep(time.Until(soon) + 200*time.Millisecond)
	if got, _ := s.mine("supervisor"); got != outline(items) {
		t.Errorf("at its time: %s", got)
	}

	// Back to an older one.
	old := s.read("/menus/supervisor?number=2")
	s.publishes("supervisor", old["items"].([]any), "")
	if got, _ := s.mine("supervisor"); got != "The day [Help, Waiting]" {
		t.Errorf("back again: %s", got)
	}
	if s.menu("supervisor")["number"] != number(5) || outline(s.read("/menus/supervisor?number=0")["items"].([]any)) != outline(items) {
		t.Error("the versions are not all there")
	}

	// Two who change the same one.
	form := object{"number": 4, "note": "Too late", "items": items}
	s.does("/menus/supervisor/versions", form, "changed_meanwhile")
	// It waits for a second person, and the name of the menu stands in the request.
	request := s.waits("POST", "/menus/supervisor/versions", with(form, object{"number": 5}))
	if s.menu("supervisor")["menu"].(object)["waits"] == nil {
		t.Error("the page does not say that a change waits")
	}
	s.second.says(request, "approve", "", 200, "approved")
	if s.menu("supervisor")["number"] != number(6) {
		t.Error("the approved one does not count")
	}
}

// What nobody could use is refused.
func TestMenuRules(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2026-12-24")
	check := screen("check", "To check", "/supervisor/to-check", nil)
	in := func(x ...any) []any { return []any{group("g", "Group", x...)} }
	rule := func(who object) []any {
		return in(screen("check", "To check", "/supervisor/to-check", object{"who": who}))
	}
	many := []any{}
	for n := range 13 {
		many = append(many, webLink(fmt.Sprint("n", n), "Name", nil))
	}
	for _, x := range []struct {
		menu, expected string
		items          []any
	}{
		{"supervisor", "menu_group_here", []any{check}},
		{"supervisor", "menu_group_here", in(group("h", "Inner", check))},
		{"supervisor", "field_missing", []any{item("g", "Group", object{"opens": "group"})}},
		{"supervisor", "menu_key_twice", in(check, webLink("check", "Help", nil))},
		{"supervisor", "menu_screen_twice", in(check, screen("other", "Again", "/supervisor/to-check", nil))},
		{"supervisor", "menu_screen_unknown", in(screen("x", "X", "/teller/deposit", nil))},
		{"supervisor", "text_main_missing", in(with(check, object{"names": object{"am": "ሁሉም"}}))},
		{"supervisor", "language_unknown", in(with(check, object{"names": object{"en": "All", "xx": "Alles"}}))},
		{"supervisor", "menu_too_many", in(many...)},
		{"supervisor", "link_wrong", in(webLink("x", "X", object{"link": "http://help.example.org"}))},
		{"supervisor", "link_wrong", in(webLink("x", "X", object{"link": "https://me:secret@help.example.org"}))},
		{"supervisor", "link_wrong", in(webLink("x", "X", object{"link": "https://127.0.0.1/x"}))},
		{"supervisor", "link_wrong", in(webLink("x", "X", object{"link": "https://localhost"}))},
		{"supervisor", "menu_opens", in(with(check, object{"link": "https://help.example.org"}))},
		{"supervisor", "menu_opens", in(with(check, object{"when_off": object{"hide": true, "when_low": false}}))},
		{"supervisor", "menu_form_here", in(item("f", "F", object{"opens": "form", "form_id": newID()}))},
		{"supervisor", "partner_unknown", in(with(check, object{"partner_id": newID(), "service": "send", "when_off": object{"hide": true, "when_low": false}}))},
		{"supervisor", "menu_who_here", rule(object{"level": 2})},
		{"supervisor", "menu_who_here", rule(object{"oldest_app": "1.2"})},
		{"supervisor", "dates_wrong", rule(object{"from": "2026-12-25", "until": "2026-12-24"})},
		{"supervisor", "role_unknown", rule(object{"roles": []string{newID()}})},
		{"supervisor", "office_unknown", rule(object{"offices": []string{newID()}})},
		{"administration", "menu_own_page", in(screen("users", "Users", "/administration/users", nil))},
		{"administration", "menu_own_page", []any{with(group("g", "Group", screen("menus", "Menus", "/administration/all-system", nil)), object{"who": object{"offices": []string{bole}}})}},
		{"client-app", "menu_who_here", []any{webLink("x", "X", object{"who": object{"roles": []string{newID()}}})}},
		{"client-app", "menu_form_unknown", []any{item("f", "F", object{"opens": "form", "form_id": newID(), "when_off": object{"hide": true, "when_low": false}})}},
		{"ussd", "menu_link_here", []any{webLink("x", "X", nil)}},
	} {
		s.publishes(x.menu, x.items, x.expected)
	}
	s.does("/menus/nothing/versions", object{"number": 0, "note": "x", "items": in(check)}, "not_found")
}

// Who does not fit a rule does not see the item, and its page is closed
// (A20.3). Names without a translation show the main language (A20.4).
func TestWhoSeesAnItem(t *testing.T) {
	t.Parallel()
	x := withPhones(t)
	other := x.office("Mekelle", "MK", "Branch", x.office("North district", "DN", "District", x.top()))
	officer := x.role("Loan officer")["id"].(string)
	manager := x.role("Branch manager")["id"].(string)
	who := func(key, path string, rule object) object { return screen(key, key, path, object{"who": rule}) }
	pages := []any{}
	paths := []string{}
	for _, v := range x.menu("branch-manager")["screens"].([]any) {
		if v := v.(object); v["waits"] == false {
			paths = append(paths, v["screen"].(string))
		}
	}
	rules := []object{{}, {"roles": []string{officer}}, {"roles": []string{manager}}, {"offices": []string{x.bole}}, {"offices": []string{other}}, {"from": "2026-12-24", "until": "2026-12-24"}, {"from": "2026-12-25"}, {"until": "2026-12-23"}}
	for n, rule := range rules {
		pages = append(pages, who(strings.ToLower(string(rune('a'+n))), paths[n], rule))
	}
	x.publishes("branch-manager", []any{group("all", "All", pages...), with(group("none", "Nobody", screen("z", "z", paths[8], nil)), object{"who": object{"roles": []string{x.role("Auditor")["id"].(string)}}})}, "")
	items, refused := x.manager.mine("branch-manager")
	if want := fmt.Sprint([]any{paths[1], paths[4], paths[6], paths[7], paths[8]}); items != "All [a, c, d, f]" || fmt.Sprint(refused) != want {
		t.Errorf("the manager sees %s, and not %v; want %s", items, refused, want)
	}
	if items, _ = x.officer.mine("branch-manager"); items != "All [a, b, d, f]" {
		t.Errorf("the officer sees %s", items)
	}

	// The same in a preview, for one role and one office.
	form := object{"items": x.menu("branch-manager")["items"], "role_id": officer, "office_id": other, "on": "2026-12-26"}
	if got := outline(x.does("/menus/branch-manager/preview", form, "")["items"].([]any)); got != "All [a, b, e, g]" {
		t.Errorf("the preview: %s", got)
	}
	if got := outline(x.does("/menus/branch-manager/preview", object{"items": form["items"]}, "")["items"].([]any)); got != "All [a, b, c, d, e, f], Nobody [z]" {
		t.Errorf("without a role: %s", got)
	}

	// Clients, each rule on its own.
	h := x.uses()
	sees := func(language string) (string, int) {
		t.Helper()
		out, no := asks[coreapi.MyMenu](x, "/menu", inside.ClientMenu{Token: h.token, Menu: "client-app", Language: language})
		if no != "" {
			t.Fatal(no)
		}
		var names []string
		for _, s := range out.Items {
			names = append(names, s.Name)
		}
		return strings.Join(names, " "), len(out.Refused)
	}
	if got, _ := sees("am"); got != "" {
		t.Errorf("screens that are not there yet are shown: %s", got)
	}
	links := []any{}
	for key, rule := range map[string]object{"a-level1": {"level": 1}, "b-level9": {"level": 9}, "c-et": {"countries": []string{"ET"}}, "d-ke": {"countries": []string{"KE"}}, "e-savings": {"account_kinds": []string{"savings"}}, "f-fixed": {"account_kinds": []string{"fixed_deposit"}},
		"g-old": {"oldest_app": "0.9.9"}, "h-new": {"oldest_app": "99.1"}, "i-bole": {"offices": []string{x.bole}}, "j-other": {"offices": []string{other}}} {
		links = append(links, webLink(key, key, object{"who": rule}))
	}
	slices.SortFunc(links, func(a, b any) int {
		return strings.Compare(a.(object)["key"].(string), b.(object)["key"].(string))
	})
	links[4].(object)["names"] = object{"en": "e-savings", "am": "ቁጠባ"}
	x.publishes("client-app", append(links, screen("s", "Send", "send-here", object{"who": object{"level": 9}})), "")
	want := "a-level1 c-et e-savings g-old i-bole"
	if got, refused := sees("en"); got != want || refused != 1 {
		t.Errorf("Marta sees %s (%d)", got, refused)
	}
	if got, _ := sees("am"); got != strings.Replace(want, "e-savings", "ቁጠባ", 1) {
		t.Errorf("in Amharic: %s", got)
	}
	list := x.menu("client-app")["not_translated"].([]any)
	e := list[slices.IndexFunc(list, func(x any) bool { return x.(object)["key"] == "e-savings" })].(object)
	if len(list) != 11 || len(e["languages"].([]any)) != 5 || slices.Contains(e["languages"].([]any), any("Amharic")) {
		t.Errorf("to translate: %v", list)
	}
	if _, no := asks[coreapi.MyMenu](x, "/menu", inside.ClientMenu{Token: "wrong", Menu: "client-app"}); no == "" {
		t.Error("somebody without a session reads a menu")
	}
}

// A page that is too long for a simple phone is not published (A20.7).
func TestMenuOfSimplePhones(t *testing.T) {
	t.Parallel()
	s, _ := withStaff(t, "2026-12-24")
	balance := screen("b", "Balance", "balance", nil)
	deep := []any{balance, group("m", "More", screen("s", "Last payments", "statement", nil))}
	p := s.does("/menus/ussd/preview", object{"items": deep}, "")["pages"].([]any)
	if got := words(len(p), p[0].(object)["text"], p[0].(object)["length"], p[0].(object)["most"], p[1].(object)["text"]); got != "2 USSD\n1. Balance\n2. More 23 160 More\n1. Last payments\n0. .." {
		t.Errorf("the pages: %q", got)
	}
	s.publishes("ussd", deep, "")
	long := strings.Repeat("x", 40)
	s.publishes("ussd", []any{group("m", "More", screen("a", long, "balance", nil), screen("c", long, "statement", nil), screen("d", long, "send-here", nil), screen("e", long, "airtime", nil))}, "menu_too_long")
	// Letters of Ethiopia leave less room: here the English page fits and the other does not.
	am := strings.Repeat("ሀ", 30)
	s.publishes("ussd", []any{screen("a", "Balance", "balance", object{"names": object{"en": "Balance", "am": am}}), screen("c", "Last", "statement", object{"names": object{"en": "Last", "am": am}})}, "menu_too_long")
	s.publishes("ussd", []any{screen("a", "Balance", "balance", object{"names": object{"en": "Balance", "am": am}})}, "")
}

func formField(key, kind, use, label string, more object) object {
	return with(object{"key": key, "kind": kind, "use": use, "labels": object{"en": label}, "needed": true}, more)
}

// A form is checked before anything goes out, and the biller gets the fields
// as they are mapped (A20.2). Its item is off while the biller is (A20.6).
func TestFormOfABiller(t *testing.T) {
	t.Parallel()
	x := withBiller(t, object{})
	field := formField
	fields := []object{
		field("student", "digits", "number", "Student number", object{"least": 8, "most": 8}),
		field("year", "list", "extra", "Year", object{"theirs": "data.year", "choices": []object{{"value": "1", "labels": object{"en": "First"}}, {"value": "2", "labels": object{"en": "Second"}}}}),
		field("phone", "phone", "extra", "Phone of a parent", object{"theirs": "data.phone", "needed": false}),
		field("faculty", "text", "extra", "Faculty", object{"theirs": "data.faculty", "most": 10}),
		field("born", "date", "extra", "Born on", object{"theirs": "data.born", "needed": false}),
		field("channel", "fixed", "extra", "Channel", object{"theirs": "data.channel", "fixed": "MFI"}),
		field("name", "found", "found", "Name", object{"found": "name"}),
	}
	form := object{"version": 0, "name": "University fee", "partner_id": x.biller, "titles": object{"en": "University fee"}, "confirm": object{"en": "Pay {amount} for {student}, {year}?"}, "fields": fields, "active": true}
	id := newID()
	path := "/menu-forms/" + id
	change := func(n int, more object) object {
		list := slices.Clone(fields)
		list[n] = with(list[n], more)
		return with(form, object{"fields": list})
	}
	for _, c := range []struct {
		expected string
		form     object
	}{
		{"form_number", with(form, object{"fields": fields[1:]})},
		{"form_key_used", change(1, object{"key": "student"})},
		{"form_length", change(0, object{"least": 9})},
		{"form_use", change(0, object{"kind": "date"})},
		{"form_use", change(6, object{"use": "extra"})},
		{"field_missing", change(1, object{"choices": []object{}})},
		{"field_missing", change(1, object{"theirs": " "})},
		{"form_theirs_used", change(2, object{"theirs": "data.year"})},
		{"form_choice_twice", change(1, object{"choices": []object{{"value": "1", "labels": object{"en": "First"}}, {"value": "1", "labels": object{"en": "Second"}}}})},
		{"form_braces", with(form, object{"confirm": object{"en": "Pay {sum}?"}})},
		{"form_partner", with(form, object{"partner_id": x.partner})},
		{"text_main_missing", with(form, object{"titles": object{"am": "ክፍያ"}})},
	} {
		x.put(path, c.form, c.expected)
	}
	values := object{"student": "1234 5678", "year": "2", "faculty": "Law"}
	tried := x.does("/menu-forms/try", object{"form": form, "values": values}, "")
	if got := words(tried["confirm"], len(tried["sent"].([]any))); got != "Pay … for 1234 5678, Second? 3" {
		t.Errorf("the trial: %s", got)
	}
	x.put(path, form, "")
	x.put("/menu-forms/"+newID(), form, "name_used")
	if b := x.items("/billers")[0].(object)["forms"].([]any); len(b) != 1 || b[0].(object)["id"] != id {
		t.Errorf("the teller gets no form: %v", b)
	}

	// Wrong length, wrong kind, missing, not in the list, and one too many.
	q := func(more object, expected string) object {
		t.Helper()
		v := object{}
		for key, text := range with(values, more) {
			if text != nil {
				v[key] = text
			}
		}
		return x.finds(object{"form_id": id, "values": v}, expected)
	}
	for _, c := range []struct {
		more     object
		expected string
	}{{object{"student": "1234"}, "form_value"}, {object{"student": "1234567a"}, "form_value"}, {object{"student": nil}, "field_missing"}, {object{"year": "7"}, "not_in_list"}, {object{"faculty": "Law and economics"}, "form_value"}, {object{"phone": "12"}, "form_value"}, {object{"born": "yesterday"}, "form_value"}, {object{"channel": "other"}, "form_changed"}} {
		q(c.more, c.expected)
	}
	x.finds(nil, "form_changed") // a page from before the form was there
	x.finds(object{"form_id": newID(), "values": values}, "form_changed")
	if n := len(x.bills()); n != 0 {
		t.Errorf("the biller heard of %d wrong forms", n)
	}

	found := q(object{"phone": "0911223344"}, "")
	pay := object{"partner_id": x.biller, "account_id": x.savings, "number": "x", "amount": "1000", "total": found["cost"].(object)["total"], "check_id": found["check_id"], "seen": true, "form_id": id, "values": with(values, object{"phone": "0911223344"})}
	x.abel.does("/bills/payments", with(pay, object{"values": with(values, object{"year": "1"})}), "bill_missing") // the bill of another year
	done := x.abel.does("/bills/payments", pay, "")
	x.work()
	sent := x.bills()
	if len(sent) != 1 || sent[0].Values["bill_number"] != "12345678" {
		t.Fatalf("the biller got %+v", sent)
	}
	got := map[string]string{}
	for _, f := range sent[0].Service.Fields {
		if f.Fixed != nil {
			got[f.Theirs] = *f.Fixed
		}
	}
	if got["data.year"] != "2" || got["data.faculty"] != "Law" || got["data.channel"] != "MFI" || got["data.phone"] != "251911223344" && got["data.phone"] != "+251911223344" {
		t.Errorf("the fields of the biller: %v", got)
	}
	if _, there := got["data.born"]; there {
		t.Error("an empty field was sent")
	}
	p := x.read("/partner-payments/" + done["id"].(string))
	if list := p["bill"].(object)["filled_in"].([]any); p["state"] != "paid" || len(list) != 4 || list[0].(object)["name"] != "Year" {
		t.Errorf("the payment: %v", p)
	}
	var open int
	if err := x.in().Pool.QueryRow(ctx, `SELECT count(*) FROM payments.payment WHERE position('Law'::bytea IN filled_in) > 0`).Scan(&open); err != nil || open != 0 {
		t.Errorf("what was filled in is not sealed: %d %v", open, err)
	}

	// In the menu, while the biller works and after it stops.
	off := object{"hide": false, "when_low": false, "texts": object{"en": "Not now"}}
	x.publishes("teller", []any{group("g", "Bills", item("fee", "University fee", object{"opens": "form", "form_id": id, "when_off": off}),
		webLink("send", "Send", object{"partner_id": x.partner, "service": "send", "when_off": with(off, object{"when_low": true})}),
		webLink("plenty", "Send more", object{"partner_id": x.partner, "service": "send", "when_off": off}),
		webLink("gone", "Hidden", object{"partner_id": x.partner, "service": "statement", "when_off": object{"hide": true, "when_low": false}}))}, "")
	expect := func(what, want string) {
		t.Helper()
		if got, _ := x.abel.mine("teller"); got != "Bills ["+want+"]" {
			t.Errorf("%s: %s", what, got)
		}
	}
	expect("no money lies with the partner", "University fee, Send (Not now), Send more (Not now)")
	x.loads(x.partner, "300", "T-1", "")
	expect("a little", "University fee, Send (Not now), Send more")
	x.loads(x.partner, "5000", "T-2", "")
	expect("enough", "University fee, Send, Send more")
	if got := x.read(path)["used"].([]any); len(got) != 1 || got[0] != "teller" {
		t.Errorf("used in %v", got)
	}
	x.does("/partners/"+x.biller+"/stop", object{"reason": "Trouble"}, "")
	expect("the biller stopped", "University fee (Not now), Send, Send more")
	x.put(path, with(form, object{"version": 1, "active": false}), "")
	x.put(path, with(form, object{"version": 2, "partner_id": x.partner}), "form_partner")
}
