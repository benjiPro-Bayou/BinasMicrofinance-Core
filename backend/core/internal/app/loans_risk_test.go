package app

import (
	"strings"
	"testing"
)

// The figures of late loans are those of the list of the same day, and nobody
// sees more than the own offices (A2.1).
func TestLoansAtRisk(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, one := l.saver("Almaz")
	tigist, two := l.saver("Tigist")
	first := l.ready(almaz, "40000", nil)
	second := l.ready(tigist, "10000", nil)
	l.nights("2025-12-29")
	loan := l.paysOut(first, almaz, one, nil, "")
	other := l.paysOut(second, tigist, two, nil, "")
	at := "/loan-risk?currency=ETB"
	line := func(sums any) string {
		x := sums.(object)
		return words(x["loans"], x["balance"], x["late_loans"], x["late_balance"], x["past"], x["share"])
	}
	l.expect("nobody is late", line(l.read(at)["total"]), "2 50000.00 0 0.00 0.00 0.0")

	// Tigist pays, Almaz does not.
	l.nights("2026-01-29")
	l.paid(other, two, "2026-01-29", "916.80", nil, "")
	l.nights("2026-02-03")
	r := l.read(at)
	late := l.items("/loans?late=true&currency=ETB&days_to=30")
	if len(late) != 1 || late[0].(object)["id"] != loan {
		t.Fatalf("the late loans: %v", late)
	}
	total := r["total"].(object)
	if words(total["late_loans"], total["late_balance"], total["past"]) != words(1, late[0].(object)["balance"], late[0].(object)["late"]) {
		t.Errorf("the figures %v are not those of the list %v", total, late[0])
	}
	days := r["by_days"].([]any)
	if len(days) != 4 || words(days[0].(object)["from"], days[0].(object)["to"]) != "1 30" || line(days[0].(object)["sums"]) != "1 40000.00 1 40000.00 3667.20 "+total["share"].(string) || !strings.HasPrefix(line(days[1].(object)["sums"]), "0 ") {
		t.Errorf("by days: %v", days)
	}
	for _, of := range []string{"offices", "officers"} {
		list := r[of].([]any)
		if len(list) != 1 || line(list[0].(object)["sums"]) != line(total) {
			t.Errorf("%s: %v", of, list)
		}
	}
	// December and January stand as they were, and the last one is today.
	months := r["months"].([]any)
	if len(months) != 3 || line(months[0].(object)["sums"]) != "2 50000.00 0 0.00 0.00 0.0" || months[1].(object)["until"] != "2026-01-31" || line(months[2].(object)["sums"]) != line(total) {
		t.Errorf("the months: %v", months)
	}

	l.nights("2026-03-04")
	if list := l.items("/loans?late=true&days_from=31&days_to=60"); len(list) != 1 {
		t.Errorf("more than 30 days: %v", list)
	}
	if days := l.read(at)["by_days"].([]any); line(days[0].(object)["sums"]) != "1 9233.20 1 9233.20 916.80 18.8" || !strings.HasPrefix(line(days[1].(object)["sums"]), "1 40000.00 1 40000.00 ") {
		t.Errorf("by days later: %v", days)
	}
	if n := l.items("/branches/overview")[0].(object)["numbers"].(object); !strings.HasPrefix(line(n["loans"]), "2 ") {
		t.Errorf("the branch: %v", n["loans"])
	}
	far := l.office("Piassa", "PI", "Branch", l.items("/offices?search=East")[0].(object)["id"].(string))
	_, code := l.newUser("manager.far", object{"office_id": far, "roles": []any{l.as("Branch manager", object{"office_id": far})}})
	elsewhere := l.begin("manager.far", code)
	if r := elsewhere.read(at); line(r["total"]) != "0 0.00 0 0.00 0.00 0.0" || len(r["months"].([]any)) != 1 {
		t.Errorf("another branch sees %v", r)
	}
	if r := l.read(at + "&officer=" + newID()); line(r["total"]) != "0 0.00 0 0.00 0.00 0.0" {
		t.Errorf("another officer has %v", r["total"])
	}
	l.troubles(0)
}
