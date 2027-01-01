package app

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"binascore.local/backend/core/internal/jobs"
)

// nights runs the real day end until a business date.
func (s tester) nights(until string) {
	s.t.Helper()
	e := jobs.Engine{Jobs: regularJobs(&s.app.accounts, &s.app.shares, &s.app.loans, &s.app.phoneLoans), Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC) }}
	for range 3000 {
		if s.businessDate() >= until {
			return
		}
		before := s.businessDate()
		if err := e.Work(ctx, s.in().Pool); err != nil {
			s.t.Fatal(err)
		}
		if s.businessDate() == before && s.copy.db.Count(s.t, `SELECT count(*) FROM jobs.part WHERE state = 'failed'`) > 0 {
			var why string
			if err := s.copy.db.App.QueryRow(ctx, `SELECT step || ': ' || error FROM jobs.part WHERE state = 'failed' LIMIT 1`).Scan(&why); err != nil {
				s.t.Fatal(err)
			}
			s.t.Fatal("the day end stopped: " + why)
		}
	}
	s.t.Fatalf("the date is still %s", s.businessDate())
}

func (s tester) troubles(want int) {
	s.t.Helper()
	if n := s.copy.db.Count(s.t, `SELECT count(*) FROM jobs.trouble`); n != want {
		var why string
		_ = s.copy.db.App.QueryRow(ctx, `SELECT coalesce(max(error), '') FROM jobs.trouble`).Scan(&why)
		s.t.Errorf("%d records with trouble: %s", n, why)
	}
}

// savingsTerms is a product without a tax. More goes on top.
func (s tester) savingsTerms(more object) object {
	return with(object{"currency": "ETB", "rate": "7", "compounding": "monthly", "posted": "monthly", "calculated_on": "daily", "days_year": "365", "method_accounting": "accrual",
		"control": s.account("21100"), "reference": s.account("10200"), "interest_expense": s.account("51100"), "interest_payable": s.account("21500"), "fee_income": s.account("41200")}, more)
}

func (s tester) savingsProduct(name string, more object) string {
	s.t.Helper()
	return s.add("/products/savings", name, s.savingsTerms(more), object{"balance": "10000", "date": "2027-01-01", "months": 1})
}

func (s tester) accountType(name string, more object) string {
	s.t.Helper()
	form := with(object{"family": "everyday", "owners_least": 1, "owners_most": 1, "signing": "any", "person": true, "withdraw": "any"}, more)
	return s.add("/products/account_type", name, form, object{"owners": form["owners_least"]})
}

func (s tester) tax(name, percent string) string {
	s.t.Helper()
	one := s.add("/prices/tax_component", name, object{"percent": percent, "credit_account": s.account("22900")}, object{"amount": "1000"})
	return s.add("/prices/tax_group", name+" group", object{"components": []string{one}}, object{"amount": "1000"})
}

func (s tester) charge(name, when, amount string, more object) string {
	s.t.Helper()
	return s.add("/prices/charge", name, with(object{"applies_to": "savings", "currency": "ETB", "savings_when": when, "type": "flat", "amount": amount, "paid_by": "regular"}, more), object{"amount": "1000"})
}

func (s tester) bank() string { return s.item("/payment-types", "Bank transfer") }

func (s tester) opens(client any, product string, more object, expected string) string {
	s.t.Helper()
	id := newID()
	s.put("/accounts/"+id+"/opening", with(object{"client_id": client, "product_id": product, "people": []any{}}, more), expected)
	return id
}

func (s tester) deposits(account, amount string, more object, expected string) object {
	s.t.Helper()
	return s.does("/accounts/"+account+"/deposits", with(object{"amount": amount, "payment_type_id": s.bank()}, more), expected)
}

func (s tester) withdraws(account, amount string, more object, expected string) object {
	s.t.Helper()
	return s.does("/accounts/"+account+"/withdrawals", with(object{"amount": amount, "payment_type_id": s.bank()}, more), expected)
}

// money gives what an account has: the balance and what can be taken out.
func (s tester) money(account string) string {
	s.t.Helper()
	a := s.read("/accounts/" + account)["account"].(object)
	return words(a["balance"], a["available"])
}

func (s tester) moved(account string) string {
	s.t.Helper()
	var out []string
	for _, m := range s.items("/accounts/" + account + "/movements?limit=200") {
		m := m.(object)
		out = append(out, words(m["kind"], m["amount"], m["value_on"]))
	}
	return strings.Join(out, ", ")
}

// about changes an account with the version of now.
func (s tester) about(account, what string, body object, expected string) {
	s.t.Helper()
	s.put("/accounts/"+account+"/"+what, with(body, object{"version": s.read("/accounts/" + account)["version"]}), expected)
}

