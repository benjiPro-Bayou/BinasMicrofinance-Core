package app

import (
	"strings"
	"testing"

	"binascore.local/backend/platform/config"
)

// lent is an institution that can pay loans out: with a savings product, and a
// person who did not ask for the yes.
type lent struct {
	lending
	savings, open string
}

func pays(t *testing.T, also ...func(*config.Config)) lent {
	t.Helper()
	l := lent{lending: lendsSince(t, "2025-12-24", "2025-12-29", "2025-07-07", also...)}
	l.noLevelAmounts()
	l.savings = l.savingsProduct("Everyday", object{"rate": "0"})
	return l
}

// saver is a client with an open savings account.
func (l lent) saver(name string) (client, account string) {
	l.t.Helper()
	client = l.people(l.bole, name)[0].(string)
	account = l.opens(client, l.savings, nil, "")
	l.deposits(account, "100", nil, "")
	return client, account
}

// ready makes an application that the client accepted.
func (l lent) ready(client, amount string, more object) string {
	l.t.Helper()
	id := l.asks(l.form(client, amount, more))
	l.approves(id, "")
	l.accepts(id, client, nil, "")
	return id
}

func (l lent) paysOut(id, client, account string, more object, expected string) string {
	l.t.Helper()
	loan := newID()
	l.does("/loan-applications/"+id+"/payout", object{"version": l.loan(id)["version"], "members": []object{with(object{"client_id": client, "loan_id": loan, "account_id": account, "later": []any{}}, more)}}, expected)
	return loan
}

// lendsTo does everything from the question to the money.
func (l lent) lendsTo(client, account, amount string, more object) string {
	l.t.Helper()
	id := l.ready(client, amount, more)
	l.nights("2025-12-29")
	return l.paysOut(id, client, account, nil, "")
}

// stands gives a loan as one line.
func (l lent) stands(id string) string {
	l.t.Helper()
	a := l.read("/loans/" + id)
	x := a["loan"].(object)
	return words(x["status"], x["balance"], x["late"], x["late_days"], x["next_on"], x["next_amount"], a["accrued"])
}

// loansFit compares the loans with the ledger: what each one says is booked,
// and what all of them together have on the accounts that only loans use.
func (l lent) loansFit() {
	l.t.Helper()
	l.balanced()
	if n := l.copy.db.Count(l.t, `SELECT count(*) FROM loans.account a JOIN ledger.customer_account c ON c.id = a.id
		WHERE abs(c.balance) <> a.principal OR a.principal <> -coalesce((a.booked ->> a.control_id::text)::numeric, 0) OR c.office_id <> a.office_id OR (c.status = 'closed') <> (a.status <> 'active')
			OR a.principal <> coalesce((SELECT m.balance FROM loans.movement m WHERE m.loan_id = a.id ORDER BY m.id DESC LIMIT 1), 0)
			OR a.principal <> -coalesce((SELECT sum(m.principal) FROM loans.movement m WHERE m.loan_id = a.id), 0)`); n > 0 {
		l.t.Errorf("%d loans have another balance than the ledger or their movements", n)
	}
	if n := l.copy.db.Count(l.t, `
		WITH booked AS (SELECT a.office_id, b.key::uuid AS account, sum(b.value::numeric) AS sum FROM loans.account a, jsonb_each_text(a.booked) b GROUP BY 1, 2),
			books AS (SELECT l.office_id, l.account_id AS account, sum(l.credit - l.debit) AS sum FROM ledger.line l GROUP BY 1, 2)
		SELECT count(*) FROM ledger.account x CROSS JOIN organisation.office o LEFT JOIN booked b ON b.account = x.id AND b.office_id = o.id LEFT JOIN books k ON k.account = x.id AND k.office_id = o.id
		WHERE x.code IN ('12100', '13100', '13200', '13300', '21800', '41100', '41400') AND coalesce(b.sum, 0) <> coalesce(k.sum, 0)`); n > 0 {
		l.t.Errorf("%d accounts of the ledger have something else than the loans say", n)
	}
}

