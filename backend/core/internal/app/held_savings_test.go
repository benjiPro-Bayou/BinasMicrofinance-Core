package app

import (
	"strings"
	"testing"
)

// The savings that a loan needs stay until it ends (A13.2).
func TestSavingsThatALoanHolds(t *testing.T) {
	t.Parallel()
	l := pays(t)
	product := l.product("Loan with savings", object{"savings_percent": "20"})
	almaz, account := l.saver("Almaz")
	_, to := l.saver("Tigist")
	a := l.officer.does("/loan-applications/check", l.form(almaz, "10000", object{"product_id": product}), "")
	if checksOf(a, "savings") != "fine" {
		t.Errorf("the check: %v", a["checks"])
	}
	id := l.ready(almaz, "10000", object{"product_id": product})
	l.nights("2025-12-29")
	loan := l.paysOut(id, almaz, account, nil, "")
	l.expect("held", l.money(account), "10100.00 8100.00")
	number := l.read("/loans/" + loan)["loan"].(object)["number"].(string)
	stop := l.read("/accounts/" + account)["stops"].([]any)[0].(object)
	if words(stop["source"], stop["amount"], stop["reason"]) != "loan 2000.00 Savings for the loan "+number {
		t.Errorf("what holds the account: %v", stop)
	}

	// Neither a withdrawal nor a transfer nor a standing instruction takes it,
	// and the refusal says how much is held and for which loan.
	why := l.withdraws(account, "8100.01", nil, "held_for_loan")["message"].(string)
	if !strings.Contains(why, "2000.00") || !strings.Contains(why, number) || !strings.Contains(why, "8100.00 can be taken out") {
		t.Errorf("the refusal: %s", why)
	}
	l.withdraws(account, "10101", nil, "not_enough_money")
	l.does("/accounts/"+account+"/transfers", object{"to_id": to, "amount": "9000"}, "held_for_loan")
	order := newID()
	l.put("/accounts/"+account+"/instructions/"+order, object{"name": "Rent", "to_id": to, "amount": "9000", "every": 0, "unit": "weeks", "first_on": "2025-12-30", "tries": 0}, "")
	l.put("/accounts/"+account+"/stops/"+stop["id"].(string)+"/end", object{"reason": "Please"}, "ends_by_itself")
	l.does("/accounts/"+account+"/status", object{"version": l.read("/accounts/" + account)["version"], "what": "close", "reason": "Moves", "to_id": to}, "held_for_loan")
	l.nights("2025-12-31")
	l.expect("after the standing instruction", l.money(account), "10100.00 8100.00")
	run := l.read("/accounts/" + account)["standing"].([]any)[0].(object)["runs"].([]any)[0].(object)
	if run["status"] != "failed" || !strings.Contains(run["why"].(string), number) {
		t.Errorf("the standing instruction: %v", run)
	}
	l.withdraws(account, "8000", nil, "")

	// A payment leaves it alone, and the last one may use it.
	l.nights("2026-02-03")
	l.paid(loan, account, "2026-02-03", "500", nil, "held_for_loan")
	l.deposits(account, "7950", nil, "")
	end := l.read("/loans/" + loan + "/payment?what=close")["close"].(string)
	l.deposits(account, "500", nil, "")
	l.paid(loan, account, "2026-02-03", end, object{"what": "close"}, "")
	l.loansFit()
	left := strings.Fields(l.money(account))
	if left[0] != left[1] || l.read("/accounts/" + account)["account"].(object)["blocked"] != false {
		t.Errorf("free at once: %v", left)
	}
	// Taken back, the loan needs it again.
	l.takesBack(loan, l.last(loan)["id"], "")
	if left = strings.Fields(l.money(account)); left[0] == left[1] {
		t.Errorf("held again: %v", left)
	}
	l.paid(loan, account, "2026-02-03", end, object{"what": "close"}, "")
	l.withdraws(account, strings.Fields(l.money(account))[1], nil, "")
	l.loansFit()
	l.troubles(0)
}

