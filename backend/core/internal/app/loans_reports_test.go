package app

import (
	"testing"

	"binascore.local/backend/platform/config"
)

// The ready reports of loans say what the loans say, and a branch sees only its
// own ones.
func TestReportsOnLoans(t *testing.T) {
	t.Parallel()
	s, bole := withStaff(t, "2025-12-10", func(c *config.Config) { withReports(t, c) })
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	_, manager, _ := s.staffOf(piassa, "piassa")
	s.oldClients("Marta", "Yonas", "Tigist")
	for office, code := range map[string]string{bole: "SEL", piassa: "HAN"} {
		s.put("/employees/"+newID(), object{"version": 0, "first_name": code, "last_name": "Tesfaye", "office_id": office, "loan_officer": true, "joined_on": "2020-01-01", "status": "active", "external_id": code}, "")
	}
	s.savingsProduct("Everyday", object{"rate": "0"})
	s.add("/products/loan", "Business loan", with(s.loanTerms(), object{"changeable": true}), object{"date": "2025-12-10", "amount": "40000"})
	s.opened(bole, object{"10200": "50000", "12100": "40000", "13100": "600"}, object{"21100": "30000", "31100": "60000", "41100": "600"})
	s.loads(s.uploads("savings_accounts", "savings.csv", "Number;Client;Product;Currency;Balance;Opened on\nS1;1;Everyday;ETB;30000;2020-01-01\n", ""))
	s.loads(s.uploads("loan_accounts", "loans.csv", "Number;Client;Product;Currency;Loan;Paid out on;Principal;Interest;Next payment;Payments left;Rate;Payment;Was due on;Late principal;Late interest;Officer;Savings account;By itself\n"+
		"L-1;1;Business loan;ETB;40000;2025-05-01;24000;150;2026-01-01;7;18;3667.20;;;;SEL;S1;yes\n"+
		"L-2;2;Business loan;ETB;20000;2025-03-01;15000;100;2026-01-01;6;18;;2025-11-01;1500;350;SEL;;\n"+
		"L-3;3;Business loan;ETB;20000;2025-03-01;1000;;2026-01-05;2;18;;;;;SEL;;\n", ""))
	l := lent{lending: lending{tester: s, bole: bole}}
	l.loses(s.items("/loans?search=L-3")[0].(object)["id"].(string), "write_off", nil, "")
	number := func(old string) string {
		return s.items("/loans?search=" + old)[0].(object)["number"].(string)
	}
	marta, yonas, tigist := number("L-1"), number("L-2"), number("L-3")
	s.nights("2026-01-02")
	s.troubles(0)

	birr := object{"currency": "ETB"}
	days := with(birr, object{"from": "2025-12-10", "to": "2026-02-28"})
	sums := map[string]string{ // for a branch without loans
		"Loans by product": "- | 0 | 0.00 | 0.00 | 0.00 | -", "Loans by late days": "- | 0 | 0.00 | 0.00 | -", "Loans at risk by office": "- | - | 0 | 0.00 | 0.00 | 0.00 | -", "Late loans": "- | - | - | - | - | 0.00 | 0.00",
		"Payments of loans that come": "- | - | - | - | - | 0.00 | -", "Loans paid out": "- | - | - | - | - | - | 0.00", "Payments of loans": "- | - | - | - | - | 0.00 | 0.00 | 0.00 | 0.00 | 0.00", "Loans of each officer": "- | - | 0 | 0.00 | 0 | 0.00 | -",
		"Loans that were lost": "- | - | - | - | - | - | 0.00", "Money in loans": "0.00", "Loans by district": "- | 0.00",
	}
	// Yonas did not pay 1,850 of November and 2,376.38 of January.
	for name, says := range map[string]string{
		"Loans by product":            "Business loan | 2 | 35734.80 | 4226.38 | 15000.00 | 42.00\n- | 2 | 35734.80 | 4226.38 | 15000.00 | -",
		"Loans by late days":          "Not late | 1 | 20734.80 | 0.00 | 58.00\n31 to 90 days | 1 | 15000.00 | 4226.38 | 42.00\n- | 2 | 35734.80 | 4226.38 | -",
		"Loans at risk by office":     "East district | Bole | 2 | 35734.80 | 15000.00 | 0.00 | 42.00\n- | - | 2 | 35734.80 | 15000.00 | 0.00 | -",
		"Late loans":                  "Bole | SEL Tesfaye | " + yonas + " | Yonas Old | 62 | 4226.38 | 15000.00\n- | - | - | - | - | 4226.38 | 15000.00",
		"Payments of loans that come": "2026-02-02 | Bole | SEL Tesfaye | " + marta + " | Marta Old | 3667.20 | From savings, by itself\n2026-02-02 | Bole | SEL Tesfaye | " + yonas + " | Yonas Old | 2376.38 | The client pays\n- | - | - | - | - | 6043.58 | -",
		"Loans paid out":              sums["Loans paid out"], // they came from another system
		"Payments of loans":           "2026-01-01 | Bole | " + marta + " | Marta Old | 0003010000010 | 3667.20 | 3265.20 | 402.00 | 0.00 | 0.00\n- | - | - | - | - | 3667.20 | 3265.20 | 402.00 | 0.00 | 0.00",
		"Loans of each officer":       "Bole | SEL Tesfaye | 2 | 35734.80 | 1 | 4226.38 | 42.00\n- | - | 2 | 35734.80 | 1 | 4226.38 | -",
		"Loans that were lost":        "2025-12-10 | Bole | " + tigist + " | Tigist Old | Written off | 0 | 1000.00\n- | - | - | - | - | - | 1000.00",
		"Money in loans":              "35734.80",
		"Loans by district":           "East district | 35734.80\n- | 35734.80",
	} {
		choices := birr
		switch name {
		case "Payments of loans that come", "Loans paid out", "Payments of loans", "Loans that were lost":
			choices = days
		}
		s.expects(name, choices, says)
		manager.expects(name, choices, sums[name])
	}
	// Who may not see whole numbers sees only the end of a savings account.
	_, boss, _ := s.staffOf(bole, "bole")
	boss.expects("Payments of loans", days, "2026-01-01 | Bole | "+marta+" | Marta Old | •••••••••0010 | 3667.20 | 3265.20 | 402.00 | 0.00 | 0.00\n- | - | - | - | - | 3667.20 | 3265.20 | 402.00 | 0.00 | 0.00")
}