// balanced compares the movements of all accounts with the balances of the ledger.
func (s tester) balanced() {
	s.t.Helper()
	s.booksFit()
	if n := s.copy.db.Count(s.t, `SELECT count(*) FROM ledger.customer_account c JOIN accounts.account a ON a.id = c.id
		WHERE c.balance <> coalesce((SELECT sum(m.amount) FROM accounts.movement m WHERE m.account_id = a.id), 0) OR c.office_id <> a.office_id
			OR c.balance <> coalesce((SELECT m.balance FROM accounts.movement m WHERE m.account_id = a.id ORDER BY m.id DESC LIMIT 1), 0)`); n > 0 {
		s.t.Errorf("%d accounts have another balance than their movements", n)
	}
	// What is owed as interest is what the accounts have earned.
	if n := s.copy.db.Count(s.t, `SELECT count(*) FROM (SELECT coalesce((SELECT sum(booked) FROM accounts.interest i JOIN accounts.account a ON a.id = i.account_id JOIN products.item p ON p.id = a.product_id WHERE p.name <> 'Paid only'), 0) AS earned,
		coalesce((SELECT sum(l.credit - l.debit) FROM ledger.line l JOIN ledger.account a ON a.id = l.account_id WHERE a.code = '21500'), 0) AS owed) x WHERE earned <> owed`); n > 0 {
		s.t.Error("the interest payable is not what the accounts have earned")
	}
}

func TestSavingsFromTheFirstDayToTheLast(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-24")
	s.noLevelAmounts()
	who := s.people(bole, "Marta", "Yonas")
	product := s.savingsProduct("Voluntary savings", object{"opening_least": "100", "balance_enforced": true, "balance_least": "50", "withholding": true, "tax_group": s.tax("Interest tax", "5"),
		"charges": []string{s.charge("Opening fee", "opening", "20", nil), s.charge("Withdrawal fee", "withdrawal", "2", object{"tax_group": s.tax("VAT", "15")}), s.charge("Monthly fee", "monthly", "10", nil)}})
	form := s.read("/account-form?kind=savings&client=" + who[0].(string))
	if x := form["items"].([]any)[0].(object); x["name"] != "Voluntary savings" || len(x["why_not"].([]any)) != 0 || x["opening_least"] != "100.00" {
		t.Errorf("the form: %v", x)
	}
	id := s.opens(who[0], product, nil, "")
	a := s.read("/accounts/" + id)
	if x := a["account"].(object); x["status"] != "pending" || len(x["number"].(string)) != 13 || x["balance"] != "0.00" {
		t.Errorf("a new account: %v", x)
	}
	s.withdraws(id, "10", nil, "account_pending")
	s.deposits(id, "99", nil, "too_little")
	s.deposits(id, "100.001", nil, "too_many_decimals")
	s.deposits(id, "100", object{"payment_type_id": s.item("/payment-types", "Cash")}, "cash_at_counter")
	s.deposits(id, "100", object{"value_on": "2025-12-25"}, "date_wrong")
	paid := s.deposits(id, "10000", object{"reference": "TT-17"}, "")
	if paid["balance"] != "9980.00" || paid["receipt"] == nil {
		t.Errorf("the first deposit: %v", paid)
	}
	s.expect("after the opening", s.money(id), "9980.00 9930.00")
	s.withdraws(id, "9930", nil, "not_enough_money") // the fee does not fit any more
	s.withdraws(id, "100", nil, "")
	s.expect("after a withdrawal", s.money(id), "9877.70 9827.70")
	s.expect("movements", s.moved(id), "charge_tax -0.30 2025-12-24, charge -2.00 2025-12-24, withdrawal -100.00 2025-12-24, charge -20.00 2025-12-24, deposit 10000.00 2025-12-24")
	s.balanced()

	// December: 8 days with 9877.70 at 7 % of 365 days = 15.15, tax 0.76. The
	// month of the opening costs nothing.
	s.nights("2025-12-28")
	s.balanced()
	if got := s.read("/accounts/" + id)["interest"]; got != "7.58" { // 4 days
		t.Errorf("interest of four days: %v", got)
	}
	s.nights("2026-01-01")
	s.troubles(0)
	s.expect("after December", s.moved(id)[:62], "tax -0.76 2026-01-01, interest 15.15 2026-01-01, charge_tax -0")
	s.expect("the balance", s.money(id), "9892.09 9842.09")
	s.balanced()

	// A deposit that lay there since Christmas. The interest of December is
	// corrected in the night, on today's date and with the day it counts from.
	s.nights("2026-01-05")
	s.deposits(id, "1000", object{"value_on": "2025-12-25"}, "")
	s.nights("2026-01-06")
	// 1 day 9877.70 and 7 days 10877.70 = 16.50, tax 0.83 (16.4968 -> 16.50).
	s.expect("the correction", s.moved(id)[:77], "tax -0.07 2026-01-01, interest 1.35 2026-01-01, deposit 1000.00 2025-12-25, t")
	s.balanced()
	// The same account without the mistake has the same interest.
	twin := s.copy.db.Count(t, `SELECT count(*) FROM accounts.interest WHERE again_from IS NOT NULL`)
	if twin != 0 {
		t.Error("something still waits to be counted again")
	}

	// It is taken back. The account is as if it had never been there.
	entry := ""
	for _, m := range s.items("/accounts/" + id + "/movements") {
		if m := m.(object); m["kind"] == "deposit" && m["amount"] == "1000.00" {
			entry = m["entry_id"].(string)
			if m["may_undo"] != true {
				t.Error("the deposit cannot be taken back")
			}
		} else if m["kind"] == "interest" {
			s.does("/account-entries/"+m["entry_id"].(string)+"/undoing", object{"reason": "Wrong"}, "not_undoable")
		}
	}
	s.does("/account-entries/"+entry+"/undoing", object{"reason": "It was for somebody else"}, "")
	s.does("/account-entries/"+entry+"/undoing", object{"reason": "Again"}, "already_undone")
	s.nights("2026-01-07")
	s.expect("the balance as before", s.money(id), "9892.09 9842.09")
	s.balanced()

	// The end of January: the fee of the month, then the interest.
	s.nights("2026-02-01")
	s.troubles(0)
	// 30 days 9892.09 and one with 9882.09 at 7 %: 58.81, tax 2.94.
	s.expect("after January", s.money(id), "9937.96 9887.96")
	s.balanced()

	// Another account of somebody else; money goes there, and the rest at the
	// end.
	other := s.opens(who[1], product, nil, "")
	s.does("/accounts/"+id+"/transfers", object{"to_id": other, "amount": "50"}, "too_little") // less than the first deposit
	s.does("/accounts/"+id+"/transfers", object{"to_id": id, "amount": "50"}, "field_wrong")
	s.does("/accounts/"+id+"/transfers", object{"to_id": other, "amount": "500", "note": "Rent"}, "")
	s.expect("the other one", s.money(other), "480.00 430.00")
	s.ask("DELETE", "/accounts/"+id, nil, "not_found")
	if got := s.does("/clients/"+who[0].(string)+"/status", object{"version": s.version(who[0].(string)), "status": "closed", "reason": "Moved away"}, "client_holds"); !strings.Contains(fmt.Sprint(got), "is open") {
		t.Errorf("closing the client: %v", got)
	}
	s.about(id, "status", object{"what": "close", "reason": "The client moves away"}, "field_missing")
	s.about(id, "status", object{"what": "close", "reason": "The client moves away", "to_id": other}, "")
	s.expect("closed", s.money(id), "0.00 0.00")
	if x := s.read("/accounts/" + id); x["account"].(object)["status"] != "closed" || x["closed_on"] != "2026-02-01" {
		t.Errorf("closed: %v", x)
	}
	s.deposits(id, "10", nil, "account_over")
	s.balanced()
	s.nights("2026-02-03")
	s.troubles(0)
	s.balanced()
}

