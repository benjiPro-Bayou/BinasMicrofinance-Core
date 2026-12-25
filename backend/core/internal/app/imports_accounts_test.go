package app

import (
	"strings"
	"testing"
)

// oldClients loads persons with the numbers 1, 2, 3 and so on.
func (s tester) oldClients(names ...string) {
	s.t.Helper()
	text := "Number;Office;First name;Last name;Born on;Since\n"
	for n, name := range names {
		text += words(n+1) + ";BL;" + name + ";Old;1980-01-0" + words(n+1) + ";2015-01-01\n"
	}
	f := s.uploads("persons", "persons.csv", text, "")
	s.expect("persons", wrongs(f), "")
	s.loads(f)
}

// opened books the balances of the old system for an office. The control
// account holds one sum for all clients.
func (s tester) opened(office string, debit, credit object) {
	s.t.Helper()
	side := func(o object) []object {
		out := []object{}
		for code, amount := range o {
			out = append(out, object{"account_id": s.account(code), "amount": amount})
		}
		return out
	}
	s.does("/ledger/opening-balances", object{"office_id": office, "currency": "ETB", "date": s.businessDate(), "debit": side(debit), "credit": side(credit)}, "")
}

// undivided is what an account of the ledger holds that belongs to no client.
func (s tester) undivided(code string) string {
	s.t.Helper()
	var sum string
	if err := s.copy.db.App.QueryRow(ctx, `SELECT coalesce(sum(l.credit - l.debit), 0)::numeric(20, 2)::text FROM ledger.line l JOIN ledger.account a ON a.id = l.account_id
		WHERE a.code = $1 AND l.customer_id IS NULL`, code).Scan(&sum); err != nil {
		s.t.Fatal(err)
	}
	return sum
}

func (s tester) accountWith(number string) string {
	s.t.Helper()
	list := s.items("/accounts?kind=savings&search=" + number)
	if len(list) == 0 {
		list = s.items("/accounts?kind=fixed_deposit&search=" + number)
	}
	if len(list) == 0 {
		list = s.items("/accounts?kind=recurring_deposit&search=" + number)
	}
	if len(list) != 1 {
		s.t.Fatalf("%s: %v", number, list)
	}
	return list[0].(object)["id"].(string)
}