// An account of compulsory savings keeps all of its money while a loan runs.
func TestCompulsorySavings(t *testing.T) {
	t.Parallel()
	l := pays(t)
	kind := l.accountType("Compulsory", object{"withdraw": "loan"})
	compulsory := l.savingsProduct("Compulsory savings", object{"rate": "0", "account_type": kind})
	product := l.product("Loan with savings", object{"savings_percent": "20"})
	almaz, account := l.saver("Almaz")
	kept := l.opens(almaz, compulsory, nil, "")
	l.deposits(kept, "1500", nil, "")
	l.withdraws(kept, "100", nil, "") // no loan needs it yet
	id := l.ready(almaz, "10000", object{"product_id": product})
	l.nights("2025-12-29")
	if x := l.read("/loan-applications/" + id + "/payout")["members"].([]any)[0].(object); len(x["accounts"].([]any)) != 1 {
		t.Errorf("a loan does not go where it cannot be taken out: %v", x["accounts"])
	}
	l.paysOut(id, almaz, kept, nil, "savings_wrong")
	loan := l.paysOut(id, almaz, account, nil, "")
	number := l.read("/loans/" + loan)["loan"].(object)["number"].(string)
	l.expect("the money of the loan is free", l.money(account), "10100.00 10100.00")
	a := l.read("/accounts/" + kept)["account"].(object)
	if words(a["balance"], a["available"], a["held_for"]) != "1400.00 0.00 "+number {
		t.Errorf("the compulsory savings: %v", a)
	}
	if why := l.withdraws(kept, "1", nil, "held_for_loan")["message"].(string); !strings.Contains(why, number) || !strings.Contains(why, "1400.00") {
		t.Errorf("the refusal: %s", why)
	}
	l.deposits(kept, "900", nil, "") // also what is saved during the loan
	l.withdraws(kept, "1", nil, "held_for_loan")
	l.closes(loan, account)
	l.withdraws(kept, "2300", nil, "")
	l.loansFit()
	l.troubles(0)
}

// Written off and paid from the savings that were held for it.
func TestHeldSavingsPayALostLoan(t *testing.T) {
	t.Parallel()
	l := pays(t)
	product := l.product("Loan with savings", object{"savings_percent": "20"})
	almaz, account := l.saver("Almaz")
	id := l.ready(almaz, "10000", object{"product_id": product})
	l.nights("2025-12-29")
	loan := l.paysOut(id, almaz, account, nil, "")
	l.withdraws(account, "8100", nil, "")
	l.nights("2026-02-03")
	l.loses(loan, "write_off", nil, "")
	l.withdraws(account, "1", nil, "held_for_loan")
	l.does("/loans/"+loan+"/recoveries", object{"version": l.read("/loans/" + loan)["version"], "amount": "2000", "account_id": account}, "")
	l.expect("the savings", l.money(account), "0.00 0.00")
	l.deposits(account, "10", nil, "")
	l.withdraws(account, "10", nil, "held_for_loan")
	l.loansFit()
	l.troubles(0)
}

// An office that still has clients or money cannot be closed, and the answer
// says what is there (A5.8).
func TestAnOfficeThatIsNotEmpty(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	l, _, _, _ := x.borrows()
	l.ready(x.marta, "10000", nil)
	x.group(x.bole, "Abeba", []any{x.marta}, nil)
	why := x.put("/offices/"+x.bole+"/closing", object{"version": 1}, "office_in_use")["message"].(string)
	for _, there := range []string{"client", "group or center", "savings and deposit accounts", "1 loan application", "1 loan,", "open drawer", "cash in the vault (ETB "} {
		if !strings.Contains(why, there) {
			t.Errorf("%q is not in: %s", there, why)
		}
	}
	empty := x.office("Sidist", "SD", "Branch", x.top())
	x.put("/offices/"+empty+"/closing", object{"version": 1}, "")
}