// Payments that come late, with the day on which they were made, must bring
// every account to the same cent as an account where nothing came late.
func TestLatePaymentsBringTheSameInterest(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-11-25")
	s.noLevelAmounts()
	who := s.people(bole, "Marta", "Yonas")
	tax := s.tax("Interest tax", "5")
	for name, more := range map[string]object{"Monthly": nil, "Average": {"calculated_on": "average", "compounding": "daily"}, "Quarterly": {"posted": "quarterly", "days_year": "360"}, "Overdrawn": {"overdraft": true, "overdraft_limit": "50000", "overdraft_rate": "18",
		"overdraft_portfolio": s.account("12100"), "overdraft_income": s.account("41100")}, "Paid only": {"method_accounting": "cash", "interest_payable": nil}} {
		terms := object{"withholding": true, "tax_group": tax}
		for k, v := range more {
			if terms[k] = v; v == nil {
				delete(terms, k)
			}
		}
		full := with(s.savingsTerms(nil), terms)
		if name == "Paid only" {
			delete(full, "interest_payable")
		}
		product := s.add("/products/savings", name, full, object{"balance": "10000", "date": "2027-01-01", "months": 1})
		for _, client := range who {
			id := s.opens(client, product, nil, "")
			if name == "Overdrawn" {
				s.about(id, "overdraft", object{"amount": "20000"}, "")
			}
			s.deposits(id, "3000", nil, "")
		}
	}
	// what each account gets: the day, the amount, and when the late one is told.
	plan := []struct{ on, amount, told string }{{"2025-11-29", "1500", "2025-12-03"}, {"2025-12-02", "-800", ""}, {"2025-12-09", "7000.55", "2026-01-05"}, {"2025-12-20", "-2000", ""}, {"2025-12-31", "123.45", "2026-01-02"}, {"2026-01-01", "77", "2026-01-31"}}
	first, late := s.items("/accounts?client="+who[0].(string)), s.items("/accounts?client="+who[1].(string))
	id := func(list []any, n int) string { return list[n].(object)["id"].(string) }
	for _, on := range []string{"2025-11-29", "2025-12-02", "2025-12-03", "2025-12-09", "2025-12-20", "2025-12-31", "2026-01-01", "2026-01-02", "2026-01-05", "2026-01-31"} {
		s.nights(on)
		for _, p := range plan {
			for n := range first {
				switch {
				case strings.HasPrefix(p.amount, "-"):
					if p.on == on {
						s.withdraws(id(first, n), p.amount[1:], nil, "")
						s.withdraws(id(late, n), p.amount[1:], nil, "")
					}
				default:
					if p.on == on {
						s.deposits(id(first, n), p.amount, nil, "")
					}
					if p.told == on {
						s.deposits(id(late, n), p.amount, object{"value_on": p.on}, "")
					}
				}
			}
		}
	}
	s.nights("2026-02-02")
	s.troubles(0)
	for n := range first {
		a, b := s.read("/accounts/"+id(first, n)), s.read("/accounts/"+id(late, n))
		if x, y := words(a["account"].(object)["balance"], a["interest"]), words(b["account"].(object)["balance"], b["interest"]); x != y {
			t.Errorf("%s: on time %s, late %s\n%s\n%s", a["account"].(object)["product"].(object)["name"], x, y, s.moved(id(first, n)), s.moved(id(late, n)))
		}
	}
	s.balanced()
}

