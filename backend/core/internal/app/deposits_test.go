package app

import (
	"strings"
	"testing"
	"time"
)

// deposit is a product with a term: 14 or 21 to 28 days, 8 or 10 percent.
func (s tester) deposit(kind, name string, more object) string {
	s.t.Helper()
	terms := with(object{"currency": "ETB", "compounding": "monthly", "posted": "end", "days_year": "365", "method_accounting": "accrual",
		"control": s.account("21100"), "reference": s.account("10200"), "interest_expense": s.account("51100"), "interest_payable": s.account("21500"), "fee_income": s.account("41200"),
		"deposit_usual": "10000", "deposit_least": "100", "term_least": 14, "term_multiple": 7, "term_most": 28, "term_unit": "days",
		"chart": []object{{"term_from": 1, "term_to": 20, "amount_from": "0", "rate": "8"}, {"term_from": 21, "amount_from": "0", "rate": "10"}}}, more)
	return s.add("/products/"+kind, name, terms, object{"term": terms["term_least"], "date": "2027-01-01"})
}

func (s tester) term(account string) object {
	s.t.Helper()
	return s.read("/accounts/" + account)["term"].(object)
}

func TestDepositsWithATerm(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10")
	s.noLevelAmounts()
	marta := s.people(bole, "Marta")[0].(string)
	savings := s.opens(marta, s.savingsProduct("Plain savings", object{"rate": "0"}), nil, "")
	s.deposits(savings, "1000", nil, "")
	taxed := object{"withholding": true, "tax_group": s.tax("Tax on interest", "5")}
	fixed := s.deposit("fixed_deposit", "Fixed two weeks", with(taxed, object{"renewal": "renew_all", "extra_rates": []object{{"field": "gender", "is": "equal", "value": "Male", "adds": "1"}}}))
	agree := func(amount string, term int, more object) object {
		return object{"deposit": with(object{"amount": amount, "term": term}, more)}
	}

	s.opens(marta, fixed, nil, "field_missing")
	s.opens(marta, fixed, agree("99", 14, nil), "deposit_outside")
	s.opens(marta, fixed, agree("10000", 15, nil), "deposit_outside")
	s.opens(marta, fixed, agree("10000", 14, object{"on_end": "renew_amount"}), "field_missing")
	s.opens(marta, fixed, agree("10000", 14, object{"interest_to": savings}), "field_wrong")
	s.opens(marta, fixed, agree("10000", 14, object{"to_id": newID()}), "not_own_savings")
	form := named(s.read("/account-form?kind=fixed_deposit&client=" + marta)["items"].([]any), "Fixed two weeks")["deposit"].(object)
	if words(form["usual"], form["term_least"], form["unit"], form["on_end"], form["chart"].([]any)[1].(object)["rate"]) != "10000.00 14 days renew_all 10" {
		t.Errorf("what the form shows: %v", form)
	}

	out := s.opens(marta, fixed, agree("10000", 14, object{"on_end": "pay_out", "to_id": savings}), "")
	all := s.opens(marta, fixed, agree("10000", 14, nil), "")
	same := s.opens(marta, fixed, agree("10000", 14, object{"on_end": "renew_amount", "to_id": savings}), "")
	waits := s.opens(marta, fixed, agree("10000", 14, object{"on_end": "pay_out"}), "")
	s.deposits(out, "9999", nil, "deposit_amount")
	for _, id := range []string{out, all, same, waits} {
		s.deposits(id, "10000", nil, "")
	}
	s.deposits(out, "1", nil, "term_full")
	s.withdraws(out, "1", nil, "term_runs")
	s.expect("a deposit", s.money(out), "10000.00 0.00")
	if x := s.term(out); words(x["rate"], x["from_on"], x["until_on"], x["status"], x["round"]) != "8 2025-12-10 2025-12-24 open 1" {
		t.Errorf("the term: %v", x)
	}
	// 14 days with 8 percent are 30.68, less 5 percent tax.
	ending := s.read("/accounts/" + out + "/ending")
	if e := ending["at_end"].(object); words(e["on"], e["interest"], e["tax"], e["paid_out"]) != "2025-12-24 30.68 1.53 10029.15" {
		t.Errorf("what the client gets at the end: %v", ending)
	}
	if list := s.items("/accounts?ends_by=2025-12-24"); len(list) != 4 {
		t.Errorf("deposits that end soon: %v", list)
	}
	s.nights("2025-12-23")
	s.expect("one day before", s.money(out), "10000.00 0.00")
	s.nights("2025-12-24")
	s.balanced()
	x := s.read("/accounts/" + out)
	if words(x["account"].(object)["status"], x["account"].(object)["balance"], x["term"].(object)["status"]) != "closed 0.00 ended" {
		t.Errorf("a deposit that was paid out: %v", x)
	}
	s.expect("the savings account", s.money(savings), "11058.30 11058.30") // 1000 + 10029.15 + 29.15
	s.expect("the money that came", s.moved(savings), "transfer 29.15 2025-12-24, transfer 10029.15 2025-12-24, deposit 1000.00 2025-12-10")
	if x := s.term(all); words(x["round"], x["amount"], x["from_on"], x["until_on"], x["status"]) != "2 10029.15 2025-12-24 2026-01-07 open" {
		t.Errorf("a renewed deposit: %v", x)
	}
	if x := s.term(same); words(x["round"], x["amount"], x["status"]) != "2 10000.00 open" {
		t.Errorf("a deposit that was renewed without its interest: %v", x)
	}
	if x := s.term(waits); x["status"] != "ended" || x["note"] != "The money waits for the client" {
		t.Errorf("a deposit that waits: %v", x)
	}
	s.expect("money that waits", s.money(waits), "10029.15 10029.15")
	s.withdraws(waits, "29.15", nil, "")
	s.about(waits, "status", object{"what": "close", "reason": "Wish of the client", "to_id": savings}, "")
	s.about(all, "term", object{"on_end": "pay_out", "to_id": savings}, "")
	s.withdraws(savings, "20000", nil, "") // or the level of the client refuses more
	s.nights("2026-01-07")
	// 10029.15 for 14 days are 30.77, less 1.54.
	if x := s.read("/accounts/" + all)["account"].(object); x["status"] != "closed" {
		t.Errorf("after the second round: %v", x)
	}
	s.expect("the second round", strings.Split(s.moved(savings), ", ")[0]+", "+strings.Split(s.moved(savings), ", ")[1], "transfer 29.15 2026-01-07, transfer 10058.38 2026-01-07")
	if x := s.term(same); words(x["round"], x["until_on"]) != "3 2026-01-21" {
		t.Errorf("the third round: %v", x)
	}
	s.troubles(0)
	s.balanced()
	if err := s.app.tellClients(ctx, s.in(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM accounts.tell`); n != 0 {
		t.Errorf("%d messages were not sent", n)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM messages.outgoing WHERE kind IN ('accounts.deposit_ended', 'accounts.deposit_renewed')`); n != 6 {
		t.Errorf("%d messages, want 6", n)
	}
}

func TestDepositsThatEndEarly(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-01")
	s.noLevelAmounts()
	marta := s.people(bole, "Marta")[0].(string)
	taxed := object{"withholding": true, "tax_group": s.tax("Tax on interest", "5")}
	less := with(taxed, object{"early_penalty": true, "early_penalty_rate": "2", "early_penalty_on": "till_closing", "early_days": 7, "lock_in": 2,
		"charges": []string{s.charge("Closing fee", "closing", "3", nil)}})
	fixed := s.deposit("fixed_deposit", "Fixed with a penalty", less)
	whole := s.deposit("fixed_deposit", "Whole term penalty", with(less, object{"early_penalty_on": "whole", "charges": nil}))
	monthly := s.deposit("fixed_deposit", "Month by month", object{"posted": "monthly", "term_least": 1, "term_multiple": nil, "term_most": 12, "term_unit": "months", "early_penalty": true, "early_penalty_rate": "4", "early_penalty_on": "whole"})
	term := func(product string, n int, more object) string {
		id := s.opens(marta, product, object{"deposit": with(object{"amount": "10000", "term": n}, more)}, "")
		s.deposits(id, "10000", nil, "")
		return id
	}
	ends := func(id, expected string) {
		t.Helper()
		s.about(id, "status", object{"what": "close", "reason": "Needs the money", "payment_type_id": s.bank()}, expected)
	}
	soon, later, second, long := term(fixed, 28, nil), term(fixed, 28, nil), term(whole, 28, nil), term(monthly, 2, nil)
	savings := s.opens(marta, s.savingsProduct("Plain savings", object{"rate": "0"}), nil, "")
	s.deposits(savings, "1", nil, "")
	gives := term(monthly, 2, object{"interest_to": savings})
	ends(soon, "locked_in")
	if x := s.read("/accounts/" + soon + "/ending"); x["why_not"] == nil {
		t.Errorf("a deposit that is locked: %v", x)
	}
	s.nights("2025-12-04")
	ends(soon, "")
	s.expect("no interest before a week", s.moved(soon), "withdrawal -9997.00 2025-12-04, charge -3.00 2025-12-04, deposit 10000.00 2025-12-01")
	s.balanced()

	// Kept 14 days: the chart says 8, less 2: 23.01, tax 1.15.
	s.nights("2025-12-15")
	today := s.read("/accounts/" + later + "/ending")["today"].(object)
	if words(today["rate"], today["interest"], today["tax"], today["charges"], today["paid_out"]) != "6 23.01 1.15 3.00 10018.86" {
		t.Errorf("what the client gets today: %v", today)
	}
	s.expect("nothing was booked", s.moved(later), "deposit 10000.00 2025-12-01")
	ends(later, "")
	s.expect("closed early", s.moved(later), "withdrawal -10018.86 2025-12-15, charge -3.00 2025-12-15, tax -1.15 2025-12-15, interest 23.01 2025-12-15, deposit 10000.00 2025-12-01")
	// The agreed 10, less 2: 30.68, tax 1.53.
	ends(second, "")
	s.expect("with the rate of the whole term", strings.Split(s.moved(second), ", ")[0], "withdrawal -10029.15 2025-12-15")
	s.balanced()

	// Interest that was posted with the agreed rate is corrected.
	s.nights("2026-01-02")
	s.expect("the first month", s.moved(long), "interest 67.95 2026-01-01, deposit 10000.00 2025-12-01") // 31 days, 8 percent
	s.expect("the interest goes away", s.moved(gives), "transfer -67.95 2026-01-01, interest 67.95 2026-01-01, deposit 10000.00 2025-12-01")
	s.expect("and comes here", s.money(savings), "68.95 68.95")
	ends(long, "")
	// 32 days with 4 percent: 33.97 in December and 1.10 for one day.
	s.expect("less than was posted", s.moved(long), "withdrawal -10035.07 2026-01-02, interest 1.10 2026-01-02, interest -33.98 2026-01-01, interest 67.95 2026-01-01, deposit 10000.00 2025-12-01")
	s.balanced()
	s.nights("2026-02-01")
	if x := s.read("/accounts/" + gives); words(x["account"].(object)["balance"], x["term"].(object)["status"]) != "10000.00 ended" || s.money(savings) != "136.90 136.90" {
		t.Errorf("after two months: %v", x["term"])
	}
	s.troubles(0)
	s.balanced()
}

func TestDepositsAndDaysOff(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-14")
	marta := s.people(bole, "Marta")[0].(string)
	ids := map[string]string{}
	for _, how := range []string{"keep", "next", "next_earning"} {
		ids[how] = s.opens(marta, s.deposit("fixed_deposit", map[string]string{"keep": "Kept", "next": "Next", "next_earning": "Earning"}[how]+" day", object{"day_off": how}), object{"deposit": object{"amount": "10000", "term": 14}}, "")
		s.deposits(ids[how], "10000", object{"value_on": "2025-12-15"}, "date_wrong")
		s.deposits(ids[how], "10000", nil, "")
	}
	// The last day is Sunday, 28 December. The office opens on Monday.
	s.nights("2025-12-28")
	state := func(how string) string {
		x := s.term(ids[how])
		return words(x["status"], x["until_on"], x["pay_on"], s.money(ids[how]))
	}
	s.expect("pay on that day", state("keep"), "ended 2025-12-28 <nil> 10030.68 10030.68")
	s.expect("without interest", state("next"), "waits 2025-12-28 2025-12-29 10030.68 0.00")
	s.expect("with interest", state("next_earning"), "open 2025-12-29 <nil> 10000.00 0.00")
	s.nights("2025-12-29")
	s.expect("paid later", state("next"), "ended 2025-12-28 2025-12-29 10030.68 10030.68")
	s.expect("paid later with interest", state("next_earning"), "ended 2025-12-29 <nil> 10032.88 10032.88")
	s.troubles(0)
	s.balanced()
}

func TestRecurringDeposits(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-01")
	marta := s.people(bole, "Marta")[0].(string)
	form := object{"deposit_usual": "100", "deposit_least": "10", "term_least": 4, "term_multiple": nil, "term_most": 12, "term_unit": "weeks", "every": 1, "unit": "weeks",
		"chart": []object{{"term_from": 1, "amount_from": "0", "rate": "10"}}}
	strict := s.deposit("recurring_deposit", "School fees", with(form, object{"mandatory": true, "missed_days": 1, "missed_longer": true, "missed_less": "4", "missed_from": 2,
		"charges": []string{s.charge("Missed deposit", "missed", "", object{"type": "amount", "percent": "5"})}}))
	free := s.deposit("recurring_deposit", "Easy saving", with(form, object{"extra_forward": true, "withdrawals": true}))
	agree := object{"deposit": object{"amount": "100", "term": 4}}
	id, easy := s.opens(marta, strict, agree, ""), s.opens(marta, free, agree, "")
	s.opens(marta, free, object{"deposit": object{"amount": "100", "term": 4, "on_end": "renew_all"}}, "field_wrong")
	s.deposits(id, "99", nil, "too_little")
	s.deposits(id, "200", nil, "too_much")
	s.deposits(id, "100", nil, "")
	s.deposits(id, "101", nil, "too_much")
	s.deposits(id, "40", nil, "") // for the next week
	s.deposits(easy, "401", nil, "")
	s.withdraws(easy, "50", nil, "")
	s.withdraws(id, "50", nil, "term_runs")
	if x := s.term(id); words(x["count"], x["until_on"], x["late"], x["parts"].([]any)[1].(object)["paid"]) != "4 2025-12-29 0 40.00" {
		t.Errorf("a recurring deposit: %v", x)
	}
	s.nights("2025-12-11")
	// The second part was due on the 8th: 60 are missing, that costs 3.
	x := s.read("/accounts/" + id)
	if y := x["term"].(object); words(y["late"], y["until_on"], y["less"]) != "1 2026-01-05 <nil>" {
		t.Errorf("after one missed deposit: %v", y)
	}
	if c := named(x["charges"].([]any), "Missed deposit"); c["amount"] != "3.00" {
		t.Errorf("the charge: %v", c)
	}
	s.deposits(id, "60", nil, "")
	s.nights("2025-12-18")
	if y := s.term(id); words(y["late"], y["until_on"], y["less"]) != "2 2026-01-12 4" {
		t.Errorf("after two missed deposits: %v", y)
	}
	s.deposits(id, "100", nil, "")
	s.nights("2025-12-22")
	s.deposits(id, "100", nil, "")
	s.deposits(id, "1", nil, "term_full")
	s.balanced()
	s.nights("2026-01-12")
	// With 6 percent for all days: 140 for 10 days, 197 for 7 (after 60 more
	// and the charge of 3), 292 for 4 and 392 for 21 are 2.00.
	if y := s.read("/accounts/" + id); y["term"].(object)["status"] != "ended" {
		t.Errorf("at the end: %v", y["term"])
	}
	s.expect("the interest", strings.Split(s.moved(id), ", ")[0], "interest 2.00 2026-01-12")
	s.expect("the easy one", s.moved(easy), "interest 2.69 2025-12-29, withdrawal -50.00 2025-12-01, deposit 401.00 2025-12-01")
	s.troubles(0)
	s.balanced()
}

func TestStandingInstructions(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-01")
	who := s.people(bole, "Marta", "Yonas")
	marta, yonas := who[0].(string), who[1].(string)
	product := s.savingsProduct("Plain savings", object{"rate": "0", "charges": []string{s.charge("Withdrawal fee", "withdrawal", "2", nil)}})
	from, to := s.opens(marta, product, nil, ""), s.opens(yonas, product, nil, "")
	s.deposits(from, "250", nil, "")
	s.deposits(to, "1", nil, "")
	add := func(account string, more object, expected string) string {
		t.Helper()
		id := newID()
		s.put("/accounts/"+account+"/instructions/"+id, with(object{"name": "Rent share", "to_id": to, "amount": "100", "every": 1, "unit": "weeks", "first_on": "2025-12-02", "tries": 2}, more), expected)
		return id
	}
	add(from, object{"to_id": from}, "field_wrong")
	add(from, object{"first_on": "2025-11-30"}, "date_wrong")
	add(from, object{"until_on": "2025-12-01"}, "date_wrong")
	add(from, object{"amount": "0"}, "field_wrong")
	id := add(from, object{"until_on": "2025-12-31"}, "")
	once := add(from, object{"name": "Birthday", "amount": "5", "every": 0, "first_on": "2025-12-03", "tries": 0}, "")
	runs := func() string {
		var out []string
		for _, x := range s.read("/accounts/" + from)["standing"].([]any) {
			if x := x.(object); x["id"] == id {
				for _, r := range x["runs"].([]any) {
					r := r.(object)
					out = append(out, words(r["due_on"], r["status"], r["tries"]))
				}
			}
		}
		return strings.Join(out, ", ")
	}
	s.nights("2025-12-02")
	s.expect("before the day", s.money(from), "250.00 250.00")
	s.nights("2025-12-03")
	s.expect("on its day, without a fee", s.money(from), "150.00 150.00")
	s.nights("2025-12-04")
	s.expect("the other one, once", s.money(from), "145.00 145.00")
	s.nights("2025-12-10")
	s.expect("a week later", s.money(from), "45.00 45.00")
	s.nights("2025-12-17") // due on the 16th, with too little money
	s.expect("too little money", runs(), "2025-12-16 again 1, 2025-12-09 paid 1, 2025-12-02 paid 1")
	s.deposits(from, "100", nil, "")
	s.nights("2025-12-18")
	s.expect("the next day", s.money(from), "45.00 45.00")
	s.expect("paid with the second try", runs(), "2025-12-16 paid 2, 2025-12-09 paid 1, 2025-12-02 paid 1")
	s.nights("2025-12-26") // due on the 23rd, the last try is on the 25th
	s.expect("not paid", strings.Split(runs(), ", ")[0], "2025-12-23 failed 3")
	s.deposits(from, "500", nil, "")
	s.nights("2025-12-31")
	s.expect("the last time", s.money(from), "445.00 445.00")
	list := s.items("/standing-instructions?search=Yonas")
	if len(list) != 2 || named(list, "Birthday")["status"] != "done" || named(list, "Rent share")["status"] != "done" {
		t.Errorf("the list: %v", list)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM accounts.tell WHERE kind LIKE 'accounts.standing%'`); n != 3 {
		t.Errorf("%d messages, want 3", n)
	}
	s.put("/accounts/"+from+"/instructions/"+once+"/end", object{"reason": "Over"}, "not_found")
	last := add(from, object{"first_on": "2026-01-05"}, "")
	s.put("/accounts/"+from+"/instructions/"+last+"/end", object{"reason": "Moved"}, "")
	s.troubles(0)
	s.balanced()
}

func TestSignaturesAndNotices(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-01")
	who := s.people(bole, "Marta", "Yonas", "Tigist")
	marta, yonas, tigist := who[0].(string), who[1].(string), who[2].(string)
	joint := s.savingsProduct("Together savings", object{"rate": "0", "account_type": s.accountType("Joint", object{"owners_least": 2, "owners_most": 3, "signing": "all"})})
	owner := func(id string) object { return object{"client_id": id, "role": "owner"} }
	id := s.opens(marta, joint, object{"people": []any{owner(yonas)}}, "")
	other := s.opens(marta, joint, object{"people": []any{owner(yonas)}}, "")
	s.deposits(id, "1000", nil, "")
	s.deposits(other, "1", nil, "")
	order := func(item, what string, body object, expected string) {
		t.Helper()
		s.put("/accounts/"+id+"/payment-orders/"+item+what, body, expected)
	}
	state := func(item string) string {
		for _, x := range s.read("/accounts/" + id)["payment_orders"].([]any) {
			if x := x.(object); x["id"] == item {
				return words(x["status"], x["needed"], len(x["signed"].([]any)))
			}
		}
		return "nothing"
	}
	one, two := newID(), newID()
	order(one, "", object{"kind": "withdrawal", "amount": "100", "signed_by": []string{tigist}}, "not_a_signer")
	order(one, "", object{"kind": "transfer", "amount": "100", "signed_by": []string{}}, "field_missing")
	order(one, "", object{"kind": "withdrawal", "amount": "100", "signed_by": []string{marta}}, "")
	s.expect("one signature", state(one), "waiting 2 1")
	s.withdraws(id, "100", object{"order_id": one}, "signatures_missing")
	order(one, "/signatures", object{"signed_by": []string{marta}}, "signed_already")
	order(one, "/signatures", object{"signed_by": []string{yonas}}, "")
	s.expect("both", state(one), "ready 2 2")
	s.withdraws(id, "101", object{"order_id": one}, "other_order")
	s.withdraws(id, "100", object{"order_id": one}, "")
	s.withdraws(id, "100", object{"order_id": one}, "order_over")
	s.expect("paid", state(one), "paid 2 2")
	order(two, "", object{"kind": "transfer", "to_id": other, "amount": "50", "until_on": "2025-12-01", "signed_by": []string{yonas, marta}}, "")
	s.does("/accounts/"+id+"/transfers", object{"to_id": other, "amount": "50", "order_id": two}, "")
	s.expect("after both payments", s.money(id), "850.00 850.00")
	three := newID()
	order(three, "", object{"kind": "withdrawal", "amount": "5", "until_on": "2025-12-01", "signed_by": []string{yonas, marta}}, "")
	four := newID()
	order(four, "", object{"kind": "withdrawal", "amount": "5", "signed_by": []string{marta}}, "")
	order(four, "/end", object{"reason": "Not wanted"}, "")
	order(four, "/signatures", object{"signed_by": []string{yonas}}, "order_over")

	// Money after a notice.
	call := s.savingsProduct("Call money", object{"rate": "0", "account_type": s.accountType("Notice", object{"withdraw": "notice", "notice_days": 2})})
	n := s.opens(marta, call, nil, "")
	s.deposits(n, "1000", nil, "")
	first, second := newID(), newID()
	s.put("/accounts/"+id+"/notices/"+first, object{"amount": "1"}, "no_notice")
	s.put("/accounts/"+n+"/notices/"+first, object{"amount": "1001"}, "too_much")
	s.put("/accounts/"+n+"/notices/"+first, object{"amount": "300"}, "")
	s.withdraws(n, "300", nil, "notice_needed")
	s.nights("2025-12-02")
	s.withdraws(id, "5", object{"order_id": three}, "order_over")
	s.put("/accounts/"+n+"/notices/"+second, object{"amount": "100"}, "")
	s.nights("2025-12-03")
	s.withdraws(n, "301", nil, "notice_needed")
	s.withdraws(n, "200", nil, "")
	paid := s.withdraws(n, "100", nil, "")
	s.withdraws(n, "1", nil, "notice_needed")
	s.does("/account-entries/"+paid["entry_id"].(string)+"/undoing", object{"reason": "Too much"}, "")
	s.withdraws(n, "100", nil, "")
	s.about(n, "status", object{"what": "close", "reason": "Away", "payment_type_id": s.bank()}, "notice_needed")
	s.put("/accounts/"+n+"/notices/"+second+"/end", object{"reason": "Stays"}, "")
	third := newID()
	s.put("/accounts/"+n+"/notices/"+third, object{"amount": "700"}, "")
	s.nights("2025-12-05")
	s.about(n, "status", object{"what": "close", "reason": "Away", "payment_type_id": s.bank()}, "")
	s.troubles(0)
	s.balanced()
}
