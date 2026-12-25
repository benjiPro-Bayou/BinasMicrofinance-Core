package app

import (
	"strings"
	"testing"
)

// Criteria A5.10 and A11.8 for loans: each wrong row says what is wrong, the
// good ones go in alone, and number and balances are those of the old system.
func TestImportOfLoans(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10")
	l := lent{lending: lending{tester: s, bole: bole}}
	s.oldClients("Marta", "Yonas", "Tigist", "Hanna")
	s.put("/employees/"+newID(), object{"version": 0, "first_name": "Selam", "last_name": "Tesfaye", "office_id": bole, "loan_officer": true, "joined_on": "2020-01-01", "status": "active", "external_id": "SEL"}, "")
	s.savingsProduct("Everyday", object{"rate": "0"})
	sample := object{"date": "2025-12-10", "amount": "40000"}
	terms := with(s.loanTerms(), object{"changeable": true})
	s.add("/products/loan", "Business loan", terms, sample)
	s.add("/products/loan", "Flat loan", with(terms, object{"method": "flat"}), sample)
	// Interest and penalties of 1,510 were earned there: what is not paid yet
	// is on the accounts for it already.
	s.opened(bole, object{"10200": "50490", "12100": "49000", "13100": "1450", "13300": "60"}, object{"21100": "30000", "21800": "100", "31100": "69390", "41100": "1450", "41400": "60"})
	s.loads(s.uploads("savings_accounts", "savings.csv", "Number;Client;Product;Currency;Balance;Opened on\nS1;1;Everyday;ETB;30000;2020-01-01\n", ""))

	const headings = "Number;Client;Product;Currency;Loan;Paid out on;Principal;Interest;Next payment;Payments left;Rate;Payment;Interest to come;Paid ahead;Was due on;Late principal;Late interest;Late fees;Late penalties;Most days late;Officer;Savings account;By itself;Business line\n"
	f := s.uploads("loan_accounts", "loans.csv", headings+
		"L-1;1;Business loan;etb;40000;2025-05-01;24000;150;2026-01-01;7;18;3667.20;;;;;;;;4;SEL;S1;yes;\n"+ // 2
		"L-2;2;Business loan;ETB;20000;2025-03-01;15000;100;2026-01-01;6;18;;;;2025-11-01;1500;250;;50;39;SEL;;;\n"+ // 3
		"L-2;;;;;;;;;;;;;;2025-12-01;1600;200;;10;;;;;\n"+ // 4
		"L-3;3;Flat loan;ETB;12000;2025-09-01;9000;50;2026-01-01;9;;;1350;100;;;;;;;SEL;;;\n"+ // 5
		"L-4;4;Business loan;ETB;3000;2024-01-01;1000;;;;;;;;2025-01-01;1000;700;;;400;SEL;;;\n"+ // 6
		"L-5;9;Nothing;ETB;1000;2025-01-01;500;;2026-01-01;2;18;;;;;;;;;;SEL;;;\n"+ // 7
		"L-6;1;Business loan;USD;1000;2025-01-01;500;;2026-01-01;2;18;;;;;;;;;;SEL;;;\n"+ // 8
		"L-7;1;Business loan;ETB;1000;2025-01-01;5000;;2026-01-01;2;18;;;;;;;;;;;;yes;Nonsense\n"+ // 9
		"L-8;1;Business loan;ETB;1000;2025-01-01;500;;2025-12-10;2;18;;;;;;;;;;SEL;;;\n"+ // 10
		"L-9;1;Flat loan;ETB;1000;2025-01-01;500;;2026-01-01;2;;;;;;;;;;;SEL;;;\n"+ // 11
		"L-10;1;Business loan;ETB;1000;2025-01-01;500;;2026-01-01;2;18;;;5;2025-11-01;50;;5;;;SEL;;;\n"+ // 12
		"L-11;1;Business loan;ETB;1000;2025-01-01;500;;2026-01-01;2;18;;;;2025-11-01;501;;5;;;SEL;;;\n"+ // 13
		"L-12;1;Business loan;ETB;;;;;;;;;;;;10;;;;;SEL;;;\n"+ // 14
		"L-13;2;Business loan;ETB;1000;2025-01-01;500;;2026-01-01;2.5;18;;;;;;;;;;SEL;S1;;\n"+ // 15
		"L-13;2;;;;;;;;;;;;;;;5;;;;;;;\n", "") // 16
	s.expect("trial", counts(f), "15 rows, 13 records, 5 good, 10 wrong, 0 added")
	s.expect("wrong rows", wrongs(f), `7 Client: there is no client with the number 9; Product: there is no such product with the name Nothing
8 Currency: this product has ETB
9 Principal: this is more than the loan was; Business line: this is not one of the choices; Officer: write who looks after the loan; the client has nobody; Savings account: write the savings account that pays
10 Next payment: this is after today; a payment of today is one that was due
11 Interest to come: the product has flat interest: write all interest that is still to come
12 Paid ahead: a loan with late payments has no money for later ones
13 Principal: the late payments have more principal than this
14 Loan: this is empty; Paid out on: this is empty; Principal: this is empty; Was due on: write the day on which this was due
15 : row 16 of the same record is wrong
16 Client: only the first row of a loan says this; row 15, Payments left: write a whole number; Was due on: write the day on which this was due`)
	if n := s.copy.db.Count(t, `SELECT count(*) FROM loans.account`); n != 0 {
		t.Errorf("the trial added %d loans", n)
	}
	f = s.loads(f)
	s.expect("done", counts(f), "15 rows, 13 records, 5 good, 10 wrong, 5 added")
	if got := sums(f); !strings.Contains(got, "Loans 13 13 4") || !strings.Contains(got, "49000") || !strings.Contains(got, "1510") {
		t.Errorf("sums: %s", got)
	}

	// The ledger has the same money as before, and now it belongs to clients.
	l.loansFit()
	s.expect("money that belongs to nobody", s.undivided("12100"), "0.00")
	at := func(number string) string {
		t.Helper()
		list := s.items("/loans?search=" + number)
		if len(list) != 1 {
			t.Fatalf("%s: %v", number, list)
		}
		return list[0].(object)["id"].(string)
	}
	marta, yonas, tigist, hanna := at("L-1"), at("L-2"), at("L-3"), at("L-4")
	s.expect("Marta", l.stands(marta), "active 24000.00 0.00 0 2026-01-01 3667.20 150.00")
	s.expect("Yonas", l.stands(yonas), "active 15000.00 3610.00 39 2026-01-01 2096.78 100.00")
	s.expect("Tigist", l.stands(tigist), "active 9000.00 0.00 0 2026-01-01 1150.00 50.00")
	s.expect("Hanna", l.stands(hanna), "active 1000.00 1700.00 343 <nil> <nil> 0.00")
	s.expect("what moved", split(l.last(yonas)), "brought 15000.00 -15000.00 -550.00 0.00 -60.00 0.00 15000.00")

	// They go on here: Marta's payment is taken from the savings, Yonas pays
	// what is late, and nobody can say that it was before the loan came.
	l.paid(marta, s.accountWith("S-1"), "2025-12-09", "10", nil, "day_outside")
	s.nights("2026-01-02")
	s.troubles(0)
	l.loansFit()
	s.expect("Marta after the payment", l.stands(marta), "active 20734.80 0.00 0 2026-02-02 3667.20 9.72")
	// 150 from there and 21 days of 30 here: 24,000 x 18 % x 21 / 360 = 252.
	s.expect("Marta's payment", split(l.last(marta)), "payment 3667.20 3265.20 402.00 0.00 0.00 0.00 20734.80")
	// 1,350 of flat interest in nine payments, and 100 were here already.
	s.expect("Tigist after her day", l.stands(tigist), "active 9000.00 1050.00 1 2026-02-02 1150.00 4.69")
	l.renews(yonas, 12, "2026-02-01", nil, "")
	l.loansFit()
	l.loses(hanna, "write_off", nil, "")
	l.loansFit()

	f = s.uploads("loan_accounts", "again.csv", headings+"L1;1;Business loan;ETB;40000;2025-05-01;24000;150;2026-02-01;7;18;;;;;;;;;;SEL;;;\n", "")
	s.expect("again", wrongs(f), "2 Number: this number was given already")
}