func TestAccountsOfSeveralPeople(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-24")
	who := s.people(bole, "Marta", "Yonas", "Tigist", "Dawit")
	marta, yonas, tigist, dawit := who[0].(string), who[1].(string), who[2].(string), who[3].(string)
	owner, signer := func(id string) object { return object{"client_id": id, "role": "owner"} }, func(id string) object { return object{"client_id": id, "role": "signer"} }

	joint := s.savingsProduct("Together savings", object{"account_type": s.accountType("Joint", object{"owners_least": 2, "owners_most": 3, "signing": "two", "all_above": "1000"})})
	s.opens(marta, joint, nil, "owners_number")
	s.opens(marta, joint, object{"people": []any{owner(marta)}}, "twice")
	s.opens(marta, joint, object{"people": []any{signer(yonas)}}, "no_signers")
	s.opens(marta, joint, object{"people": []any{owner(yonas)}, "signing": "any"}, "signing_too_loose")
	id := s.opens(marta, joint, object{"people": []any{owner(yonas), owner(tigist)}}, "")
	s.deposits(id, "5000", nil, "")
	s.withdraws(id, "100", nil, "signatures_missing")
	s.withdraws(id, "100", object{"signed_by": []string{marta, marta}}, "signatures_missing")
	s.withdraws(id, "100", object{"signed_by": []string{marta, dawit}}, "not_a_signer")
	s.withdraws(id, "100", object{"signed_by": []string{marta, tigist}}, "")
	s.withdraws(id, "1001", object{"signed_by": []string{marta, tigist}}, "signatures_missing")
	s.withdraws(id, "1001", object{"signed_by": []string{marta, tigist, yonas}}, "")
	if list := s.items("/accounts?client=" + tigist); len(list) != 1 {
		t.Errorf("the accounts of an owner: %v", list)
	}
	s.about(id, "people", object{"people": []any{owner(yonas)}, "signing": "all"}, "")
	if x := s.read("/accounts/" + id); x["signing"] != "all" || len(x["people"].([]any)) != 1 || x["all_above"] != "1000.00" {
		t.Errorf("after Tigist left: %v", x)
	}
	s.withdraws(id, "10", object{"signed_by": []string{marta, tigist}}, "not_a_signer")

	// A group has no hands: only those who were named sign for it.
	group := s.group(bole, "Abay", []any{yonas, tigist, dawit}, nil)
	ofGroup := s.savingsProduct("Many savings", object{"account_type": s.accountType("Group", object{"person": false, "group": true, "signers": true, "signing": "two"})})
	s.opens(marta, ofGroup, object{"people": []any{signer(yonas), signer(tigist)}}, "client_does_not_fit")
	s.opens(group, ofGroup, object{"people": []any{signer(yonas)}}, "signers_missing")
	id = s.opens(group, ofGroup, object{"people": []any{signer(yonas), signer(tigist)}}, "")
	s.deposits(id, "300", nil, "")
	s.withdraws(id, "100", object{"signed_by": []string{group, yonas}}, "not_a_signer")
	s.withdraws(id, "100", object{"signed_by": []string{tigist, yonas}}, "")
	s.does("/clients/"+tigist+"/status", object{"version": s.version(tigist), "status": "closed", "reason": "Moved away"}, "client_holds")

	// Women only, and with an age.
	women := s.savingsProduct("Lady savings", object{"account_type": s.accountType("Women", object{"gender": "Female", "age_least": 18, "age_most": 60})})
	s.opens(marta, women, nil, "")
	man := s.registers(person(bole, "Abel", "Of Abel", "0911999888", object{"person": object{"first_name": "Abel", "last_name": "Of Abel", "born_on": "1990-05-14", "gender": "Male"}}))
	s.opens(man, women, nil, "client_does_not_fit")
	form := s.read("/account-form?kind=savings&client=" + man)
	if why := named(form["items"].([]any), "Lady savings")["why_not"]; fmt.Sprint(why) != "[Only for clients with the gender Female.]" {
		t.Errorf("why not: %v", why)
	}

	// A child: the guardian acts until the child is 18. Then the child brings
	// papers, becomes a client and takes the account.
	child := s.savingsProduct("Young savings", object{"account_type": s.accountType("Child", object{"family": "people", "guardian": true, "guardian_until": 18, "age_most": 17})})
	s.opens(marta, child, nil, "field_missing")
	s.opens(marta, child, object{"child": object{"name": "Liya", "born_on": "2005-01-01"}}, "age_wrong")
	id = s.opens(marta, child, object{"child": object{"name": "Liya", "born_on": "2007-12-26"}}, "")
	s.deposits(id, "500", nil, "")
	s.withdraws(id, "100", nil, "")
	s.about(id, "people", object{"client_id": man, "people": []any{}, "signing": "any"}, "owner_stays")
	s.nights("2025-12-26")
	s.withdraws(id, "100", nil, "child_grown")
	if x := s.read("/accounts/" + id); x["child_grown"] != true {
		t.Errorf("the child: %v", x)
	}
	s.deposits(id, "50", nil, "")
	s.about(id, "people", object{"client_id": man, "people": []any{}, "signing": "any"}, "not_the_child")
	liya := s.registers(person(bole, "Liya", "Of Marta", "0911999777", object{"person": object{"first_name": "Liya", "last_name": "Of Marta", "born_on": "2007-12-26", "gender": "Female"}}))
	s.about(id, "people", object{"client_id": liya, "people": []any{}, "signing": "any"}, "")
	s.withdraws(id, "100", nil, "")

	// Saving for something.
	goal := s.savingsProduct("Aim savings", object{"account_type": s.accountType("Goal", object{"withdraw": "goal", "balance_most": "2000"})})
	s.opens(marta, goal, nil, "field_missing")
	id = s.opens(marta, goal, object{"goal": object{"name": "School", "amount": "1000"}}, "")
	s.deposits(id, "2001", nil, "balance_too_high")
	s.deposits(id, "900", nil, "")
	s.withdraws(id, "100", nil, "goal_not_reached")
	s.deposits(id, "100", nil, "")
	s.withdraws(id, "100", nil, "")
	s.troubles(0)
	s.balanced()
}

