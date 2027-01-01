package app

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/provisions"
	"binascore.local/backend/platform/day"
)

// again lets the background program do what somebody asked for by hand.
func (s tester) again() {
	s.t.Helper()
	e := jobs.Engine{Jobs: regularJobs(&s.app.accounts, &s.app.shares, &s.app.loans, &s.app.phoneLoans), Log: slog.New(slog.DiscardHandler), Now: func() time.Time { return time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC) }}
	if err := e.Work(ctx, s.in().Pool); err != nil {
		s.t.Fatal(err)
	}
}

// month gives the provisions of a day in full.
func (s tester) month(ends, more string) object {
	s.t.Helper()
	for _, m := range s.items("/provisions/months?currency=ETB") {
		if m := m.(object); m["ends_on"] == ends {
			return s.read("/provisions/months/" + m["id"].(string) + "?currency=ETB" + more)
		}
	}
	s.t.Fatalf("no month ends on %s", ends)
	return nil
}

func provisionGroups(list any) string {
	var out []string
	for _, g := range list.([]any) {
		g := g.(object)
		out = append(out, words(g["name"], g["loans"], g["balance"], g["security"], g["amount"], g["change"]))
	}
	return strings.Join(out, "; ")
}

func (s tester) books(m object, expected string) {
	s.t.Helper()
	x := m["month"].(object)
	s.does("/provisions/months/"+x["id"].(string)+"/book", object{"version": x["version"]}, expected)
}

// at is the balance of a ledger account on a day, credit above zero.
func (s tester) at(code, date string) string {
	s.t.Helper()
	var sum string
	if err := s.copy.db.App.QueryRow(ctx, `SELECT coalesce(sum(l.credit - l.debit), 0)::numeric(20, 2)::text FROM ledger.line l JOIN ledger.account a ON a.id = l.account_id WHERE a.code = $1 AND l.business_date <= $2`, code, date).Scan(&sum); err != nil {
		s.t.Fatal(err)
	}
	return sum
}

func (s tester) provisionRule(change object) {
	s.t.Helper()
	r := s.read("/provisions/rule")
	s.put("/provisions/rule", with(object{"version": r["version"], "way": r["way"], "take_back": r["take_back"], "calendar": r["calendar"]}, change), "")
}

