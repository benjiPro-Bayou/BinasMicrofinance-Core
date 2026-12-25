package app

import (
	"testing"

	"binascore.local/backend/platform/config"
)

// What a product held at the start, with what came and went, is what it held
// at the end, for each day and each office.
func TestReportsOnSavingsMovement(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2025-12-10", true, func(c *config.Config) { withReports(t, c) })
	testSenders(s)
	bole := s.branchForClients()
	piassa := s.office("Piassa", "PI", "Branch", s.top())
	_, manager, _ := s.staffOf(bole, "bole")
	marta, yonas := s.people(bole, "Marta")[0], s.people(piassa, "Yonas")[0]
	plain := s.savingsProduct("Plain savings", object{"rate": "0"})
	a, b := s.opens(marta, plain, nil, ""), s.opens(yonas, plain, nil, "")
	s.deposits(a, "3000", nil, "")
	s.deposits(b, "500.50", nil, "")
	s.nights("2025-12-12")
	// After the day end nobody forgets what still came on that day.
	s.deposits(a, "100", nil, "")
	s.nights("2025-12-14")
	s.troubles(0)
	days := func(from, to string) object { return object{"currency": "ETB", "from": from, "to": to} }
	s.expects("Savings movement", days("2025-12-01", "2025-12-31"), "Plain savings | 2 | 0.00 | 3600.50 | 0.00 | 0.00 | 3600.50\n- | 2 | 0.00 | 3600.50 | 0.00 | 0.00 | 3600.50")
	s.expects("Savings movement", days("2025-12-11", "2025-12-31"), "Plain savings | 2 | 3500.50 | 100.00 | 0.00 | 0.00 | 3600.50\n- | 2 | 3500.50 | 100.00 | 0.00 | 0.00 | 3600.50")
	manager.expects("Savings movement", days("2025-12-11", "2025-12-11"), "Plain savings | 1 | 3000.00 | 0.00 | 0.00 | 0.00 | 3000.00\n- | 1 | 3000.00 | 0.00 | 0.00 | 0.00 | 3000.00")
	s.expects("Savings movement by day", days("2025-12-10", "2025-12-13"), "2025-12-10 | 3500.50 | 0.00 | 3500.50\n2025-12-11 | 0.00 | 0.00 | 3500.50\n2025-12-12 | 100.00 | 0.00 | 3600.50\n2025-12-13 | 0.00 | 0.00 | 3600.50\n- | 3600.50 | 0.00 | -")
	s.expects("Unclaimed accounts", object{"currency": "ETB"}, "- | - | - | - | - | - | 0.00")

	s.copy.db.Exec(t, `UPDATE accounts.account SET status = 'dormant' WHERE id = $1`, a)
	number := s.read("/accounts/" + a)["account"].(object)["number"].(string)
	s.expects("Unclaimed accounts", object{"currency": "ETB"}, "Bole | "+number+" | Marta Of Marta | Plain savings | Dormant | 2025-12-12 | 3100.00\n- | - | - | - | - | - | 3100.00")
	manager.expects("Unclaimed accounts", object{"currency": "ETB"}, "Bole | •••••••••"+number[len(number)-4:]+" | Marta Of Marta | Plain savings | Dormant | 2025-12-12 | 3100.00\n- | - | - | - | - | - | 3100.00")
}

// The ready reports about complaints, late loans, provisions and possible
// debts, each with the rows that a branch may see.
func TestReportsOnTheRest(t *testing.T) {
	t.Parallel()
	l := pays(t, func(c *config.Config) { withReports(t, c) })
	almaz, account := l.saver("Almaz")
	id := l.ready(almaz, "40000", nil)
	l.nights("2025-12-29")
	loan := l.paysOut(id, almaz, account, nil, "")
	number := l.read("/loans/" + loan)["loan"].(object)["number"].(string)
	l.nights("2026-02-04")
	l.does("/late-loans/"+loan+"/contacts", object{"version": l.read("/late-loans/" + loan)["late"].(object)["version"], "how": "call", "who": "client", "on": "2026-02-04", "at": "10:30", "said": "She pays soon",
		"amount": "1000", "pay_on": "2026-02-10"}, "")
	far := l.office("Piassa", "PI", "Branch", l.top())
	put := func(sql string, args ...any) { t.Helper(); l.copy.db.Exec(t, sql, args...) }
	const change = `(SELECT id FROM platform.change LIMIT 1)`
	for n, office := range []string{l.bole, l.bole, far} {
		put(`INSERT INTO possible.debt (id, kind, client_id, office_id, beneficiary, currency, amount, security, starts_on, ends_on, version, change_id) VALUES (uuidv7(), 'guarantee', $1, $2, 'Road authority', 'ETB', $3, 100, '2026-01-01', '2027-06-30', 1, `+change+`)`, almaz, office, 1000*(n+1))
		put(`INSERT INTO complaints.complaint (id, number, client_id, office_id, came, about, way, said, owner_id, taken_on, due_on, state, result, answer, answered_on, version, change_id)
			VALUES (uuidv7(), $1, $2, $3, 'phone', 'fee', 'sms', 'Too much', uuidv7(), '2026-01-02', '2026-01-10', CASE WHEN $4 THEN 'answered' ELSE 'open' END, CASE WHEN $4 THEN 'right' END, CASE WHEN $4 THEN 'Yes' END, CASE WHEN $4 THEN date '2026-01-06' END, 1, `+change+`)`, n+1, almaz, office, n == 0)
	}
	birr := object{"currency": "ETB"}
	month := with(birr, object{"day": "2026-02-04"})
	s := l.tester
	s.expects("Provisions by category", month, "2026-01-31 | By days late | Standard | 0.00 | 1 | 40000.00 | 0.00 | 0.00 | No\n2026-01-31 | Expected loss | Stage 1 | - | 1 | 40655.40 | 0.00 | 620.17 | No")
	l.manager.expects("Provisions by office", month, "East district | Bole | 2026-01-31 | 1 | 40000.00 | 0.00 | 620.17\n- | - | - | 1 | 40000.00 | 0.00 | 620.17")
	l.manager.expects("Guarantees and unused credit lines", birr, "P-1001 | Guarantee | Bole | Almaz Of Almaz | Road authority | 1000.00 | 100.00 | 2027-06-30\nP-1002 | Guarantee | Bole | Almaz Of Almaz | Road authority | 2000.00 | 100.00 | 2027-06-30\n- | - | - | - | - | 3000.00 | 200.00 | -")
	period := object{"from": "2026-01-01", "to": "2026-02-28"}
	s.expects("Complaints by kind", period, "A fee | 3 | 2 | 2 | 1 | 4.00\n- | 3 | 2 | 2 | 1 | -")
	l.manager.expects("Complaints by office", period, "East district | Bole | 2 | 1 | 1 | 4.00\n- | - | 2 | 1 | 1 | -")
	l.manager.expects("Promises of clients", with(period, birr), "2026-02-10 | Bole | "+number+" | Almaz Of Almaz | 1000.00 | 0.00 | Waiting\n- | - | - | - | 1000.00 | 0.00 | -")
	s.expects("Late loans and the next step", birr, "Bole | Selam Of bole | "+number+" | Almaz Of Almaz | 2026-01-30 | 3667.20 | 0 | A visit | Loan officer | 2026-02-18\n- | - | - | - | - | 3667.20 | - | - | - | -")
}
