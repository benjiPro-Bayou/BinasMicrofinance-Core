package app

import (
	"strings"
	"testing"
)

// renews gives a loan new terms.
func (l lent) renews(loan string, count int, first string, more object, expected string) {
	l.t.Helper()
	l.does("/loans/"+loan+"/terms", with(object{"version": l.read("/loans/" + loan)["version"], "count": count, "first_on": first, "everything": true, "reason": "Harvest came late", "files": []any{}}, more), expected)
}

func (l lent) loses(loan, what string, more object, expected string) {
	l.t.Helper()
	l.does("/loans/"+loan+"/loss", with(object{"version": l.read("/loans/" + loan)["version"], "what": what, "reason": "Nobody can pay", "files": []any{}}, more), expected)
}

// said gives how many messages of a kind wait for clients.
func (l lent) said(kind string) int {
	return l.copy.db.Count(l.t, `SELECT count(*) FROM loans.tell WHERE kind = '`+kind+`'`)
}

func TestNewTermsOfALoan(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	loan := l.lendsTo(almaz, account, "40000", nil)
	at := "/loans/" + loan
	l.nights("2026-02-03")
	before := l.stands(loan)

	// What it would be: five late days, 3,667.20 due and the interest since.
	p := l.read(at + "/terms?count=20&first_on=2026-05-04&everything=true")
	now, then := p["now"].(object), p["then"].(object)
	if got := words(now["payments"], now["next_amount"], then["payments"], then["next_on"], len(p["plan"].([]any)), p["moved"]); got != "11 3667.20 20 2026-05-04 20 3759.53" {
		t.Errorf("the preview: %s", got)
	}
	if p := l.read(at + "/terms?count=20&first_on=2026-02-03"); p["problem"] == nil {
		t.Errorf("the first payment is today: %v", p)
	}
	l.renews(loan, 20, "2026-02-03", nil, "date_wrong")
	l.renews(loan, 20, "2032-02-03", nil, "date_wrong")
	l.renews(loan, 6, "2026-05-04", object{"grace": 6}, "field_wrong")
	l.renews(loan, 600, "2026-05-04", object{"every": 300}, "sample_impossible")
	l.renews(loan, 20, "2026-05-04", object{"rate": "1500"}, "field_wrong")
	signed := l.upload("signed.png", picture(), "")
	l.renews(loan, 20, "2026-05-04", object{"rate": "15", "files": []any{signed}}, "")
	a := l.read(at)
	x := a["loan"].(object)
	c := a["changed"].([]any)[0].(object)
	if got := words(x["balance"], x["late"], x["late_days"], x["group_days"], x["next_on"], a["rate"], c["payments"], c["rate"], c["reason"], len(c["files"].([]any))); got != "40692.33 0.00 0 5 2026-05-04 15 20 15 Harvest came late 1" {
		t.Errorf("after the change: %s", got)
	}
	if len(a["first_plan"].([]any)) != 12 || split(l.last(loan)) != "terms 40692.33 -692.33 0.00 0.00 0.00 0.00 40692.33" {
		t.Errorf("the movement: %s", split(l.last(loan)))
	}
	if l.said("loans.changed") != 1 {
		t.Error("the client hears nothing")
	}
	l.loansFit()

	// Taking it back gives what was there.
	l.takesBack(loan, l.last(loan)["id"], "")
	if got := l.stands(loan); got != before {
		t.Errorf("as before: %s, not %s", got, before)
	}
	l.loansFit()

	// What is late can stay due. A payment then binds the change.
	l.renews(loan, 12, "2026-03-04", object{"everything": false}, "")
	if x := l.read(at)["loan"].(object); words(x["balance"], x["late"], x["late_days"]) != "40000.00 3667.20 5" {
		t.Errorf("what is late stays: %v", x)
	}
	change := l.last(loan)["id"]
	l.paid(loan, account, "2026-02-02", "3667.20", nil, "day_outside")
	l.paid(loan, account, "2026-02-03", "3667.20", nil, "")
	l.takesBack(loan, change, "later_first")
	l.nights("2026-03-04")
	l.loansFit()
	if x := l.read(at)["loan"].(object); words(x["late_days"], x["group_days"]) != "0 5" {
		t.Errorf("the old late days: %v", x)
	}
	l.troubles(0)
}