func TestProvisions(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	tigist, other := l.saver("Tigist")
	late := l.lendsTo(almaz, account, "40000", nil)
	good := l.lendsTo(tigist, other, "20000", nil)
	l.deposits(other, "20000", nil, "")
	l.nights("2026-01-29")
	pay := func(date string) { l.paid(good, other, date, "1833.60", nil, "") }
	pay("2026-01-29")
	l.nights("2026-02-01")

	// Both ways: nothing by late days, the first year and stage 1 as expected.
	jan := l.month("2026-01-31", "")
	if got := provisionGroups(jan["by_days"]); !strings.HasPrefix(got, "Standard 2 ") {
		t.Errorf("by late days in January: %s", got)
	}
	if got := provisionGroups(jan["by_stage"]); !strings.HasPrefix(got, "1 2 ") {
		t.Errorf("by stage in January: %s", got)
	}
	if x := jan["month"].(object); x["state"] != "ready" || x["regulator"] != "0.00" || x["own"] == "0.00" || fmt.Sprint(x["loans"]) != "2" {
		t.Errorf("January: %v", x)
	}
	l.books(jan, "")
	l.books(l.month("2026-01-31", ""), "provisions_booked")
	if got := l.at("12900", "2026-02-01"); got != "0.00" {
		t.Errorf("nothing to put aside, but %s", got)
	}

	// 92 late days on the evening of 30 April: a quarter of the principal.
	for _, date := range []string{"2026-02-28", "2026-03-29", "2026-04-29"} {
		l.nights(date)
		pay(date)
	}
	l.nights("2026-05-02")
	l.troubles(0)
	apr := l.month("2026-04-30", "")
	if got := provisionGroups(apr["by_days"]); !strings.HasSuffix(got, "Substandard 1 40000.00 0.00 10000.00 10000.00") {
		t.Errorf("by late days in April: %s", got)
	}
	if got := provisionGroups(apr["by_stage"]); !strings.Contains(got, "; 3 1 4") {
		t.Errorf("by stage in April: %s", got)
	}
	if words(apr["before"], apr["to_book"], len(apr["problems"].([]any)), apr["compared_with"]) != "0.00 10000.00 0 2026-03-31" {
		t.Errorf("before booking: %v", apr)
	}
	at := "/provisions/months/" + apr["month"].(object)["id"].(string)
	if list := l.items(at + "/loans?currency=ETB&way=regulator&group=Substandard"); len(list) != 1 || list[0].(object)["id"] != late || words(list[0].(object)["late_days"], list[0].(object)["rate"], list[0].(object)["amount"]) != "92 25 10000.00" {
		t.Errorf("the loans behind it: %v", list)
	}
	if list := l.items(at + "/loans?currency=ETB&way=own&group=3"); len(list) != 1 {
		t.Errorf("the loans in stage 3: %v", list)
	}
	if first := l.read(at + "/loans?currency=ETB&way=own&limit=1"); len(l.items(at+"/loans?currency=ETB&way=own&limit=1&cursor="+first["next"].(string))) != 1 {
		t.Error("there is no second page")
	}
	// Who asked does not say yes, and it is booked once.
	l.books(apr, "")
	l.books(l.month("2026-04-30", ""), "provisions_booked")
	l.books(l.month("2026-03-31", ""), "provisions_later")
	if words(l.at("12900", "2026-04-29"), l.at("12900", "2026-04-30"), l.at("53100", "2026-04-30")) != "0.00 10000.00 -10000.00" {
		t.Errorf("in the books: %s", l.at("12900", "2026-04-30"))
	}
	if o := l.month("2026-04-30", "&below="+l.bole)["offices"].([]any); len(o) != 1 || o[0].(object)["entry"] == nil {
		t.Errorf("the offices: %v", o)
	}

	// The next month: the late one was written off and leaves the provision,
	// and the own estimate is booked from now on, each month anew.
	l.loses(late, "write_off", nil, "")
	l.provisionRule(object{"way": "own", "take_back": true})
	l.nights("2026-06-02")
	may := l.month("2026-05-31", "")
	if got := provisionGroups(may["by_days"]); !strings.HasPrefix(got, "Standard 1 ") || !strings.HasSuffix(got, "Substandard 0 0.00 0.00 0.00 -10000.00") {
		t.Errorf("after writing off: %s", got)
	}
	own := may["month"].(object)["own"].(string)
	l.books(may, "")
	if got := words(l.at("12900", "2026-05-31"), l.at("12900", "2026-06-01")); got != own+" 0.00" || own == "0.00" {
		t.Errorf("booked %s and taken back: %s", own, got)
	}
	if x := l.month("2026-05-31", ""); x["month"].(object)["taken_back"] != true || x["before"] != "10000.00" {
		t.Errorf("May: %v", x["month"])
	}
	l.booksFit()
	l.loansFit()
}