func TestPayingALoanOut(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, other := l.saver("Tigist")
	id := l.ready(almaz, "40000", nil)
	at := "/loan-applications/" + id

	if p := l.read(at + "/payout"); !strings.Contains(words(p["problem"]), "2025-12-29") {
		t.Errorf("before the day: %v", p)
	}
	l.paysOut(id, almaz, account, nil, "payout_early")
	l.nights("2025-12-29")
	p := l.read(at + "/payout")
	m := p["members"].([]any)[0].(object)
	if p["problem"] != nil || words(m["amount"], m["gets"], m["first_on"], len(m["accounts"].([]any)), p["parts_most"]) != "40000.00 40000.00 2026-01-29 1 1" {
		t.Errorf("what is paid out: %v", p)
	}
	// Who asked for the yes does not pay out, and the money goes to the client.
	l.officer.does(at+"/payout", object{"version": l.loan(id)["version"], "members": []object{{"client_id": almaz, "loan_id": newID(), "account_id": account, "later": []any{}}}}, "same_person")
	l.paysOut(id, almaz, other, nil, "savings_wrong")
	l.paysOut(id, tigist, other, nil, "not_a_member")
	l.paysOut(id, almaz, account, object{"later": []object{{"on": "2026-02-01", "amount": "10000"}}}, "too_many_parts")
	loan := l.paysOut(id, almaz, account, nil, "")
	if got := l.money(account); got != "40100.00 40100.00" {
		t.Errorf("the savings: %s", got)
	}
	if got := l.stands(loan); got != "active 40000.00 0.00 0 2026-01-29 3667.20 0.00" {
		t.Errorf("the new loan: %s", got)
	}
	if a := l.loan(id); a["application"].(object)["stage"] != "paid" {
		t.Errorf("the application: %v", a["application"])
	}
	l.paysOut(id, almaz, account, nil, "loan_stage_wrong")
	if got := l.moved(account); !strings.HasPrefix(got, "loan 40000.00 2025-12-29") {
		t.Errorf("the movements of the savings: %s", got)
	}
	l.loansFit()

	// The day end: 18% on 40,000 is 600 for a month of 30 days.
	l.nights("2025-12-30")
	l.loansFit()
	l.nights("2026-01-29")
	if got := l.stands(loan); got != "active 40000.00 0.00 0 2026-02-26 3667.20 0.00" && !strings.HasPrefix(got, "active 40000.00 0.00 0 2026-0") {
		t.Errorf("on the day of the payment: %s", got)
	}
	l.nights("2026-02-03")
	a := l.read("/loans/" + loan)
	if x := a["loan"].(object); words(x["late"], x["late_days"]) != "3667.20 5" || a["late"].(object)["interest"] != "600.00" {
		t.Errorf("five days late: %v", a["loan"])
	}
	if list := l.items("/loans?late=true"); len(list) != 1 || words(list[0].(object)["late_days"]) != "5" {
		t.Errorf("the late loans: %v", list)
	}
	if list := l.items("/loans?client=" + tigist); len(list) != 0 {
		t.Errorf("loans of somebody else: %v", list)
	}
	if list := l.items("/loans/" + loan + "/movements"); len(list) != 1 || list[0].(object)["kind"] != "payout" || list[0].(object)["balance"] != "40000.00" {
		t.Errorf("the movements: %v", list)
	}
	number := a["loan"].(object)["number"].(string)
	if list := l.items("/loans?search=" + number); len(list) != 1 {
		t.Errorf("found by the number %s: %v", number, list)
	}
	l.loansFit()
	l.troubles(0)
}