func TestOneLoanPaysOthersBack(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, _ := l.saver("Tigist")
	first := l.lendsTo(almaz, account, "20000", nil)
	l.payout = "2026-02-03"
	second := l.ready(almaz, "10000", object{"payout_on": "2026-02-03"})
	l.nights("2026-02-03")
	other := l.paysOut(second, almaz, account, nil, "")

	form := l.form(almaz, "50000", object{"replaces": []any{first, other}})
	l.officer.put("/loan-applications/"+newID(), l.form(tigist, "50000", object{"replaces": []any{first}}), "not_own_loan")
	l.officer.put("/loan-applications/"+newID(), with(form, object{"replaces": []any{first, first}}), "row_twice")
	id := l.asks(form)
	a := l.loan(id)
	if got := checksOf(a, "replaces"); got != "look fine" {
		t.Errorf("the checks: %s", got)
	}
	if olds := a["replaces"].([]any); len(olds) != 2 || words(olds[0].(object)["late_days"], olds[1].(object)["amount"]) != "5 10000.00" {
		t.Errorf("the older loans: %v", olds)
	}
	l.approves(id, "")
	if s := l.officer.read("/loan-applications/" + id + "/facts/" + almaz); len(s["pays_back"].([]any)) != 2 {
		t.Errorf("the facts: %v", s["pays_back"])
	}
	l.accepts(id, almaz, nil, "")
	savings := l.money(account)
	loan := l.paysOut(id, almaz, account, nil, "")
	now, old := l.read("/loans/"+loan), l.read("/loans/"+first)
	x := now["loan"].(object)
	if words(x["balance"], x["late_days"], x["group_days"], len(now["replaces"].([]any))) != "50000.00 0 5 2" || old["replaced_by"].(object)["id"] != loan || old["loan"].(object)["status"] != "closed" {
		t.Errorf("the new loan %v, the old one %v", now["loan"], old["loan"])
	}
	// 50,000 in; 20,000 and 10,000 out with the interest of the first one.
	if savings != "30100.00 30100.00" || l.money(account) != "49753.83 49753.83" {
		t.Errorf("the savings: %s, then %s", savings, l.money(account))
	}
	if l.said("loans.replaced") != 2 {
		t.Error("the client hears nothing")
	}
	l.takesBack(first, l.last(first)["id"], "loan_replaced")
	l.loansFit()
	l.nights("2026-02-05")
	l.loansFit()
	l.troubles(0)
}

func TestLoansThatAreLost(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	loan := l.lendsTo(almaz, account, "40000", nil)
	at := "/loans/" + loan
	l.nights("2026-02-03")

	// Charged off: only what is paid is income, and the client pays as before.
	stood := l.stands(loan)
	l.loses(loan, "charge_off", nil, "")
	l.loses(loan, "charge_off", nil, "charged_off_same")
	if a := l.read(at); a["income_stopped"] != true || a["charged_off_on"] != "2026-02-03" || l.stands(loan) != stood {
		t.Errorf("charged off: %v", a["loan"])
	}
	if n := l.copy.db.Count(t, `SELECT count(*) FROM loans.account WHERE booked ? (SELECT id::text FROM ledger.account WHERE code = '41100')`); n != 0 {
		t.Error("there is still income that nobody paid")
	}
	l.loansFit()
	l.loses(loan, "resume", nil, "")
	l.loansFit()

	l.loses(loan, "write_off", object{"price": "100"}, "field_wrong")
	l.loses(loan, "write_off", nil, "")
	a := l.read(at)
	if x := a["loan"].(object); words(x["status"], x["balance"], a["claim"], x["late_days"]) != "written_off 0.00 40692.33 5" {
		t.Errorf("written off: %v, %v", x, a["claim"])
	}
	if got := split(l.last(loan)); got != "written_off 40692.33 40000.00 692.33 0.00 0.00 0.00 0.00" {
		t.Errorf("the movement: %s", got)
	}
	l.loansFit()
	l.paid(loan, account, "2026-02-03", "100", nil, "loan_over")
	if got := checksOf(l.loan(l.asks(l.form(almaz, "6000", object{"payout_on": "2026-02-10"}))), "losses"); got != "higher" {
		t.Errorf("a new loan: %s", got)
	}

	// What comes later is income, and can be taken back.
	recovers := func(amount, expected string) {
		l.does(at+"/recoveries", object{"version": l.read(at)["version"], "amount": amount, "account_id": account}, expected)
	}
	if p := l.read(at + "/payment"); p["due"].(object)["total"] != "40692.33" {
		t.Errorf("what is still owed: %v", p)
	}
	recovers("50000", "too_much")
	recovers("5000", "")
	if got := words(l.read(at)["claim"], l.money(account), split(l.last(loan))); got != "35692.33 35100.00 35100.00 recovery 5000.00 0.00 0.00 0.00 0.00 0.00 0.00" {
		t.Errorf("the recovery: %s", got)
	}
	l.loansFit()
	l.takesBack(loan, l.last(loan)["id"], "")
	if got := words(l.read(at)["claim"], l.money(account)); got != "40692.33 40100.00 40100.00" {
		t.Errorf("taken back: %s", got)
	}
	l.loansFit()

	// Sold for less than it was worth.
	tigist, other := l.saver("Tigist")
	l.payout = "2026-02-03"
	id := l.ready(tigist, "10000", nil)
	sold := l.paysOut(id, tigist, other, nil, "")
	l.loses(sold, "sale", object{"price": "9000"}, "field_missing")
	l.loses(sold, "sale", object{"price": "9000", "buyer": "Example Bank"}, "")
	if x := l.read("/loans/" + sold); x["loan"].(object)["status"] != "sold" || x["claim"] != nil || !strings.Contains(x["reason"].(string), "Example Bank") {
		t.Errorf("sold: %v", x["loan"])
	}
	recoversSold := object{"version": l.read("/loans/" + sold)["version"], "amount": "5", "account_id": other}
	l.does("/loans/"+sold+"/recoveries", recoversSold, "not_written_off")
	if l.said("loans.written_off") != 1 || l.said("loans.sold") != 1 {
		t.Error("a client hears nothing")
	}
	l.loansFit()
	l.nights("2026-02-05")
	l.loansFit()
	l.troubles(0)
}
