package app

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// paid pays a loan and gives its line.
func (l lent) paid(loan, account, on, amount string, more object, expected string) {
	l.t.Helper()
	l.does("/loans/"+loan+"/payments", with(object{"version": l.read("/loans/" + loan)["version"], "what": "pay", "on": on, "amount": amount, "account_id": account}, more), expected)
}

// last is the newest movement of a loan.
func (l lent) last(loan string) object {
	l.t.Helper()
	return l.items("/loans/" + loan + "/movements")[0].(object)
}

func (l lent) takesBack(loan string, movement any, expected string) {
	l.t.Helper()
	l.does("/loans/"+loan+"/movements/"+movement.(string)+"/undoing", object{"version": l.read("/loans/" + loan)["version"], "reason": "Wrong client"}, expected)
}

func split(m object) string {
	a := m["amounts"].(object)
	return words(m["kind"], m["amount"], a["principal"], a["interest"], a["fees"], a["penalties"], a["tax"], m["balance"])
}

func TestPayingALoan(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	_, other := l.saver("Tigist")
	loan := l.lendsTo(almaz, account, "40000", nil)
	at := "/loans/" + loan
	l.nights("2026-02-03")

	// Five days late: the page says what is due and what a payment does.
	p := l.read(at + "/payment?amount=4000")
	r := p["result"].(object)
	// The product puts more money into the next payment, interest first.
	if got := words(p["due"].(object)["total"], r["amounts"].(object)["interest"], r["amounts"].(object)["principal"], r["early"], r["payments"], p["close"]); got != "3667.20 932.80 3067.20 0.00 11 40692.33" {
		t.Errorf("before the payment: %s", got)
	}
	before, savings := l.stands(loan), l.money(account)
	l.paid(loan, other, "2026-02-03", "4000", nil, "savings_wrong")
	l.paid(loan, account, "2026-02-04", "4000", nil, "day_outside")
	l.paid(loan, account, "2025-12-28", "4000", nil, "day_outside")
	l.paid(loan, account, "2026-02-03", "4000.001", nil, "too_many_decimals")
	l.paid(loan, account, "2026-02-03", "0", nil, "field_wrong")
	l.paid(loan, account, "2026-02-03", "40101", nil, "not_enough_money")
	l.paid(loan, account, "2026-02-03", "90000", nil, "too_much")
	l.paid(loan, account, "2026-02-03", "4000", nil, "")
	if got := split(l.last(loan)); got != "payment 4000.00 3067.20 932.80 0.00 0.00 0.00 36932.80" {
		t.Errorf("the payment: %s", got)
	}
	if got := l.money(account); got != "36100.00 36100.00" {
		t.Errorf("the savings: %s", got)
	}
	l.loansFit()

	// Taking it back gives exactly what was there, and both entries stay.
	payment := l.last(loan)["id"]
	l.takesBack(loan, payment, "")
	if got := l.stands(loan); got != before || l.money(account) != savings {
		t.Errorf("after taking it back: %s, not %s; %s", got, before, l.money(account))
	}
	list := l.items(at + "/movements")
	if len(list) != 3 || split(list[0].(object)) != "undoing 4000.00 -3067.20 -932.80 0.00 0.00 0.00 40000.00" || list[1].(object)["undone"] != true {
		t.Errorf("the movements: %v", list)
	}
	l.takesBack(loan, payment, "already_undone")
	l.takesBack(loan, list[2].(object)["id"], "not_undoable")
	l.loansFit()

	// A payment that counts from its day: nothing was late.
	l.paid(loan, account, "2026-01-29", "3667.20", nil, "")
	if got := l.stands(loan); !strings.HasPrefix(got, "active 36932.80 0.00 0 ") {
		t.Errorf("paid on its day: %s", got)
	}
	l.nights("2026-02-10")
	l.loansFit()
	// Taken back after some nights: the late days are there again.
	l.takesBack(loan, l.last(loan)["id"], "")
	if got := l.stands(loan); !strings.HasPrefix(got, "active 40000.00 3667.20 12 ") {
		t.Errorf("late again: %s", got)
	}
	l.loansFit()

	// The end before its time, and back into life.
	end := l.read(at + "/payment?what=close")
	if end["result"].(object)["closes"] != true {
		t.Errorf("the end: %v", end)
	}
	l.deposits(account, "5000", nil, "")
	l.paid(loan, account, "2026-02-10", "100", object{"what": "close"}, "ending_changed")
	open := l.stands(loan)
	l.paid(loan, account, "2026-02-10", end["close"].(string), object{"what": "close"}, "")
	if got := l.stands(loan); !strings.HasPrefix(got, "closed 0.00 0.00 0 ") {
		t.Errorf("paid back: %s", got)
	}
	l.loansFit()
	l.paid(loan, account, "2026-02-10", "100", nil, "loan_over")
	l.nights("2026-02-11")
	l.loansFit()
	l.takesBack(loan, l.last(loan)["id"], "")
	if got := l.stands(loan); strings.Fields(got)[1] != strings.Fields(open)[1] || !strings.HasPrefix(got, "active ") {
		t.Errorf("alive again: %s, before %s", got, open)
	}
	l.loansFit()
	l.nights("2026-03-20")
	l.loansFit()
	l.takesBack(loan, list[1].(object)["id"], "already_undone")
	l.troubles(0)
}

