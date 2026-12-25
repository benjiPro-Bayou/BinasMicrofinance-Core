package app

import (
	"testing"

	"binascore.local/backend/platform/config"
)

// Reports on savings, deposits and shares show a branch only its own ones, and
// tell when the ledger holds money that belongs to no client.
func TestReportsOnAccounts(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2025-12-10", true, func(c *config.Config) { withReports(t, c); keepFiles(t, &c.Institutions[0]) })
	testSenders(s)
	bole := s.branchForClients()
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	_, manager, _ := s.staffOf(bole, "bole")
	marta, yonas := s.people(bole, "Marta")[0], s.people(piassa, "Yonas")[0]
	plain, fixed := s.savingsProduct("Plain savings", object{"rate": "0"}), s.deposit("fixed_deposit", "Fixed two weeks", nil)
	savings := map[any]string{}
	for client, amount := range map[any]string{marta: "3000", yonas: "500.50"} {
		savings[client] = s.opens(client, plain, nil, "")
		s.deposits(savings[client], amount, nil, "")
	}
	held := s.opens(marta, fixed, object{"deposit": object{"amount": "10000", "term": 14, "on_end": "pay_out", "to_id": savings[marta]}}, "")
	s.deposits(held, "10000", nil, "")
	s.put("/share-accounts/"+newID()+"/opening", object{"client_id": marta, "product_id": s.shareProduct("Member shares", nil), "money_account_id": savings[marta], "shares": 10}, "")
	s.opened(piassa, object{"10200": "750"}, object{"21100": "750"})

	birr := object{"currency": "ETB"}
	s.expects("Savings and deposits by product", birr, "Plain savings | Savings | 2 | 2490.50\nFixed two weeks | Fixed deposit | 1 | 10000.00\n- | - | 3 | 12490.50")
	manager.expects("Savings and deposits by product", birr, "Plain savings | Savings | 1 | 1990.00\nFixed two weeks | Fixed deposit | 1 | 10000.00\n- | - | 2 | 11990.00")
	s.expects("Savings and deposits by district", birr, "East district | 11990.00\nPiassa | 500.50\n- | 12490.50")
	number := s.read("/accounts/" + held)["account"].(object)["number"].(string)
	soon := "2025-12-24 | Bole | " + number + " | Marta Of Marta | 10000.00 | 8.00 | Pay back\n- | - | - | - | 10000.00 | - | -"
	s.expects("Deposits that end soon", with(birr, object{"from": "2025-12-20", "to": "2025-12-24"}), soon)
	manager.expects("Deposits that end soon", with(birr, object{"from": "2025-12-24", "to": "2025-12-31"}), soon)
	s.expects("Member shares", birr, "Bole | Member shares | 1 | 10 | 1000.00\n- | - | 1 | 10 | 1000.00")
	s.expects("Dormant and unclaimed money", birr, "- | - | 0 | 0 | 0.00 | -")
	s.expects("Client money and the ledger", birr, "Bole | 21100 | Client savings | 2 | 11990.00 | 11990.00 | 0.00\nBole | 31100 | Share capital | 1 | 1000.00 | 1000.00 | 0.00\n"+
		"Piassa | 21100 | Client savings | 1 | 1250.50 | 500.50 | 750.00\n- | - | - | - | 14240.50 | 13490.50 | 750.00")

	// Reports that somebody makes, for the branch managers.
	s.put("/accounts/"+savings[marta]+"/blocks/"+newID(), object{"what": "debit", "reason": "Card lost"}, "")
	for name, x := range map[string][3]string{
		"Moved": {`SELECT kind AS "Kind", sum(amount) AS "Amount" FROM report.accounts_movements WHERE business_date = '2025-12-10' GROUP BY 1 ORDER BY 1`,
			"deposit | 13500.50\nshares | -1010.00", "deposit | 13000.00\nshares | -1010.00"},
		"Stopped": {`SELECT what AS "What", reason AS "Reason" FROM report.accounts_stops`, "debit | Card lost", "debit | Card lost"},
	} {
		s.put("/report-definitions/"+newID(), object{"version": 0, "name": name, "description": "A sample", "area": "savings", "kind": "table", "on_home": false, "dates": "none", "by_currency": false, "by_account": false,
			"by_staff": false, "totals": []string{}, "query": x[0], "roles": []any{s.role("Branch manager")["id"], s.role("Administrator")["id"]}, "status": "active"}, "")
		s.expects(name, object{}, x[1])
		manager.expects(name, object{}, x[2])
	}
	for _, query := range []string{`SELECT balance AS "Balance" FROM report.ledger_customers`, `SELECT number AS "Number" FROM accounts.reported`, `SELECT number AS "Number" FROM accounts.account`} {
		s.ask("POST", "/report-tries", object{"name": "Try", "kind": "table", "totals": []string{}, "query": query, "choices": object{}}, "query_wrong")
	}
}