func TestFeesTaxesAndPenaltiesOfALoan(t *testing.T) {
	t.Parallel()
	l := pays(t)
	vat := l.tax("VAT", "15")
	of := func(name, when string, more object) string {
		return l.add("/prices/charge", name, with(object{"applies_to": "loan", "currency": "ETB", "loan_when": when, "type": "flat", "paid_by": "regular", "tax_group": vat}, more), object{"amount": "1000"})
	}
	list := []string{of("Processing fee", "disbursal", object{"type": "amount", "percent": "1"}), of("Insurance", "installment", object{"amount": "10"}), of("Late fee", "overdue", object{"amount": "50", "penalty": true})}
	books := map[string]string{"apart loan": "accrual", "deducted loan": "accrual", "added loan": "accrual", "cash loan": "cash", "upfront loan": "upfront"}
	costly := func(name string, more object) string {
		terms := with(ruleTerms(), more)
		for _, own := range []string{"penalty_rate", "penalty_on", "penalty_most", "penalty_after"} {
			delete(terms, own)
		}
		rule := l.add("/prices/calculation_rule", name, terms, object{"amount": "40000", "count": 12, "every": 1, "unit": "months", "rate": "18", "date": "2025-12-24"})
		loan := with(l.loanTerms(), object{"by_rule": true, "calculation_rule": rule, "charges": list, "method_accounting": books[name]})
		for _, own := range []string{"amortization", "method", "calculated", "days_year", "days_month", "schedule", "order", "extra_money"} {
			delete(loan, own)
		}
		return l.add("/products/loan", name, loan, object{"date": "2025-12-24", "amount": "40000"})
	}
	want := map[string]string{"apart": "39640.00", "deducted": "39640.00", "added": "40100.00"}
	loans := map[string]string{}
	apply := map[string][3]string{}
	for how := range want {
		client, account := l.saver(map[string]string{"apart": "Almaz", "deducted": "Tigist", "added": "Hana"}[how])
		product := costly(how+" loan", object{"fees_from": how})
		apply[how] = [3]string{l.ready(client, "40000", object{"product_id": product}), client, account}
	}
	cash := costly("cash loan", object{})
	client, account := l.saver("Sara")
	apply["cash"] = [3]string{l.ready(client, "40000", object{"product_id": cash}), client, account}
	upfront := costly("upfront loan", object{})
	client, account = l.saver("Ruth")
	apply["upfront"] = [3]string{l.ready(client, "40000", object{"product_id": upfront}), client, account}
	l.nights("2025-12-29")
	for how, x := range apply {
		loans[how] = l.paysOut(x[0], x[1], x[2], nil, "")
		if money, there := want[how]; there && l.money(x[2]) != money+" "+money {
			t.Errorf("%s: %s", how, l.money(x[2]))
		}
	}
	if got := l.stands(loans["added"]); !strings.HasPrefix(got, "active 40460.00 ") {
		t.Errorf("the fee in the loan: %s", got)
	}
	l.loansFit()
	l.nights("2026-02-02")
	l.loansFit()
	for how, id := range loans {
		a := l.read("/loans/" + id)
		late := a["late"].(object)
		if words(late["fees"], late["penalties"], late["tax"]) != "10.00 50.00 9.00" {
			t.Errorf("%s: what is late: %v", how, late)
		}
	}
	l.troubles(0)
}