// The client hears of every step, and in the end the
// money goes to the authority in one payment.
func TestUnclaimedMoney(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-24")
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	product := s.savingsProduct("Voluntary savings", object{"rate": "0", "dormancy": true, "days_inactive": 4, "days_dormant": 8, "days_unclaimed": 14, "unclaimed": s.account("21600")})
	opened := func(client any, amount string) string {
		id := s.opens(client, product, nil, "")
		s.deposits(id, amount, nil, "")
		return id
	}
	who := s.people(bole, "Marta", "Yonas", "Hana")
	marta, yonas, hana := opened(who[0], "100"), opened(who[1], "250.50"), opened(who[2], "70")
	sara := opened(s.people(piassa, "Sara")[0], "1000")
	told := func(kind string, want int) {
		t.Helper()
		if n := s.copy.db.Count(t, `SELECT count(*) FROM accounts.tell WHERE kind = $1`, kind); n != want {
			t.Errorf("%s: %d messages %s, not %d", s.businessDate(), n, kind, want)
		}
	}
	status := func(id string) string { return s.read("/accounts/" + id)["account"].(object)["status"].(string) }
	s.nights("2025-12-28")
	told("accounts.unused", 0)
	s.nights("2025-12-30")
	told("accounts.unused", 4)
	s.withdraws(hana, "70", nil, "") // nothing is left, so nobody needs to hear
	s.nights("2026-01-03")
	told("accounts.unused", 4)
	told("accounts.dormant", 3)
	if a, b := status(marta), status(hana); a != "dormant" || b != "active" {
		t.Errorf("after eight days: %s, %s", a, b)
	}
	s.nights("2026-01-06")
	told("accounts.unclaimed_soon", 3)
	if status(marta) != "dormant" {
		t.Error("the money went before its day")
	}
	stop := newID()
	s.put("/accounts/"+yonas+"/orders/"+stop, object{"what": "all", "reason": "Court of Bole"}, "")
	s.nights("2026-01-10")
	told("accounts.unclaimed_soon", 3)
	if a, b := status(marta), status(yonas); a != "unclaimed" || b != "dormant" {
		t.Errorf("after the last day: %s, %s", a, b)
	}

	// An account of old times is warned first, and its money moves later.
	old := opened(who[2], "30")
	s.copy.db.Exec(t, `UPDATE accounts.account SET used_on = '2001-02-03' WHERE id = $1`, old)
	s.nights("2026-01-12")
	told("accounts.unclaimed_soon", 4)
	if status(old) != "dormant" {
		t.Error("the old account was not warned first")
	}
	s.nights("2026-01-16")
	if status(old) != "unclaimed" {
		t.Error("the money of the old account did not move")
	}

	// The authority: only what is old enough on the day of the notice.
	look := func(more string) object { return s.read("/unclaimed-money?currency=ETB" + more) }
	if x := look(""); words(x["unclaimed"], x["unclaimed_amount"], x["ready"], x["ready_amount"], x["may_from"]) != "3 1130.00 1 30.00 2026-04-16" {
		t.Errorf("unclaimed money: %v", x)
	}
	rule := s.read("/unclaimed-money/rule")
	if words(rule["authority"], rule["years"], rule["days"]) != "National Bank 15 90" {
		t.Errorf("the rule: %v", rule)
	}
	s.copy.db.Exec(t, `UPDATE accounts.account SET used_on = '2010-01-01' WHERE id = $1`, sara)
	s.put("/unclaimed-money/rule", with(rule, object{"authority": "Bank of the country", "years": 15, "days": 3}), "")
	send := func(more object, expected string) string {
		t.Helper()
		id := newID()
		s.put("/handovers/"+id, with(object{"currency": "ETB", "published_on": "2026-01-13", "payment_type_id": s.bank(), "reference": "NB-17", "accounts": 2, "amount": "1030"}, more), expected)
		return id
	}
	send(object{"published_on": "2026-01-14"}, "notice_too_short")
	send(object{"payment_type_id": s.item("/payment-types", "Cash")}, "not_with_cash")
	send(object{"accounts": 1}, "unclaimed_changed")
	send(object{"amount": "1029.99"}, "unclaimed_changed")
	before := s.balance("21600")
	id := send(nil, "")
	send(nil, "unclaimed_changed")
	if s.balance("21600") == before || status(old) != "closed" || status(sara) != "closed" || status(marta) != "unclaimed" {
		t.Errorf("after the payment: %s, %s %s %s", s.balance("21600"), status(old), status(sara), status(marta))
	}
	if x := s.read("/accounts/" + sara); words(x["reason"], x["unclaimed"]) != "Sent to Bank of the country, NB-17 0.00" {
		t.Errorf("the account: %v %v", x["reason"], x["unclaimed"])
	}
	if x := s.items("/handovers")[0].(object); words(x["amount"], x["accounts"], x["authority"], x["reference"]) != "1030 2 Bank of the country NB-17" {
		t.Errorf("the payment: %v", x)
	}
	if x := look("&handover=" + id + "&limit=1"); len(x["items"].([]any)) != 1 || x["next"] == nil {
		t.Errorf("its accounts: %v", x)
	} else if y := look("&handover=" + id + "&limit=1&cursor=" + x["next"].(string)); len(y["items"].([]any)) != 1 || y["next"] != nil {
		t.Errorf("the second one: %v", y)
	}
	s.balanced()
}

