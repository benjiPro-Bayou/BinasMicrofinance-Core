package app

import (
	"strings"
	"testing"
)

// product adds a kind of loan and gives its key.
func (l lent) product(name string, more object) string {
	l.t.Helper()
	return l.add("/products/loan", name, with(l.loanTerms(), with(object{"changeable": true, "amount_most": "900000"}, more)), object{"date": "2025-12-24", "amount": "40000"})
}

// closes pays a loan back whole.
func (l lent) closes(loan, account string) {
	l.t.Helper()
	end := l.read("/loans/" + loan + "/payment?what=close")["close"].(string)
	l.deposits(account, end, nil, "")
	l.paid(loan, account, l.businessDate(), end, object{"what": "close"}, "")
	if got := l.stands(loan); !strings.HasPrefix(got, "closed 0.00 0.00 0 ") {
		l.t.Errorf("paid back: %s", got)
	}
}

// Each kind of loan is copied, changed and tested, and has one full life: asked
// for, approved, paid out, paid, late and closed (A12.1).
func TestTheLifeOfEachKindOfLoan(t *testing.T) {
	t.Parallel()
	l := pays(t)
	gold := l.add("/risk-rules/collateral_type", "Gold", object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "1000", "share": "80"}, object{"quantity": "10"})
	kinds := []struct {
		kind, client string
		product, ask object
		late         string // on 2 February
	}{
		{"micro", "Almaz", object{"every": 1, "unit": "weeks", "amount_least": "500"}, nil, ""},
		{"business", "Tigist", nil, nil, ""},
		// Seed is paid back after the harvest: only interest for five months.
		{"agriculture", "Hana", object{"grace_principal": 5}, nil, "600.00"},
		{"personal", "Dina", object{"method": "flat"}, nil, ""},
		{"salary", "Naomi", object{"from_pay": true}, object{"employer": "Company 7"}, ""},
		// Nothing is paid while the client studies.
		{"education", "Marta", object{"grace_principal": 3, "grace_interest": 3}, nil, "0.00"},
		{"housing", "Liya", object{"count_most": 60, "count_usual": 36}, nil, ""},
		{"vehicle", "Bethel", object{"down_payment": true, "down_payment_percent": "20"}, nil, ""},
		{"secured", "Aster", object{"security_percent": "100"}, nil, ""},
		{"staff", "Rahel", object{"from_pay": true}, object{"employer": "Binas"}, ""},
	}
	type life struct{ loan, account string }
	all := map[string]life{}
	ids := map[string][2]string{}
	accounts := map[string]string{}
	for _, k := range kinds {
		more := with(object{"loan_type": k.kind}, k.product)
		product := l.product(k.client+" loan", more)
		var client string
		if k.kind == "staff" {
			client = l.registers(person(l.bole, k.client, "Of "+k.client, "0911777888", object{"person": object{"first_name": k.client, "last_name": "Of " + k.client, "born_on": "1990-05-14", "gender": "Female", "employee_id": l.employee}}))
			accounts[k.kind] = l.opens(client, l.savings, nil, "")
			l.deposits(accounts[k.kind], "100", nil, "")
		} else {
			client, accounts[k.kind] = l.saver(k.client)
		}
		ask := with(object{"product_id": product}, k.ask)
		if k.kind == "secured" {
			chain := newID()
			l.approves(l.asks(l.form(client, "20000", ask)), "security_missing") // nothing before the security is there (A12.7)
			l.officer.put("/clients/"+client+"/collateral/"+chain, object{"version": 0, "type_id": gold, "name": "Gold chain", "quantity": "50", "files": []any{}, "status": "here"}, "")
			ask["security"] = []object{{"client_id": client, "item_id": chain, "amount": "20000"}}
		}
		if k.kind == "salary" {
			l.approves(l.asks(l.form(client, "20000", object{"product_id": product})), "employer_missing")
		}
		ids[k.kind] = [2]string{l.ready(client, "20000", ask), client}
	}
	// A staff loan is only for staff, and a group loan only for groups.
	other := l.people(l.bole, "Nardos")[0].(string)
	for _, kind := range []string{"staff", "group"} {
		product := l.product(kind+" only", object{"loan_type": kind})
		l.approves(l.asks(l.form(other, "20000", object{"product_id": product})), "kind_of_loan")
	}
	l.nights("2025-12-29")
	for _, k := range kinds {
		all[k.kind] = life{l.paysOut(ids[k.kind][0], ids[k.kind][1], accounts[k.kind], nil, ""), accounts[k.kind]}
	}
	l.loansFit()
	l.nights("2026-02-02")
	for _, k := range kinds {
		x := l.read("/loans/" + all[k.kind].loan)
		late := x["loan"].(object)["late"].(string)
		if (late == "0.00") != (k.late == "0.00") {
			t.Errorf("%s: %s is late", k.kind, late)
		}
		if (k.kind == "salary" || k.kind == "staff") && x["employer"] != k.ask["employer"] {
			t.Errorf("the loan from pay shows the employer %v (A12.4)", x["employer"])
		}
		if k.kind == "micro" {
			// Paid each week: with the late money goes the payment of today.
			late = l.read("/loans/" + all[k.kind].loan + "/payment?what=pay")["due"].(object)["total"].(string)
		}
		if late != "0.00" {
			l.deposits(all[k.kind].account, "5000", nil, "")
			l.paid(all[k.kind].loan, all[k.kind].account, "2026-02-02", late, nil, "")
			if got := l.read("/loans/" + all[k.kind].loan)["loan"].(object)["late"]; got != "0.00" {
				t.Errorf("%s: %v is late after the payment", k.kind, got)
			}
		}
	}
	l.loansFit()
	for _, k := range kinds {
		l.closes(all[k.kind].loan, all[k.kind].account)
	}
	l.nights("2026-02-03")
	l.loansFit()
	l.troubles(0)
}