func TestGivingALoanBack(t *testing.T) {
	t.Parallel()
	l := pays(t)
	fee := l.add("/prices/charge", "Processing fee", object{"applies_to": "loan", "currency": "ETB", "loan_when": "disbursal", "type": "amount", "percent": "1", "paid_by": "regular", "tax_group": l.tax("VAT", "15")}, object{"amount": "1000"})
	product := l.add("/products/loan", "Loan with a fee", with(l.loanTerms(), object{"charges": []string{fee}}), object{"date": "2025-12-24", "amount": "40000"})
	client, account := l.saver("Almaz")
	loan := l.lendsTo(client, account, "40000", object{"product_id": product})
	l.nights("2025-12-31")
	if a := l.read("/loans/" + loan); a["cancel_until"] != "2026-01-01" {
		t.Errorf("can be given back until %v", a["cancel_until"])
	}
	back := func(expected string) {
		t.Helper()
		l.does("/loans/"+loan+"/cancel", object{"version": l.read("/loans/" + loan)["version"], "reason": "Does not need it"}, expected)
	}
	l.withdraws(account, "1000", nil, "")
	back("not_enough_money")
	l.deposits(account, "1000", nil, "")
	back("")
	if got := l.money(account); got != "100.00 100.00" {
		t.Errorf("the savings after it: %s", got)
	}
	if got := l.stands(loan); !strings.HasPrefix(got, "cancelled 0.00 0.00 0") {
		t.Errorf("the loan after it: %s", got)
	}
	back("loan_over")
	l.loansFit()
	if n := l.copy.db.Count(t, `SELECT count(*) FROM (SELECT FROM ledger.line l JOIN ledger.account a ON a.id = l.account_id WHERE a.code IN ('41200', '22900', '41100') GROUP BY a.id HAVING sum(l.debit) <> sum(l.credit)) x`); n != 0 {
		t.Errorf("%d accounts keep something of a loan that never was", n)
	}
	l.payout = "2025-12-31"
	id := l.ready(client, "40000", object{"product_id": product})
	loan = l.paysOut(id, client, account, nil, "")
	l.nights("2026-01-04")
	back("days_over")
	l.nights("2026-01-05")
	l.loansFit()
}

func TestALoanInParts(t *testing.T) {
	t.Parallel()
	l := pays(t)
	fee := l.add("/prices/charge", "Visit of the building", object{"applies_to": "loan", "currency": "ETB", "loan_when": "tranche", "type": "flat", "amount": "200", "paid_by": "regular"}, object{"amount": "1000"})
	product := l.add("/products/loan", "Building loan", with(l.loanTerms(), object{"tranches": true, "tranches_most": 3, "charges": []string{fee}}), object{"date": "2025-12-24", "amount": "40000"})
	client, account := l.saver("Almaz")
	id := l.ready(client, "60000", object{"product_id": product})
	l.nights("2025-12-29")
	later := func(list ...string) object {
		out := []object{}
		for n := 0; n < len(list); n += 2 {
			out = append(out, object{"on": list[n], "amount": list[n+1]})
		}
		return object{"later": out}
	}
	l.paysOut(id, client, account, later("2026-02-15", "20000", "2026-02-01", "20000"), "date_wrong")
	l.paysOut(id, client, account, later("2026-02-15", "20000", "2027-02-01", "20000"), "date_wrong")
	l.paysOut(id, client, account, later("2026-02-15", "40000", "2026-03-15", "20000"), "above_loan")
	l.paysOut(id, client, account, later("2026-02-15", "1", "2026-03-15", "1", "2026-04-15", "1"), "too_many_parts")
	loan := l.paysOut(id, client, account, later("2026-01-10", "20000", "2026-03-15", "20000"), "")
	if got := l.stands(loan); !strings.HasPrefix(got, "active 20000.00 0.00 0 2026-01-29 ") || l.money(account) != "20100.00 20100.00" {
		t.Errorf("the first part: %s, %s", got, l.money(account))
	}
	l.expect("possible debts", possibleSums(l.read("/possible-debts/sums?currency=ETB&until=2025-12-30&compare_until=2025-12-28")), "guarantee 0 0.00 0.00 0.00; letter_of_credit 0 0.00 0.00 0.00; credit_line 0 0.00 0.00 0.00; loan_parts 1 40000.00 0.00; total 40000.00 0.00")
	l.nights("2026-01-13")
	l.loansFit()
	walls := picture()
	part := func(number int, what, expected string) {
		t.Helper()
		l.does("/loans/"+loan+"/parts", object{"version": l.read("/loans/" + loan)["version"], "number": number, "what": what, "note": "The walls stand", "files": []any{l.upload("walls.png", walls, "")}}, expected)
	}
	part(3, "pay", "part_wrong")
	part(2, "pay", "")
	if got := l.stands(loan); !strings.HasPrefix(got, "active 40000.00 ") || l.money(account) != "39900.00 39900.00" {
		t.Errorf("the second part: %s, %s", got, l.money(account))
	}
	l.loansFit()
	l.nights("2026-01-30")
	part(3, "pay", "loan_late")
	part(3, "drop", "")
	a := l.read("/loans/" + loan)
	if a["to_come"] != "0.00" || texts(a["parts"], "status") != "paid, paid, dropped" || a["charged"].(object)["principal"] != "40000.00" {
		t.Errorf("without the last part: %v %v", a["parts"], a["charged"])
	}
	photo := a["parts"].([]any)[1].(object)["files"].([]any)[0].(object)["id"].(string)
	if code, got := l.file("GET", "/loans/"+loan+"/files/"+photo, ""); code != 200 || got != walls {
		t.Errorf("the photo of a part: %d", code)
	}
	if code, _ := l.file("GET", "/loans/"+loan+"/files/"+newID(), ""); code != 404 {
		t.Errorf("a photo of something else: %d", code)
	}
	l.nights("2026-02-02")
	l.loansFit()
	l.troubles(0)
}