func TestWhatStopsAnAccount(t *testing.T) {
	t.Parallel()
	s, bole := withClients(t, "2025-12-24")
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	marta := s.people(bole, "Marta")[0].(string)
	product := s.savingsProduct("Voluntary savings", object{"overdraft": true, "overdraft_limit": "1000", "overdraft_rate": "18", "overdraft_portfolio": s.account("12100"), "overdraft_income": s.account("41100"),
		"dormancy": true, "days_inactive": 3, "days_dormant": 5, "days_unclaimed": 8, "unclaimed": s.account("21600"), "lock_in": 1, "lock_in_unit": "days",
		"charges": []string{s.charge("Overdraft fee", "overdraft", "", object{"type": "amount", "percent": "1"}), s.charge("Book fee", "closing", "5", nil)}})
	id := s.opens(marta, product, nil, "")
	s.deposits(id, "1000", nil, "")
	s.withdraws(id, "10", nil, "locked_in")
	s.nights("2025-12-25")
	s.withdraws(id, "10", nil, "")
	stop := func(kind, item, end string, body object, expected string) {
		t.Helper()
		s.put("/accounts/"+id+"/"+kind+"/"+item+end, body, expected)
	}

	one, two, three := newID(), newID(), newID()
	stop("blocks", one, "", object{"what": "amount", "reason": "Cheque"}, "field_missing")
	stop("blocks", one, "", object{"what": "amount", "amount": "991", "reason": "Cheque"}, "not_enough_money")
	stop("blocks", one, "", object{"what": "amount", "amount": "400", "reason": "Cheque", "until_on": "2025-12-25"}, "")
	s.expect("with a hold", s.money(id), "990.00 590.00")
	s.withdraws(id, "591", nil, "not_enough_money")
	stop("orders", two, "", object{"what": "amount", "amount": "5000", "reason": "Court of Bole, 17/2018"}, "")
	s.expect("with an order", s.money(id), "990.00 0.00")
	stop("blocks", two, "/end", object{"reason": "The client asks"}, "other_source")
	stop("orders", one, "/end", object{"reason": "The client asks"}, "other_source")
	s.deposits(id, "10", nil, "")
	stop("orders", two, "/end", object{"reason": "The court ended it"}, "")
	stop("orders", two, "/end", object{"reason": "Again"}, "not_found")
	stop("blocks", three, "", object{"what": "debit", "reason": "The card was lost"}, "")
	s.withdraws(id, "1", nil, "account_blocked")
	s.deposits(id, "1", nil, "")
	if x := s.read("/accounts/" + id); x["account"].(object)["blocked"] != true || len(x["stops"].([]any)) != 3 {
		t.Errorf("a blocked account: %v", x)
	}
	four := newID()
	stop("blocks", four, "", object{"what": "all", "reason": "Fraud"}, "")
	s.deposits(id, "1", nil, "account_blocked")
	s.about(id, "status", object{"what": "close", "reason": "Away", "payment_type_id": s.bank()}, "account_blocked")
	stop("blocks", three, "/end", object{"reason": "Found again"}, "")
	stop("blocks", four, "/end", object{"reason": "No fraud"}, "")
	s.nights("2025-12-26") // the hold for the cheque ends by itself
	s.expect("after the time", s.money(id), "1001.00 1001.00")

	// Below zero, with a charge that the money does not cover later.
	s.about(id, "overdraft", object{"amount": "1001"}, "too_much")
	s.about(id, "overdraft", object{"amount": "500"}, "")
	s.expect("with an overdraft", s.money(id), "996.00 1496.00")
	s.withdraws(id, "1496", nil, "")
	extra := s.charge("Copy of a statement", "closing", "30", nil)
	item := newID()
	s.put("/accounts/"+id+"/charges/"+item, object{"charge_id": extra, "amount": "5"}, "field_wrong")
	s.put("/accounts/"+id+"/charges/"+item, object{"charge_id": extra, "note": "Asked by phone"}, "")
	charge := func() object {
		return named(s.read("/accounts/" + id)["charges"].([]any), "Copy of a statement")
	}
	if c := charge(); c["status"] != "open" || c["total"] != "30.00" {
		t.Errorf("a charge that waits: %v", c)
	}
	s.put("/accounts/"+id+"/charges/"+item+"/end", object{"what": "pay"}, "not_enough_money")
	s.about(id, "status", object{"what": "close", "reason": "Away"}, "account_owes")
	s.nights("2025-12-27")
	s.deposits(id, "100", nil, "")
	s.nights("2025-12-28")
	if c := charge(); c["status"] != "paid" || c["ended_on"] != "2025-12-27" {
		t.Errorf("the charge in the night: %v", c)
	}
	s.expect("after the charge", s.money(id), "-430.00 70.00")
	late := newID()
	s.put("/accounts/"+id+"/charges/"+late, object{"charge_id": s.charge("Letter", "closing", "90", nil)}, "")
	s.put("/accounts/"+id+"/charges/"+late+"/end", object{"what": "waive"}, "field_missing")
	s.put("/accounts/"+id+"/charges/"+late+"/end", object{"what": "waive", "reason": "Our mistake"}, "")
	s.put("/accounts/"+id+"/charges/"+late+"/end", object{"what": "pay"}, "charge_over")
	s.balanced()

	// 18 % of 365 days: one day 500 below zero is 0.25, five days with 430 are
	// 1.06.
	s.deposits(id, "0.01", nil, "")
	s.nights("2026-01-01")
	s.expect("with the interest of the overdraft", strings.Split(s.moved(id), ", ")[0], "overdraft -1.31 2026-01-01")
	s.deposits(id, "2000", nil, "")
	s.nights("2026-01-04")
	if x := s.read("/accounts/" + id); x["inactive"] != true {
		t.Error("the account is not inactive")
	}
	s.nights("2026-01-07")
	s.withdraws(id, "1", nil, "account_dormant")
	s.about(id, "status", object{"what": "claim", "reason": "The client came"}, "status_wrong")
	card, old := newID(), newID()
	s.put("/clients/"+marta+"/papers/"+card, s.idCard("AA-7001"), "")
	s.put("/clients/"+marta+"/papers/"+old, s.paper("identity", object{"type": "Passport", "number": "EP7001001", "country": "ET", "issued_on": "2020-01-01"}), "")
	s.put("/clients/"+marta+"/papers/"+old, s.paper("identity", object{"version": 1, "type": "Passport", "status": "old"}), "")
	photo := newID()
	s.put("/clients/"+marta+"/papers/"+photo, s.paper("photo", nil), "")
	comes := func(what, paper, expected string) {
		t.Helper()
		s.about(id, "status", object{"what": what, "reason": "The client came", "paper_id": paper, "seen": true}, expected)
	}
	s.about(id, "status", object{"what": "wake", "reason": "The client came"}, "field_missing")
	s.about(id, "status", object{"what": "wake", "reason": "The client came", "paper_id": card}, "identity_missing")
	for _, wrong := range []string{newID(), old, photo} {
		comes("wake", wrong, "paper_unknown")
	}
	comes("wake", card, "")
	s.expect("why it is awake", words(s.read("/accounts/" + id)["reason"]), "The client came (Kebele ID)")
	s.withdraws(id, "1", nil, "")
	s.about(id, "overdraft", object{"amount": "0"}, "")
	s.nights("2026-01-16")
	x := s.read("/accounts/" + id)
	if x["account"].(object)["status"] != "unclaimed" || x["account"].(object)["balance"] != "0.00" || x["unclaimed"] == "0.00" || s.balance("21600") != "ETB "+words(x["unclaimed"]) {
		t.Errorf("unclaimed: %v, %s", x, s.balance("21600"))
	}
	s.balanced()
	s.deposits(id, "1", nil, "account_unclaimed")
	comes("claim", newID(), "paper_unknown")
	comes("claim", card, "")
	if got := s.read("/accounts/" + id); got["account"].(object)["balance"] != x["unclaimed"] || s.balance("21600") != "ETB 0.00" {
		t.Errorf("claimed: %v", got)
	}

	// The client goes to another branch with the account.
	s.does("/clients/"+marta+"/office", object{"version": s.version(marta), "office_id": piassa, "reason": "New home"}, "")
	if got := s.read("/accounts/" + id)["account"].(object); got["office"].(object)["name"] != "Piassa" {
		t.Errorf("after the move: %v", got)
	}
	s.balanced()
	s.about(id, "status", object{"what": "close", "reason": "Away", "payment_type_id": s.bank()}, "")
	s.troubles(0)
	s.balanced()
}