func TestImportOfSavings(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10")
	s.oldClients("Marta", "Yonas", "Tigist", "Hanna")
	s.savingsProduct("Plain savings", object{"overdraft": true, "overdraft_limit": "500", "overdraft_rate": "0", "overdraft_portfolio": s.account("12100"), "overdraft_income": s.account("41100")})
	s.savingsProduct("Joint savings", object{"account_type": s.accountType("Joint", object{"owners_least": 2, "owners_most": 3, "signing": "all", "signers": true})})
	s.opened(bole, object{"10200": "13500"}, object{"21100": "13455.5", "21500": "44.5"})

	const headings = "Number;Client;Product;Currency;Balance;Interest;Opened on;Last used on;Overdraft;Officer;Who signs;Blocked;Held;By order;Reason;Other person;Role;Child;Goal\n"
	f := s.uploads("savings_accounts", "savings.csv", headings+
		"S-1;1;Plain savings;etb;10000;44.5;2020-05-20;2025-11-01;;;;;;;;;;;\n"+ // 2
		"S-2;2;Joint savings;ETB;3000.00;;2021-01-01;;;;;withdrawals;250;yes;Letter 12 of the court;3;owner;;\n"+ // 3
		"S-2;;;;;;;;;;;;;;;4;signer;;\n"+ // 4
		"S-3;3;Plain savings;ETB;-45.5;;2021-01-01;;500;;;;;;;;;;\n"+ // 5
		"S-4;4;Plain savings;ETB;0;;2021-01-01;;;;;;;;;;;;\n"+ // 6
		"S-5;9;Nothing;ETB;1;;2021-01-01;;;;;;;;;;;;\n"+ // 7
		"S-6;1;Plain savings;USD;1.234;-1;2027-01-01;;900;;;;;;;;;;\n"+ // 8
		"S-7;1;Joint savings;ETB;1;;2021-01-01;;;;any;everything;;;;;;;\n"+ // 9
		"S-8;1;Plain savings;ETB;;;;;;;;;;;;;;;\n"+ // 10
		"S-9;1;Plain savings;ETB;5;;2021-01-01;;;;;;;;;2;owner;;\n"+ // 11
		"S-9;;;ETB;5;;;;;;;;;;;2;;Abel;\n", "") // 12
	s.expect("trial", counts(f), "11 rows, 9 records, 5 good, 6 wrong, 0 added")
	s.expect("wrong rows", wrongs(f), `7 Client: there is no client with the number 9; Product: there is no such product with the name Nothing
8 Currency: this product has ETB; Overdraft: the product allows at most ETB 500.00; Balance: this currency has fewer digits after the point
9 Other person: this account has 2 to 3 owners; Who signs: the product asks for more signatures; Reason: say why it is blocked or held
10 Opened on: this is empty; Balance: this is empty
11 : row 12 of the same record is wrong
12 Balance: only the first row of an account says this; Child: only the first row of an account says this; Currency: only the first row of an account says this; Role: say whether this person is an owner or a signer`)
	if n := s.copy.db.Count(t, `SELECT count(*) FROM accounts.account`); n != 0 {
		t.Errorf("the trial added %d accounts", n)
	}
	f = s.loads(f)
	s.expect("done", counts(f), "11 rows, 9 records, 5 good, 6 wrong, 5 added")
	if got := sums(f); !strings.Contains(got, "Accounts 9 9 4") || !strings.Contains(got, "12954.5") {
		t.Errorf("sums: %s", got)
	}

	// The ledger has the same money as before, and now it belongs to clients.
	s.balanced()
	s.expect("money that belongs to nobody", s.undivided("21100"), "501.00")
	marta, yonas, tigist := s.accountWith("S-1"), s.accountWith("S-2"), s.accountWith("S-3")
	a := s.read("/accounts/" + marta)
	x := a["account"].(object)
	s.expect("Marta", words(x["balance"], x["available"], x["status"], x["opened_on"], x["used_on"], a["active_on"], a["interest"], a["old_numbers"]), "10000.00 10000.00 active 2020-05-20 2025-11-01 2020-05-20 44.50 [S1]")
	s.expect("what moved", s.moved(marta), "opening 10000.00 2025-12-10")
	a = s.read("/accounts/" + yonas)
	s.expect("Yonas", words(s.money(yonas), a["held"], a["signing"], len(a["people"].([]any)), len(a["stops"].([]any)), a["stops"].([]any)[0].(object)["source"]), "3000.00 0.00 250.00 all 2 2 order")
	s.withdraws(yonas, "10", nil, "account_blocked")
	s.expect("Tigist", s.money(tigist), "-45.50 454.50")
	s.withdraws(tigist, "454.51", nil, "not_enough_money")
	s.deposits(marta, "1", object{"value_on": "2025-12-09"}, "date_wrong") // the days before are over

	// 22 days with 7 percent on top of what was brought.
	s.nights("2025-12-20")
	s.deposits(marta, "1000", object{"value_on": "2025-12-15"}, "")
	s.nights("2026-01-02")
	s.troubles(0)
	// 44.5 + 10000 * 7 % * 5 / 365 + 11000 * 7 % * 17 / 365 = 44.5 + 9.589 + 35.863
	s.expect("interest of December", s.moved(marta), "interest 89.95 2026-01-01, deposit 1000.00 2025-12-15, opening 10000.00 2025-12-10")
	s.balanced()

	// A second file cannot bring the same account again.
	f = s.uploads("savings_accounts", "again.csv", headings+"S1;1;Plain savings;ETB;10000;;2020-05-20;;;;;;;;;;;;\n", "")
	s.expect("again", wrongs(f), "2 Number: this number was given already")
}

