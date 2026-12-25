package app

import (
	"strings"
	"testing"
)

// gave shows a sheet: each client with what was due, given and booked.
func gave(sheet object) string {
	var out []string
	for _, v := range sheet["clients"].([]any) {
		c := v.(object)
		text := c["client"].(object)["name"].(string) + " " + words(c["came"])
		for _, l := range c["loans"].([]any) {
			l := l.(object)
			text += " loan " + words(l["due"], l["paid"], l["payment"] != nil)
		}
		for _, a := range c["savings"].([]any) {
			a := a.(object)
			text += " saves " + words(a["paid"], a["payment"] != nil)
		}
		out = append(out, text)
	}
	return strings.Join(out, "; ")
}

func TestCollectionSheets(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	l, away, loan, other := x.borrows()
	others := x.people(x.bole, "Tigist", "Zema")
	tigist, zema := others[0], others[1]
	selam := x.group(x.bole, "Selam", []any{x.marta, tigist, zema}, nil)
	center := newID()
	x.put("/groups/"+center, object{"version": 0, "kind": "center", "name": "Merkato center", "office_id": x.bole, "members": []any{selam}}, "")
	next := x.read("/loans/" + loan)["loan"].(object)

	// What is to be collected: today nothing yet, on the day of the first
	// payment that one.
	start := l.officer.read("/collection-sheets/start?group=" + selam)
	if words(start["day"], start["currency"], start["cash_step"], start["office"].(object)["name"]) != "2026-12-24 ETB 0.05 Bole" || gave(start) != "Marta Of Marta <nil> loan 0.00 <nil> false saves <nil> false; Tigist Of Tigist <nil>; Zema Of Zema <nil>" {
		t.Errorf("today: %v", start)
	}
	due := next["next_amount"].(string)
	if later := l.officer.read("/collection-sheets/start?group=" + center + "&day=" + next["next_on"].(string)); gave(later) != "Marta Of Marta <nil> loan "+due+" <nil> false saves <nil> false; Tigist Of Tigist <nil>; Zema Of Zema <nil>" {
		t.Errorf("on the day of the first payment: %v", later)
	}
	if clients := l.officer.read("/collection-sheets/start?officer=" + l.employee + "&day=" + next["next_on"].(string)); gave(clients) != "Marta Of Marta <nil> loan "+due+" <nil> false saves <nil> false" {
		t.Errorf("the clients of the officer: %v", clients)
	}
	if none := l.officer.read("/collection-sheets/start?officer=" + l.employee)["clients"].([]any); len(none) != 0 {
		t.Errorf("nothing is due today: %v", none)
	}
	l.officer.ask("GET", "/collection-sheets/start", nil, "field_missing")
	l.officer.ask("GET", "/collection-sheets/start?officer="+newID(), nil, "not_found")

	line := func(client any, what, id, amount string) object {
		return object{"client_id": client, what: id, "amount": amount}
	}
	came := []object{{"client_id": x.marta, "group_id": selam, "came": "late"}, {"client_id": tigist, "group_id": selam, "came": "absent"}, {"client_id": zema, "group_id": selam, "came": "present"}}
	form := object{"version": 0, "group_id": selam, "day": "2026-12-24", "currency": "ETB", "note": "In the hall", "came": came,
		"lines": []object{line(x.marta, "loan_id", loan, "4000"), line(x.marta, "account_id", x.savings, "250.50")}}
	id := newID()
	at := "/collection-sheets/" + id
	for refused, change := range map[string]object{
		"not_member":     {"lines": []object{line(x.yonas, "loan_id", other, "10")}},
		"not_found":      {"lines": []object{line(tigist, "loan_id", loan, "10")}},
		"too_much":       {"lines": []object{line(x.marta, "loan_id", loan, "90000")}},
		"cash_step":      {"lines": []object{line(x.marta, "loan_id", loan, "10.01")}},
		"twice":          {"lines": []object{line(x.marta, "loan_id", loan, "10"), line(x.marta, "loan_id", loan, "10")}},
		"field_missing":  {"lines": []object{{"client_id": x.marta, "amount": "10"}}},
		"field_wrong":    {"day": "2026-12-25"},
		"member_missing": {"came": came[:1]},
	} {
		l.officer.put(at, with(form, change), refused)
	}
	l.officer.put(at, with(form, object{"lines": []object{line(x.marta, "account_id", x.savings, "0")}}), "field_wrong")
	l.officer.put(at, with(form, object{"day": "2026-12-16"}), "field_wrong")

	// The officer writes the sheet. No money moves.
	stood, saved, drawer := l.stands(loan), x.money(x.savings), cashAt(x.abel)
	l.officer.put(at, form, "")
	l.officer.put("/collection-sheets/"+newID(), form, "sheet_there")
	l.officer.put(at, form, "changed_meanwhile")
	if got := l.officer.read(at); got["own"] != true || words(got["sheet"].(object)["loans"], got["sheet"].(object)["savings"], got["sheet"].(object)["total"], got["sheet"].(object)["state"], got["sheet"].(object)["group"].(object)["name"]) != "4000.00 250.50 4250.50 open Selam" ||
		gave(got) != "Marta Of Marta late loan 0.00 4000.00 false saves 250.50 false; Tigist Of Tigist absent; Zema Of Zema present" {
		t.Errorf("the sheet: %v", got)
	}
	if words(l.stands(loan), x.money(x.savings), cashAt(x.abel)) != words(stood, saved, drawer) {
		t.Error("the sheet moved money")
	}

	// The teller counts, and gives the sheet back when it does not fit.
	x.abel.does(at+"/cash", object{"version": 1, "cash": "4250"}, "cash_differs")
	away.officer.does(at+"/end", object{"version": 1, "reason": "x"}, "outside_office")
	x.abel.does(at+"/return", object{"version": 1, "reason": "50 cents are missing"}, "")
	x.abel.does(at+"/cash", object{"version": 2, "cash": "4250.50"}, "sheet_over")
	if got := l.officer.items("/collection-sheets?mine=true&state=returned"); len(got) != 1 || got[0].(object)["reason"] != "50 cents are missing" {
		t.Errorf("given back: %v", got)
	}
	form["version"] = 2
	form["lines"] = []object{line(x.marta, "loan_id", loan, "4000"), line(x.marta, "account_id", x.savings, "250")}
	l.officer.put(at, form, "")
	x.does(at+"/cash", object{"version": 3, "cash": "4250"}, "no_open_drawer")

	// All lines are booked together, each with its receipt.
	x.abel.does(at+"/cash", object{"version": 3, "cash": "4250.00"}, "")
	x.abel.does(at+"/cash", object{"version": 4, "cash": "4250.00"}, "sheet_over")
	got := x.abel.read(at)
	if words(got["own"], got["sheet"].(object)["state"], got["sheet"].(object)["received_by"] != nil) != "false received true" || gave(got) != "Marta Of Marta late loan 0.00 4000.00 true saves 250.00 true; Tigist Of Tigist absent; Zema Of Zema present" {
		t.Errorf("received: %v", got)
	}
	same(t, "the drawer", cashAt(x.abel), "44250.00")
	same(t, "the savings", x.money(x.savings), strings.ReplaceAll(saved, "140000.00", "140250.00"))
	paid := got["clients"].([]any)[0].(object)["loans"].([]any)[0].(object)
	if p := x.abel.read("/counter/payments/" + paid["payment"].(string)); words(p["kind"], p["amount"], p["cash"], p["note"]) != "loan 4000.00 true Collection sheet of 2026-12-24" || p["person"] == nil {
		t.Errorf("the payment: %v", p)
	}
	l.loansFit()
	x.balanced()
	if m := l.officer.read("/groups/" + selam + "/meetings/2026-12-24"); words(texts(m["members"], "name"), texts(m["members"], "came")) != "Marta Of Marta, Tigist Of Tigist, Zema Of Zema late, absent, present" {
		t.Errorf("who came: %v", m)
	}

	// A new sheet for the same day; the list of who came is there already.
	second := "/collection-sheets/" + newID()
	form["version"] = 0
	l.officer.put(second, form, "meeting_there")
	form["came"] = []object{}
	l.officer.put(second, form, "")
	l.officer.does(second+"/end", object{"version": 1, "reason": "Written twice"}, "")
	l.officer.put(second, with(form, object{"version": 2}), "sheet_over")

	// One line that is refused stops all of them, and says whose it is.
	third := "/collection-sheets/" + newID()
	l.officer.put(third, object{"version": 0, "officer_id": l.employee, "day": "2026-12-23", "currency": "ETB", "came": []object{},
		"lines": []object{line(x.marta, "account_id", x.savings, "100"), line(x.marta, "loan_id", loan, "30000")}}, "")
	x.abel.does("/counter/loans", object{"loan_id": loan, "what": "pay", "amount": "20000"}, "")
	saved, drawer = x.money(x.savings), cashAt(x.abel)
	if a := x.abel.does(third+"/cash", object{"version": 1, "cash": "30100"}, "line_refused"); !strings.HasPrefix(words(a["message"]), "Marta Of Marta, loan ") {
		t.Errorf("refused: %v", a)
	}
	if words(x.money(x.savings), cashAt(x.abel)) != words(saved, drawer) {
		t.Error("half of a sheet was booked")
	}
	if all := x.items("/collection-sheets?below=" + x.bole); texts(all, "state") != "open, ended, received" {
		t.Errorf("the sheets: %v", all)
	}
	if n := len(away.officer.items("/collection-sheets")); n != 0 {
		t.Errorf("another branch sees %d sheets", n)
	}
}