func TestALoanOfAGroupIsPaidOut(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, _ := l.saver("Tigist")
	hana, _ := l.saver("Hana")
	group := l.group(l.bole, "Abeba", []any{almaz, tigist, hana}, nil)
	list := []object{{"client_id": almaz, "amount": "10000", "income": "30000"}, {"client_id": tigist, "amount": "20000", "income": "30000"}, {"client_id": hana, "amount": "30000", "income": "30000"}}
	id := l.asks(l.form(group, "", object{"members": list}))
	l.approves(id, "")
	for _, m := range []string{almaz, tigist, hana} {
		l.accepts(id, m, nil, "")
	}
	l.nights("2025-12-29")
	one := l.paysOut(id, almaz, account, nil, "")
	if a := l.loan(id); a["application"].(object)["stage"] != "ready" {
		t.Errorf("one of three is paid: %v", a["application"])
	}
	l.paysOut(id, almaz, account, nil, "loan_paid_out")
	l.accepts(id, almaz, object{"answer": "no"}, "loan_paid_out")
	l.officer.does("/loan-applications/"+id+"/end", object{"version": l.loan(id)["version"], "how": "withdrawn", "reason": "Moves"}, "loan_paid_out")
	l.goes(id, "checks", object{"reason": "Once more"}, "loan_paid_out")
	l.changes("POST", group, "/members", object{"add": []any{}, "remove": []any{almaz}, "reason": "Moves"}, "group_loan")
	l.accepts(id, tigist, object{"answer": "no"}, "")
	l.accepts(id, hana, object{"answer": "no"}, "")
	if a := l.loan(id); a["application"].(object)["stage"] != "paid" {
		t.Errorf("nobody else wants the loan: %v", a["application"])
	}
	l.changes("POST", group, "/members", object{"add": []any{}, "remove": []any{almaz}, "reason": "Moves"}, "group_loan_open")
	if x := l.read("/loans/" + one)["loan"].(object); x["group"].(object)["id"] != group {
		t.Errorf("the loan of the group: %v", x)
	}
	// The loan goes along to another office, with its receivables.
	l.nights("2026-01-05")
	l.loansFit()
}

func TestABlockLetsLateDaysRest(t *testing.T) {
	t.Parallel()
	l := pays(t)
	l.helpNumber("+251111234567")
	client, account := l.saver("Almaz")
	loan := l.lendsTo(client, account, "40000", nil)
	l.nights("2026-01-31")
	before := l.read("/loans/" + loan)["loan"].(object)["late_days"]
	l.blocks(block([]string{l.bole}, object{"pause_penalties": true}), "")
	l.nights("2026-02-04")
	if after := l.read("/loans/" + loan)["loan"].(object); words(before, after["late_days"], after["late"]) != "2 2 3667.20" {
		t.Errorf("late days %v before and %v with the block", before, after)
	}
	l.loansFit()
}