func TestImportOfDeposits(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10")
	s.oldClients("Marta", "Yonas")
	s.savingsProduct("Plain savings", object{"rate": "0"})
	s.deposit("fixed_deposit", "Fixed a year", object{"term_unit": "months", "term_least": 1, "term_multiple": 1, "term_most": 24, "early_penalty": true, "early_penalty_rate": "2", "early_penalty_on": "whole", "chart": []object{{"term_from": 1, "amount_from": "0", "rate": "8"}}})
	s.opened(bole, object{"10200": "35720"}, object{"21100": "35000", "21500": "720"})
	f := s.uploads("savings_accounts", "savings.csv", "Number;Client;Product;Currency;Balance;Opened on\nS1;1;Plain savings;ETB;5000;2020-01-01\n", "")
	s.loads(f)
	f = s.uploads("deposit_accounts", "deposits.csv", "Number;Client;Product;Currency;Balance;Interest;Amount;Began on;Term;Rate;At the end;Money goes to\n"+
		"D1;1;Fixed a year;ETB;10000;600;10000;2025-01-20;11;9.5;pay_out;S1\n"+ // 2
		"D2;1;Fixed a year;ETB;20000;120;20000;2025-11-10;12;9;;\n"+ // 3
		"D3;1;Fixed a year;ETB;10000;600;10000;2025-01-10;11;9.5;;\n"+ // 4: it ended today
		"D4;2;Fixed a year;ETB;10000;600;10000;2025-01-20;11;9.5;;S1\n"+ // 5: the account of somebody else
		"D5;2;Fixed a year;ETB;0;;10000;2025-01-20;1.5;120;;S7\n", "") // 6
	s.expect("wrong rows", wrongs(f), `4 Term: this deposit ended on 2025-12-10; pay it out or renew it before
5 Money goes to: choose an open savings account of the same client in the same currency
6 Money goes to: there is no account with the number S7; Term: write a whole number above zero`)
	s.loads(f)
	s.balanced()
	s.expect("all is divided", s.undivided("21100"), "0.00")
	first, second := s.accountWith("D1"), s.accountWith("D2")
	x := s.term(first)
	s.expect("the term", words(x["rate"], x["from_on"], x["until_on"], x["status"], x["amount"]), "9.5 2025-01-20 2025-12-20 open 10000.00")
	// 600 + 10000 * 9.5 % * 10 / 365 = 626.03
	end := s.read("/accounts/" + first + "/ending")
	s.expect("what comes at the end", words(end["at_end"].(object)["interest"], end["at_end"].(object)["paid_out"]), "626.03 10626.03")
	s.nights("2025-12-22")
	s.troubles(0)
	s.expect("paid out", words(s.money(s.accountWith("S1")), s.read("/accounts/" + first)["account"].(object)["status"]), "15626.03 15626.03 closed")
	s.balanced()

	// Who takes it out early gets 7 percent in place of 9, also for the days
	// before: 120 * 7 / 9 = 93.33, and (20000 + 93.33) * 7 % * 12 / 365 = 46.24,
	// because a month of this deposit began on the day it came here.
	now := s.read("/accounts/" + second + "/ending")["today"].(object)
	s.expect("the end before the time", words(now["interest"], now["paid_out"]), "139.58 20139.58")
	s.nights("2026-01-12")
	// 31 days with 20120 bring 153.79, and 2 days with 20273.79 bring 10.00.
	s.expect("a month later", words(s.read("/accounts/" + second)["interest"]), "283.79")
	s.balanced()
}