// Three members have a loan, and one of them does not pay (A12.2).
func TestAMemberWhoDoesNotPay(t *testing.T) {
	t.Parallel()
	l := pays(t)
	product := l.product("Solidarity loan", object{"loan_type": "group"})
	var members, savings []string
	list := []object{}
	for _, name := range []string{"Almaz", "Tigist", "Hana"} {
		m, account := l.saver(name)
		members, savings = append(members, m), append(savings, account)
		list = append(list, object{"client_id": m, "amount": "10000", "income": "30000"})
	}
	group := l.group(l.bole, "Abeba", []any{members[0], members[1], members[2]}, nil)
	id := l.asks(l.form(group, "", object{"product_id": product, "members": list}))
	l.approves(id, "")
	for _, m := range members {
		l.accepts(id, m, nil, "")
	}
	l.nights("2025-12-29")
	var loans []string
	for n, m := range members {
		loans = append(loans, l.paysOut(id, m, savings[n], nil, ""))
	}
	l.nights("2026-01-29")
	due := l.read("/loans/" + loans[0])["loan"].(object)["next_amount"].(string)
	l.nights("2026-02-02")
	for n := range 2 {
		l.paid(loans[n], savings[n], "2026-01-29", due, nil, "")
	}
	late := l.items("/loans?late=true&client=" + group)
	if len(late) != 1 {
		t.Fatalf("late in the group: %v", late)
	}
	if x := late[0].(object); x["id"] != loans[2] || x["client"].(object)["id"] != members[2] || words(x["late"], x["late_days"]) != due+" 4" {
		t.Errorf("the member who does not pay: %v", x)
	}
	if len(l.items("/loans?client="+group)) != 3 {
		t.Error("the group does not show the loans of all members")
	}
	l.changes("POST", group, "/members", object{"add": []any{}, "remove": []any{members[2]}, "reason": "Moves"}, "group_loan_open")
	// Another member pays for her.
	l.does("/loans/"+loans[2]+"/payments", object{"version": l.read("/loans/" + loans[2])["version"], "what": "pay", "on": "2026-02-02", "amount": due, "account_id": savings[0]}, "savings_wrong")
	l.paid(loans[2], savings[2], "2026-02-02", due, nil, "")
	if len(l.items("/loans?late=true&client="+group)) != 0 {
		t.Error("somebody is still late")
	}
	for n := range loans {
		l.closes(loans[n], savings[n])
	}
	l.loansFit()
	l.troubles(0)
}