func TestProvisionsWithOtherRules(t *testing.T) {
	t.Parallel()
	l := pays(t)
	almaz, account := l.saver("Almaz")
	gold := l.add("/risk-rules/collateral_type", "Gold", object{"quality": "21 carat", "unit": "gram", "currency": "ETB", "price": "1000", "share": "80"}, object{"quantity": "10"})
	chain := newID()
	l.officer.put("/clients/"+almaz+"/collateral/"+chain, object{"version": 0, "type_id": gold, "name": "Gold chain", "quantity": "50", "files": []any{}, "status": "here"}, "")
	l.lendsTo(almaz, account, "40000", object{"count": 24, "security": []object{{"client_id": almaz, "item_id": chain, "amount": "30000"}}})
	l.provisionRule(object{"calendar": "ethiopian"})

	// Tir ends on 7 February 2026.
	l.nights("2026-02-09")
	if list := l.items("/provisions/months?currency=ETB"); len(list) != 2 || list[0].(object)["ends_on"] != "2026-02-07" || list[1].(object)["ends_on"] != "2026-01-08" {
		t.Fatalf("the months: %v", list)
	}
	m := l.month("2026-02-07", "")
	was := m["month"].(object)["own"]
	if m["month"].(object)["regulator"] != "0.00" {
		t.Errorf("before: %v", m["month"])
	}
	if n := l.copy.db.Count(t, `SELECT max(cardinality(owed)) FROM provisions.loan`); n != 2 {
		t.Errorf("a loan of two years has %d amounts", n)
	}
	// The criteria change after the end of the month.
	id := l.item("/risk-rules/provisioning", "Standard criteria")
	content := l.read("/risk-rules/provisioning/" + id)["versions"].([]any)[0].(object)["content"].(object)
	var rows []any
	for _, r := range content["categories"].([]any) {
		r := r.(object)
		if r["category"] == "Standard" {
			r = with(r, object{"rate": "1"})
		}
		rows = append(rows, r)
	}
	l.anew("/risk-rules/provisioning", id, "Standard criteria", with(content, object{"categories": rows, "security": "50"}), object{"days": 100, "balance": "10000"}, "")
	x := m["month"].(object)
	path := "/provisions/months/" + x["id"].(string)
	l.does(path+"/again", object{"version": 99}, "changed_meanwhile")
	l.does(path+"/again", object{"version": x["version"]}, "")
	l.does(path+"/again", object{"version": x["version"]}, "provisions_working")
	if m := l.month("2026-02-07", ""); m["month"].(object)["state"] != "working" || fmt.Sprint(m["problems"]) != "[working]" {
		t.Errorf("while it works: %v", m["month"])
	}
	l.again()
	m = l.month("2026-02-07", "")
	if x := m["month"].(object); x["state"] != "ready" || x["regulator"] != "250.00" || x["own"] != was {
		t.Errorf("worked out again: %v, before %v", x, was)
	}
	l.provisionRule(object{"way": "own"})
	// A year does not end before the provisions of its last day are booked.
	ends, _ := day.Parse("2026-02-07")
	needs := func() bool {
		step, err := provisions.YearNeeds(ctx, l.copy.db.App, ends)
		if err != nil {
			t.Fatal(err)
		}
		return !step.Done
	}
	if !needs() {
		t.Error("the year could end without provisions")
	}
	l.books(m, "")
	if needs() {
		t.Error("the year still waits for the provisions")
	}
	if got := l.at("12900", "2026-02-07"); got != was {
		t.Errorf("booked %s and not %v", got, was)
	}
	l.booksFit()
}

// provisionSamples puts loans at the end of two months, one for each kind of
// screen, and lets the background program work them out.
func (s tester) provisionSamples() {
	s.t.Helper()
	product := s.add("/products/loan", "Loan for small shops", s.loanTerms(), object{"date": "2026-12-23"})
	for _, ends := range []string{"2026-10-31", "2026-11-30"} {
		s.copy.db.Exec(s.t, `
			WITH c AS (SELECT id FROM platform.change LIMIT 1), m AS (INSERT INTO provisions.month (ends_on, state, change_id) SELECT $1, 'ready', c.id FROM c RETURNING id),
				o AS (SELECT id, row_number() OVER (ORDER BY id) AS n FROM organisation.office WHERE external_id IN ('BLE', 'B-2', 'B-3'))
			INSERT INTO provisions.loan (month_id, loan_id, number, office_id, product_id, currency, principal, carried, owed, security, late_days, lost, rate, r_group, r_amount, o_group, o_amount)
			SELECT m.id, uuidv7(), '1001020' || lpad(k::text, 6, '0'), o.id, $2, 'ETB', x.owed, x.owed * 1.02, ARRAY[x.owed * 1.02, x.owed * 0.4], CASE WHEN k % 3 = 0 THEN x.owed / 2 ELSE 0 END,
				CASE WHEN k % 40 = 0 THEN 400 WHEN k % 20 = 0 THEN 200 WHEN k % 10 = 0 THEN 100 WHEN k % 7 = 0 THEN 40 ELSE 0 END, false, 24, '', 0, '', 0
			FROM m, generate_series(1, 90) k CROSS JOIN LATERAL (SELECT (20000 + k * 750 + extract(month FROM $1::date) * 100)::numeric AS owed) x JOIN o ON o.n = 1 + k % 3`, ends, product)
		x := s.month(ends, "")["month"].(object)
		s.does("/provisions/months/"+x["id"].(string)+"/again", object{"version": x["version"]}, "")
		s.again()
	}
}