func TestImportOfDepositsByParts(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10")
	s.oldClients("Marta")
	s.deposit("recurring_deposit", "By the month", object{"term_unit": "months", "term_least": 6, "term_multiple": 1, "term_most": 24, "every": 1, "unit": "months", "mandatory": true, "missed_days": 5, "missed_less": "1", "missed_from": 2,
		"chart": []object{{"term_from": 1, "amount_from": "0", "rate": "8"}}})
	s.opened(bole, object{"10200": "8150"}, object{"21100": "8100", "21500": "50"})
	f := s.uploads("deposit_accounts", "parts.csv", "Number;Client;Product;Currency;Balance;Interest;Paid in;Amount;Began on;Term;Rate\n"+
		"R1;1;By the month;ETB;5000;30;;1000;2025-08-05;12;8\n"+ // all five parts are there
		"R2;1;By the month;ETB;3100;20;3000;1000;2025-08-05;12;7\n", "") // the fourth is missing, the fifth not yet
	s.expect("wrong rows", wrongs(f), "")
	s.loads(f)
	s.balanced()
	full, less := s.accountWith("R1"), s.accountWith("R2")
	late := func(id string) string {
		var out []string
		for _, p := range s.term(id)["parts"].([]any) {
			if p := p.(object); p["late"] == true {
				out = append(out, words(p["number"], p["paid"]))
			}
		}
		return strings.Join(out, ", ")
	}
	s.expect("nothing is late", late(full), "")
	s.expect("the fourth part is late", late(less), "4 0.00")
	s.expect("money of parts and of interest", s.moved(less), "opening 100.00 2025-12-10, opening 3000.00 2025-08-05")
	s.nights("2025-12-11")
	s.expect("one late part of before changes nothing", words(s.term(less)["rate"], s.term(less)["less"]), "7 <nil>")
	s.deposits(full, "1000", nil, "")
	s.nights("2026-01-14")
	s.troubles(0)
	s.expect("two late parts", words(s.term(less)["rate"], s.term(less)["less"]), "7 1")
	s.expect("the other one", late(full), "")
	s.balanced()
}

func TestImportOfShares(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10")
	s.oldClients("Marta", "Yonas")
	s.savingsProduct("Plain savings", object{"rate": "0"})
	s.shareProduct("Member shares", nil)
	s.opened(bole, object{"10200": "5000"}, object{"31100": "4900", "21100": "100"})
	s.loads(s.uploads("savings_accounts", "savings.csv", "Number;Client;Product;Currency;Balance;Opened on\nS1;1;Plain savings;ETB;50;2020-01-01\nS2;2;Plain savings;ETB;50;2020-01-01\n", ""))
	f := s.uploads("share_accounts", "shares.csv", "Number;Client;Product;Currency;Savings account;Shares;Price paid;Bought on\n"+
		"M1;1;Member shares;ETB;S1;30;100;2020-01-01\n"+
		"M1;1;Member shares;ETB;S1;10;90;2025-12-06\n"+
		"M2;2;Member shares;ETB;S1;10;100;2020-01-01\n"+ // 4: the savings of somebody else
		"M3;2;Member shares;ETB;S2;21;100;2020-01-01\n"+ // 5: 60 can be issued
		"M4;2;Member shares;ETB;S2;10;100.001;2027-01-01\n"+ // 6
		"M5;2;Member shares;ETB;S2;10;100;2020-01-01\n", "") // 7
	s.expect("wrong rows", wrongs(f), `4 Savings account: choose an open savings account of the same client in the same currency
5 Shares: only 20 shares can still be issued
6 Price paid: write an amount above zero with the decimals of the currency`)
	f = s.loads(f)
	s.booksFit()
	s.expect("done", counts(f), "6 rows, 5 records, 3 good, 3 wrong, 3 added")
	s.expect("all is divided", s.undivided("31100"), "0.00")
	list := s.items("/share-accounts?search=M1")
	x := s.read("/share-accounts/" + list[0].(object)["id"].(string))
	a := x["account"].(object)
	s.expect("Marta", words(a["shares"], x["paid"], x["free"], x["free_from"], a["opened_on"]), "40 3900.00 30 2025-12-16 2020-01-01")
	s.does("/share-accounts/"+a["id"].(string)+"/sales", object{"shares": 30}, "")
	s.expect("what is left was cheaper", words(s.read("/share-accounts/" + a["id"].(string))["paid"]), "900.00")
	if d := s.read("/dividend-figures?product=" + s.item("/products/share", "Member shares") + "&from=2025-12-01&until=2025-12-09&each=1"); words(d["holders"], d["share_days"]) != "2 400" { // 30 * 9 + 10 * 4 + 10 * 9
		t.Errorf("a dividend for days before: %v", d)
	}
}
