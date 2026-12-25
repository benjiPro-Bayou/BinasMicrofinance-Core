package app

import (
	"strings"
	"testing"
)

// Many clients go to another member of staff in one request, with the members
// of their groups, their accounts and their open applications (A2.7).
func TestClientsOfAnOfficer(t *testing.T) {
	t.Parallel()
	l := lends(t)
	list := l.people(l.bole, "Almaz", "Beza", "Chala", "Dawit")
	almaz, beza, chala, dawit := list[0].(string), list[1].(string), list[2].(string), list[3].(string)
	group := newID()
	l.put("/client-rules", with(l.read("/client-rules"), object{"group_least": 2}), "")
	l.put("/groups/"+group, object{"version": 0, "kind": "group", "name": "Abay", "office_id": l.bole, "members": []any{beza, chala}}, "")
	account := l.opens(chala, l.savingsProduct("Plain savings", object{"rate": "0"}), nil, "")
	sara, far := l.tester.employee("Sara", l.bole), l.tester.employee("Far", l.office("Piassa", "PI", "Branch", l.items("/offices?search=East")[0].(object)["id"].(string)))
	give := func(from, to string, reason string, who ...any) object {
		in := object{"to": to, "clients": who, "reason": reason}
		if from != "" {
			in["from"] = from
		}
		return in
	}
	_, code := l.newUser("deputy.bole", object{"office_id": l.bole, "roles": []any{l.as("Branch manager", object{"office_id": l.bole})}})
	deputy := l.begin("deputy.bole", code)
	manager := l.manager
	manager.second = &deputy

	manager.does("/officers/clients", give("", l.employee, "A new officer", almaz, dawit, group), "")
	application := l.asks(l.form(chala, "5000", nil))
	numbers := func() string {
		var out []string
		for _, o := range manager.items("/officers?office=" + l.bole) {
			o := o.(object)
			name := "nobody"
			if o["staff"] != nil {
				name = strings.Fields(o["staff"].(object)["name"].(string))[0]
			}
			out = append(out, name+" "+words(o["clients"], o["groups"], o["applications"]))
		}
		return strings.Join(out, ", ")
	}
	l.expect("the officers", numbers(), "nobody 0 0 0, Sara 0 0 0, Selam 4 1 1")

	manager.does("/officers/clients", give(l.employee, l.employee, "Same", dawit), "same")
	manager.does("/officers/clients", give(l.employee, far, "Another office", dawit), "other_office")
	manager.does("/officers/clients", give(sara, l.employee, "Not hers", dawit), "officer_changed")
	manager.does("/officers/clients", give(l.employee, sara, "Unknown", newID()), "not_found")
	manager.does("/officers/clients", give(l.employee, sara, " ", dawit), "field_missing")
	// A loan officer does not start this.
	l.officer.ask("GET", "/officers?office="+l.bole, nil, "not_allowed")
	manager.does("/officers/clients", give(l.employee, sara, "Selam goes to Adama", group), "")
	l.expect("after the change", numbers(), "nobody 0 0 0, Sara 2 1 1, Selam 2 0 0")
	if a := l.loan(application)["application"].(object); a["officer"].(object)["id"] != sara {
		t.Errorf("the application stays behind: %v", a["officer"])
	}
	if a := l.read("/accounts/" + account); a["account"].(object)["staff"].(object)["id"] != sara {
		t.Errorf("the account stays behind: %v", a["account"])
	}
	if got := texts(l.read("/clients/" + chala)["staff_history"], "name"); !strings.Contains(got, "Selam") || !strings.Contains(got, "Sara") {
		t.Errorf("who looked after the client before: %s", got)
	}
}

// The numbers of the branches come from the books: vault and drawers together
// are the cash of a branch (A2.8).
func TestNumbersOfTheBranches(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	overview := func(s tester) string {
		var out []string
		for _, b := range s.items("/branches/overview") {
			n := b.(object)["numbers"].(object)
			out = append(out, words(b.(object)["office"].(object)["name"], n["clients"], n["savings"], n["cash"], n["applications"], n["waiting"]))
		}
		return strings.Join(out, ", ")
	}
	want := "Bole 1 100000.00 100000.00 0 0" // 20,000 in the vault and 40,000 in each drawer
	if got := overview(x.tester); !strings.Contains(got, want) || !strings.Contains(got, "Merkato 1 100000.00 ") {
		t.Errorf("the branches: %s, want %s", got, want)
	}
	if total := x.read("/branches/overview")["total"].(object); words(total["clients"], total["savings"], total["cash"]) != "2 200000.00 100000.00" {
		t.Errorf("all branches together: %v", total)
	}
	if got := overview(*x.manager); got != want {
		t.Errorf("a manager sees the own branch: %s", got)
	}
}