func TestLoansThatPayThemselves(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	id := l.ready(almaz, "40000", nil)
	l.nights("2025-12-29")
	loan := l.paysOut(id, almaz, account, object{"automatic": true}, "")
	at := "/loans/" + loan
	if a := l.read(at); a["automatic"] != true {
		t.Errorf("not by itself: %v", a["automatic"])
	}
	// On its day the payment is taken, so nothing is late the next morning.
	l.nights("2026-01-30")
	if got := split(l.last(loan)); got != "payment 3667.20 3067.20 600.00 0.00 0.00 0.00 36932.80" {
		t.Errorf("the first payment: %s", got)
	}
	l.loansFit()
	// With too little money a part is taken, and the rest when it comes.
	l.withdraws(account, "35432.80", nil, "")
	l.nights("2026-03-04")
	if got := l.money(account); got != "0.00 0.00" {
		t.Errorf("the savings are used: %s", got)
	}
	if got := strings.Fields(l.stands(loan)); got[2] != "2667.20" {
		t.Errorf("the rest is late: %v", got)
	}
	l.deposits(account, "5000", nil, "")
	l.nights("2026-03-05")
	if got := strings.Fields(l.stands(loan)); got[2] != "0.00" {
		t.Errorf("the rest is paid: %v", got)
	}
	l.loansFit()
	l.put(at+"/paying", object{"version": l.read(at)["version"], "account_id": account, "automatic": false}, "")
	left := l.money(account)
	l.nights("2026-04-02")
	if l.money(account) != left {
		t.Errorf("taken without a word: %s", l.money(account))
	}
	l.loansFit()
	l.troubles(0)
}

func TestReliefAndMoneyThatIsTooMuch(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	rule := l.add("/prices/calculation_rule", "Waits", with(ruleTerms(), object{"extra_money": "hold", "penalty_after": 0}), object{"amount": "40000", "count": 12, "every": 1, "unit": "months", "rate": "18", "date": "2025-12-24"})
	terms := with(l.loanTerms(), object{"by_rule": true, "calculation_rule": rule})
	for _, own := range []string{"amortization", "method", "calculated", "days_year", "days_month", "schedule", "order", "extra_money"} {
		delete(terms, own)
	}
	product := l.add("/products/loan", "Waiting loan", terms, object{"date": "2025-12-24", "amount": "40000"})
	loan := l.lendsTo(almaz, account, "40000", object{"product_id": product})
	at := "/loans/" + loan
	version := func() any { return l.read(at)["version"] }
	l.nights("2026-02-08")
	late := l.read(at)["late"].(object)
	penalties := late["penalties"].(string)
	if penalties == "0.00" {
		t.Fatalf("no penalty: %v", late)
	}
	l.does(at+"/reliefs", object{"version": version(), "what": "waive", "penalties": "9999", "reason": "Flood"}, "too_much")
	l.does(at+"/reliefs", object{"version": version(), "what": "waive", "reason": "Flood"}, "field_missing")
	l.does(at+"/reliefs", object{"version": version(), "what": "waive", "penalties": penalties, "interest": "100", "reason": "Flood"}, "")
	if a := l.read(at); words(a["late"].(object)["penalties"], a["waived"].(object)["interest"]) != "0.00 100.00" {
		t.Errorf("after the waiver: %v", a["late"])
	}
	l.loansFit()
	l.takesBack(loan, l.last(loan)["id"], "")
	if a := l.read(at); a["late"].(object)["penalties"] != penalties {
		t.Errorf("the penalty is back: %v", a["late"])
	}
	l.loansFit()
	l.does(at+"/reliefs", object{"version": version(), "what": "goodwill", "amount": "50", "reason": "Our mistake"}, "")
	if m := l.last(loan); m["kind"] != "goodwill" || m["account"] != nil {
		t.Errorf("goodwill: %v", m)
	}
	l.loansFit()

	// A fee and a penalty by hand are due today, and can be taken back.
	charge := func(what, amount, expected string) {
		t.Helper()
		l.does(at+"/charges", object{"version": version(), "what": what, "amount": amount, "reason": "Cost of the court"}, expected)
	}
	owes := func() string {
		d := l.read(at + "/payment")["due"].(object)
		return words(d["fees"], d["penalties"])
	}
	was := l.read(at + "/payment")["due"].(object)
	charge("fee", "0", "field_wrong")
	charge("fee", "75", "")
	charge("penalty", "20", "")
	l.loansFit()
	l.expect("after two charges", owes(), words("75.00", decimal.RequireFromString(was["penalties"].(string)).Add(decimal.NewFromInt(20)).StringFixed(2)))
	if m := l.last(loan); m["kind"] != "charge" || m["amount"] != "20.00" {
		t.Errorf("a charge by hand: %v", m)
	}
	l.takesBack(loan, l.last(loan)["id"], "")
	l.expect("after one was taken back", owes(), words("75.00", was["penalties"]))
	l.loansFit()

	// What is more than due waits, and the client can have it back.
	due := l.read(at + "/payment")["due"].(object)["total"].(string)
	l.paid(loan, account, "2026-02-08", "10000", nil, "")
	held := l.read(at)["held"].(string)
	if held == "0.00" {
		t.Errorf("nothing waits after paying 10000 with %s due", due)
	}
	l.loansFit()
	refund := func(amount, expected string) {
		l.does(at+"/refunds", object{"version": version(), "amount": amount, "account_id": account, "reason": "The client asked"}, expected)
	}
	refund("20000", "too_much")
	refund("1000", "")
	l.loansFit()
	l.nights("2026-03-02")
	if m := l.last(loan); m["kind"] != "applied" {
		t.Errorf("the waiting money: %v", m)
	}
	l.loansFit()
	l.troubles(0)
}