// The next step of a loan is open only after the one before went well (A12.2).
func TestALoanInSteps(t *testing.T) {
	t.Parallel()
	l := pays(t)
	product := l.product("Step loan", object{"loan_type": "micro", "counts_in_cycle": true, "cycles": []object{{"from": 1, "amount_most": "10000"}, {"from": 2, "amount_most": "20000"}}})
	step := object{"product_id": product}
	good, first := l.saver("Almaz")
	bad, second := l.saver("Tigist")
	l.approves(l.asks(l.form(good, "10001", step)), "above_cycle")
	one, two := l.ready(good, "10000", step), l.ready(bad, "10000", step)
	l.nights("2025-12-29")
	well, late := l.paysOut(one, good, first, nil, ""), l.paysOut(two, bad, second, nil, "")
	l.approves(l.asks(l.form(good, "20000", with(step, object{"payout_on": "2026-01-10"}))), "above_cycle") // it still runs
	l.closes(well, first)
	next := with(step, object{"payout_on": "2026-03-10"})
	l.nights("2026-03-04") // more than 30 days after the first payment
	l.closes(late, second)
	l.payout = "2026-03-10"
	l.ready(good, "20000", next)
	l.approves(l.asks(l.form(good, "20001", next)), "above_cycle")
	l.approves(l.asks(l.form(bad, "20000", next)), "above_cycle")
	l.approves(l.asks(l.form(bad, "10000", next)), "")
	l.troubles(0)
}

// The credit bureau is asked only when the client agreed, and its answer stays
// with the application (A5.11).
func TestTheYesForTheCreditBureau(t *testing.T) {
	t.Parallel()
	l := pays(t)
	product := l.product("Checked loan", object{"bureau_check": true})
	almaz, _ := l.saver("Almaz")
	form := func(more object) object {
		return l.form(almaz, "", object{"product_id": product, "members": []object{with(object{"client_id": almaz, "amount": "20000", "income": "30000"}, more)}})
	}
	l.approves(l.asks(form(nil)), "consent_missing")
	for expected, more := range map[string]object{
		"consent_missing": {"bureau_asked_on": "2025-12-24", "bureau_says": "No other loans"},
		"field_missing":   {"bureau_agreed_on": "2025-12-23", "bureau_says": "No other loans"},
		"date_wrong":      {"bureau_agreed_on": "2025-12-25"},
	} {
		l.officer.put("/loan-applications/"+newID(), form(more), expected)
	}
	l.officer.put("/loan-applications/"+newID(), form(object{"bureau_agreed_on": "2025-12-23", "bureau_asked_on": "2025-12-22", "bureau_says": "No other loans"}), "date_wrong")
	l.officer.put("/loan-applications/"+newID(), form(object{"bureau_agreed_on": "2025-12-23", "bureau_asked_on": "2025-12-24"}), "field_missing")
	id := l.asks(form(object{"bureau_agreed_on": "2025-12-23"}))
	l.officer.put("/loan-applications/"+id, with(form(object{"bureau_agreed_on": "2025-12-23", "bureau_asked_on": "2025-12-24", "bureau_says": "One loan, paid well"}), object{"version": l.loan(id)["version"]}), "")
	l.approves(id, "")
	m := l.loan(id)["members"].([]any)[0].(object)
	if words(m["bureau_agreed_on"], m["bureau_asked_on"], m["bureau_says"]) != "2025-12-23 2025-12-24 One loan, paid well" {
		t.Errorf("what stays with the application: %v", m)
	}
	if n := l.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE new_values::text LIKE '%One loan, paid well%'`); n == 0 {
		t.Error("the answer is not in the audit trail")
	}
}
