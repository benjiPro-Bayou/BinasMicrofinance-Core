package app

import "testing"

// borrows gives the clients at both branches a loan of 40,000.
func (x *served) borrows() (l, away lent, loan, other string) {
	x.t.Helper()
	l = lent{lending: lending{tester: x.tester, bole: x.bole, payout: "2026-12-24"}}
	l.officer, l.manager, l.employee = l.staffOf(x.bole, "bole")
	l.does("/ledger/opening-balances", object{"office_id": x.bole, "currency": "ETB", "date": "2026-07-07", "debit": []object{part(l.account("10200"), "2000000")}, "credit": []object{part(l.account("31100"), "2000000")}}, "")
	terms := with(l.loanTerms(), object{"changeable": true, "loan_type": "business", "amount_most": "900000"})
	l.simple = l.add("/products/loan", "Business loan", terms, object{"date": "2026-12-24", "amount": "40000"})
	away = l
	away.bole = x.merkato
	away.officer, away.manager, away.employee = l.staffOf(x.merkato, "merkato")
	loan = l.paysOut(l.ready(x.marta, "40000", nil), x.marta, x.savings, nil, "")
	other = away.paysOut(away.ready(x.yonas, "40000", nil), x.yonas, x.other, nil, "")
	return l, away, loan, other
}

func TestLoanPaymentsInCash(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	l, _, loan, other := x.borrows()
	number := x.read("/loans/" + loan)["loan"].(object)["number"].(string)
	far := x.read("/loans/" + other)["loan"].(object)["number"].(string)
	pay := func(who tester, id, amount string, more object, expected string) object {
		t.Helper()
		return who.does("/counter/loans", with(object{"loan_id": id, "what": "pay", "amount": amount}, more), expected)
	}

	// The teller finds the loan, one of another branch only by its number.
	if found := x.abel.items("/counter/loans?text=" + number); len(found) != 1 || found[0].(object)["elsewhere"] != false {
		t.Errorf("by the number: %v", found)
	}
	if found := x.abel.items("/counter/loans?text=" + far); len(found) != 1 || found[0].(object)["elsewhere"] != true {
		t.Errorf("of another branch: %v", found)
	}
	if by := x.abel.items("/counter/loans?text=marta"); len(by) != 1 {
		t.Errorf("by the name: %v", by)
	}
	if by := x.abel.items("/counter/loans?text=yonas"); len(by) != 0 {
		t.Errorf("another branch by the name: %v", by)
	}
	p := x.abel.read("/counter/loans/" + loan + "?amount=4000")["payment"].(object)
	if p["result"].(object)["amount"] != "4000.00" || len(p["accounts"].([]any)) != 0 {
		t.Errorf("before the payment: %v", p)
	}
	x.abel.read("/counter/loans/" + other)

	// Refused: nothing changes.
	pay(x.abel, loan, "0", nil, "field_wrong")
	pay(x.abel, loan, "90000", nil, "too_much")
	pay(x.abel, newID(), "10", nil, "not_found")
	pay(x.abel, loan, "10", object{"what": "close"}, "ending_changed")
	pay(x.tester, loan, "10", nil, "no_open_drawer")

	// The drawer, the loan and the ledger change together, the savings do not.
	stood, saved := l.stands(loan), x.money(x.savings)
	in := pay(x.abel, loan, "4000", object{"person": "Her brother Dawit"}, "")
	if in["balance"] != "36932.80" || in["drawer"] != "44000.00" || len(in["receipt"].(string)) != 15 {
		t.Errorf("a payment: %v", in)
	}
	receipt := x.abel.read("/counter/payments/" + in["id"].(string))
	if words(receipt["kind"], receipt["amount"], receipt["balance"], receipt["person"], receipt["elsewhere"], receipt["account"].(object)["number"], receipt["account"].(object)["name"]) != "loan 4000.00 36932.80 Her brother Dawit false "+number+" Marta Of Marta" {
		t.Errorf("the receipt: %v", receipt)
	}
	if m := l.last(loan); m["receipt"] != in["receipt"] || m["account"] != nil || split(m) != "payment 4000.00 3067.20 932.80 0.00 0.00 0.00 36932.80" {
		t.Errorf("the movement: %v", m)
	}
	same(t, "the savings", x.money(x.savings), saved)
	same(t, "the drawer", cashAt(x.abel), "44000.00")
	l.loansFit()
	if by := x.abel.items("/counter/payments?text=" + number); len(by) != 1 {
		t.Errorf("payments of the loan: %v", by)
	}
	if by := x.abel.items("/counter/payments?kind=loan"); len(by) != 1 {
		t.Errorf("loan payments: %v", by)
	}

	// Only the counter gives the cash back, after a yes.
	l.takesBack(loan, l.last(loan)["id"], "cash_at_counter")
	undo := func(id any, expected string) object {
		return x.abel.does("/counter/payments/"+id.(string)+"/undoing", object{"reason": "The wrong loan"}, expected)
	}
	back := undo(in["id"], "")
	undo(in["id"], "already_undone")
	undo(back["id"], "not_undoable")
	same(t, "the drawer", cashAt(x.abel), "40000.00")
	same(t, "the loan", l.stands(loan), stood)
	if first := x.abel.read("/counter/payments/" + in["id"].(string)); first["undone_by"].(object)["receipt"] != back["receipt"] {
		t.Errorf("taken back: %v", first)
	}
	l.loansFit()

	// A loan of another branch: no limit stops it, and the offices owe each
	// other the money.
	if away := pay(x.abel, other, "12000", nil, ""); away["balance"] != "30121.18" {
		t.Errorf("another branch: %v", away)
	}
	x.out(x.abel, x.other, "100", nil, "") // it does not count as money taken out
	l.loansFit()

	// A loan that was written off still takes money, and gives it back.
	l.loses(loan, "write_off", nil, "")
	pay(x.abel, loan, "50000", nil, "too_much")
	late := pay(x.abel, loan, "5000", nil, "")
	if late["balance"] != "35000.00" || l.last(loan)["kind"] != "recovery" {
		t.Errorf("after it was written off: %v", late)
	}
	undo(late["id"], "")
	if a := x.read("/loans/" + loan); a["claim"] != "40000.00" {
		t.Errorf("taken back: %v", a["claim"])
	}
	l.loansFit()

	// The last payment ends the loan.
	end := x.abel.read("/counter/loans/" + other + "?what=close")["payment"].(object)["close"].(string)
	pay(x.hana, other, end, object{"what": "close"}, "")
	if a := x.read("/loans/" + other)["loan"].(object); a["status"] != "closed" {
		t.Errorf("the end: %v", a)
	}
	if by := x.abel.items("/counter/loans?text=" + far); len(by) != 0 {
		t.Errorf("a loan that is over: %v", by)
	}
	l.loansFit()

	// It waits for a second person like every other cash that comes in.
	x.hana.alone().waits("POST", "/counter/loans", object{"loan_id": loan, "what": "pay", "amount": "10"})
}