func TestWhoWorksOnAccounts(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-24")
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	officer, _, employee := s.staffOf(bole, "bole")
	stranger, _, _ := s.staffOf(piassa, "piassa")
	works := func(name, role string) tester {
		_, code := s.newUser(name, object{"office_id": bole, "roles": []any{s.as(role, object{"office_id": bole})}})
		return s.begin(name, code)
	}
	teller, supervisor := works("teller.bole", "Teller"), works("supervisor.bole", "Supervisor")
	teller.second = &supervisor
	compliance := s.third("dawit.compliance")

	who := s.people(bole, "Marta", "Yonas")
	marta, yonas := who[0].(string), who[1].(string)
	product := s.savingsProduct("Voluntary savings", object{"account_type": s.accountType("Joint", object{"owners_most": 2})})

	// An officer opens it, a teller brings the money, each in the own branch.
	id := newID()
	form := object{"client_id": marta, "product_id": product, "people": []any{object{"client_id": yonas, "role": "owner"}}}
	teller.put("/accounts/"+id+"/opening", form, "not_allowed")
	stranger.put("/accounts/"+id+"/opening", form, "outside_office")
	officer.put("/accounts/"+id+"/opening", form, "")
	pay := object{"amount": "1000", "payment_type_id": s.bank()}
	officer.does("/accounts/"+id+"/deposits", pay, "not_allowed")
	teller.does("/accounts/"+id+"/deposits", pay, "")
	stranger.ask("GET", "/accounts/"+id, nil, "outside_office")
	stranger.ask("GET", "/accounts/"+id+"/movements", nil, "outside_office")
	if list := stranger.items("/accounts"); len(list) != 0 {
		t.Errorf("another branch sees %v", list)
	}
	request := teller.alone().waits("POST", "/accounts/"+id+"/withdrawals", object{"amount": "100", "payment_type_id": s.bank()})
	teller.says(request, "approve", "", 409, "own_request")
	s.expect("while it waits", s.money(id), "1000.00 1000.00")
	supervisor.says(request, "approve", "", 200, "approved")
	s.expect("after the yes", s.money(id), "900.00 900.00")
	officer.put("/accounts/"+id+"/orders/"+newID(), object{"what": "debit", "reason": "Court of Bole"}, "not_allowed")
	compliance.put("/accounts/"+id+"/orders/"+newID(), object{"what": "amount", "amount": "50", "reason": "Court of Bole"}, "")
	s.expect("with an order", s.money(id), "900.00 850.00")

	// Who looks after it.
	s.about(id, "staff", object{"staff_id": employee}, "")
	s.about(id, "staff", object{"staff_id": employee}, "same")
	if a := s.read("/accounts/" + id)["account"].(object); a["staff"].(object)["name"] != "Selam Of bole" {
		t.Errorf("who looks after the account: %v", a)
	}
	s.about(id, "staff", object{}, "")
	// A new account goes to who looks after the client, and along with a change.
	looks := func(id string) any {
		t.Helper()
		staff, _ := s.read("/accounts/" + id)["account"].(object)["staff"].(object)
		return staff["id"]
	}
	assign := func(staff object) {
		t.Helper()
		s.does("/clients/"+yonas+"/staff", with(object{"version": s.version(yonas)}, staff), "")
	}
	assign(object{"staff_id": employee})
	follows := s.opens(yonas, product, nil, "")
	if got := looks(follows); got != employee {
		t.Errorf("a new account of the client: %v", got)
	}
	assign(nil)
	if got := looks(follows); got != nil {
		t.Errorf("when nobody looks after the client: %v", got)
	}

	// A transfer that is taken back leaves no trace in the balances.
	other := s.opens(yonas, product, nil, "")
	s.deposits(other, "50", nil, "")
	booked := s.does("/accounts/"+id+"/transfers", object{"amount": "200", "to_id": other}, "")
	s.expect("who paid", s.money(id), "700.00 650.00")
	s.expect("who got it", s.money(other), "250.00 250.00")
	undo := func(expected string) {
		t.Helper()
		s.does("/account-entries/"+booked["entry_id"].(string)+"/undoing", object{"reason": "The wrong account"}, expected)
	}
	undo("")
	undo("already_undone")
	s.expect("who paid, after the undoing", s.money(id), "900.00 850.00")
	s.expect("who got it, after the undoing", s.money(other), "50.00 50.00")

	// Two records of one person become one: the accounts go along, and nobody
	// owns an account twice.
	s.joins(yonas, marta)
	if x := s.read("/accounts/" + other)["account"].(object); x["client"].(object)["id"] != marta {
		t.Errorf("after joining: %v", x)
	}
	if x := s.read("/accounts/" + id); len(x["people"].([]any)) != 0 {
		t.Errorf("the owners after joining: %v", x["people"])
	}

	// The night cannot work on one account. It is stopped, the others go on.
	if _, err := s.copy.db.Owner.Exec(ctx, `ALTER TABLE accounts.interest ADD CONSTRAINT broken CHECK (account_id <> '`+other+`' OR through < '2025-12-26')`); err != nil {
		t.Fatal(err)
	}
	s.nights("2025-12-27")
	if n := s.copy.db.Count(t, `SELECT count(*) FROM jobs.trouble WHERE record_id = $1`, other); n == 0 {
		t.Error("nobody hears of the account that failed")
	}
	stops := s.read("/accounts/" + other)["stops"].([]any)
	if len(stops) != 1 || stops[0].(object)["source"] != "system" {
		t.Fatalf("an account that failed in the night: %v", stops)
	}
	s.withdraws(other, "1", nil, "account_blocked")
	s.withdraws(id, "1", nil, "")
	if _, err := s.copy.db.Owner.Exec(ctx, `ALTER TABLE accounts.interest DROP CONSTRAINT broken`); err != nil {
		t.Fatal(err)
	}
	s.put("/accounts/"+other+"/blocks/"+stops[0].(object)["id"].(string)+"/end", object{"reason": "Repaired"}, "")
	s.nights("2025-12-28")
	s.withdraws(other, "1", nil, "")
	if n := s.copy.db.Count(t, `SELECT count(DISTINCT through) FROM accounts.interest`); n != 1 {
		t.Error("the account that failed did not catch up")
	}
	s.balanced()
}
