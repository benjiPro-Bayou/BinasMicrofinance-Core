package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// entry books one amount by hand.
func (s tester) entry(office, date, debit, credit, amount, expected string) object {
	s.t.Helper()
	return s.does("/ledger/entries", object{"office_id": office, "currency": "ETB", "date": date,
		"debit": []object{part(s.account(debit), amount)}, "credit": []object{part(s.account(credit), amount)}}, expected)
}

// trial writes a trial balance in one line: code, start, debit, credit, end.
func (s tester) trial(query string) string {
	s.t.Helper()
	a := s.read("/ledger/trial-balance?currency=ETB&" + query)
	var list []string
	for _, l := range a["lines"].([]any) {
		l := l.(object)
		list = append(list, fmt.Sprint(l["account"].(object)["code"], " ", l["start"], " ", l["debit"], " ", l["credit"], " ", l["end_debit"], "/", l["end_credit"]))
	}
	t := a["total"].(object)
	if t["debit"] != t["credit"] || t["end_debit"] != t["end_credit"] || t["start"] != "0.00" {
		s.t.Errorf("the trial balance %s is not equal: %v", query, t)
	}
	return strings.Join(list, "; ")
}

// statement writes the parts of a statement: name, total and lines.
func (s tester) statement(query string) string {
	s.t.Helper()
	a := s.read("/ledger/statement?currency=ETB&" + query)
	var parts []string
	for _, p := range a["parts"].([]any) {
		p := p.(object)
		text := fmt.Sprint(p["part"], " ", p["total"])
		if p["before"] != nil {
			text += fmt.Sprint(" (", p["before"], ")")
		}
		for _, l := range p["lines"].([]any) {
			l := l.(object)
			text += fmt.Sprint(", ", l["name"], " ", l["amount"])
		}
		parts = append(parts, text)
	}
	return strings.Join(append(parts, fmt.Sprint("result ", a["result"])), "; ")
}

func (s tester) same(what, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s:\n got %s\nwant %s", what, got, want)
	}
}

func (s tester) birr(text string) money.Amount {
	s.t.Helper()
	c, err := money.NewCurrency("ETB", 2, money.HalfUp)
	if err != nil {
		s.t.Fatal(err)
	}
	return books{tester: s, birr: c}.amount(text)
}

func closes(office, until string, below bool) object {
	return object{"office_id": office, "below": below, "until": until, "comment": "Month end"}
}

// income gives an account for income that takes entries by hand.
func (s tester) income() {
	s.t.Helper()
	s.put("/ledger/accounts/"+newID(), object{"version": 0, "code": "41900", "name": "Other income", "kind": "income", "header": false, "parent_id": s.account("40000"),
		"manual": "both", "description": "", "status": "active"}, "")
}

func TestClosing(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	bole, arada := s.office("Bole", "BL", "Branch", east), s.office("Arada", "AR", "Branch", east)
	s.entry(bole, "2026-10-05", "54100", "10200", "100.00", "")
	old := s.entry(bole, "2026-11-10", "54100", "10200", "40.00", "")
	s.entry(arada, "2026-11-15", "54200", "10200", "7.00", "")
	s.entry(bole, "2026-12-01", "54100", "10200", "5.00", "")
	november := "10200 -100.00 0.00 47.00 0.00/147.00; 54100 100.00 40.00 0.00 140.00/0.00; 54200 0.00 7.00 0.00 7.00/0.00"
	look := "from=2026-11-01&until=2026-11-30"
	s.same("November", s.trial(look), november)

	s.does("/ledger/closings", closes(east, "2026-12-24", true), "close_later")
	s.does("/ledger/closings", closes(newID(), "2026-11-30", true), "not_found")
	if d := s.does("/ledger/closings", closes(east, "2026-11-30", true), ""); fmt.Sprint(d["offices"]) != "3" {
		t.Errorf("closed: %v", d)
	}
	s.does("/ledger/closings", closes(east, "2026-11-30", true), "closed_already")
	s.same("November, closed", s.trial(look), november)
	s.booksFit()
	s.same("November, closed and counted", s.trial(look), november)

	// Nothing gets into the closed days, by any way.
	s.entry(bole, "2026-11-30", "54100", "10200", "1.00", "period_closed")
	s.does("/ledger/opening-balances", object{"office_id": bole, "currency": "ETB", "date": "2026-07-07", "debit": []object{part(s.account("10200"), "1.00")}, "credit": []object{part(s.account("31100"), "1.00")}}, "period_closed")
	b := books{tester: s}
	err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		date, err := day.Parse("2026-11-30")
		if err != nil {
			return err
		}
		office := uuid.MustParse(bole)
		_, err = ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.correction", Office: office, Date: date, Lines: []ledger.Line{
			{Office: office, Account: uuid.MustParse(s.account("10200")), Debit: s.birr("1.00")}, {Office: office, Account: uuid.MustParse(s.account("12100")), Credit: s.birr("1.00")}}})
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Errorf("another module books in a closed period: %v", err)
	}
	for _, sql := range []string{`UPDATE ledger.closed SET until = NULL`, `DELETE FROM ledger.closed`, `UPDATE ledger.frozen SET debit = 0`, `INSERT INTO ledger.frozen_day VALUES ('` + bole + `', '2026-12-01')`} {
		if _, err := s.copy.db.App.Exec(ctx, sql); err == nil {
			t.Errorf("the program may do this: %s", sql)
		}
	}
	// A mistake of a closed month is reversed on an open day.
	s.does("/ledger/entries/"+old["id"].(string)+"/reverse", object{"comment": "Wrong month"}, "")
	s.entry(bole, "2026-12-01", "54100", "10200", "3.00", "")
	s.entry(s.top(), "2026-11-30", "54100", "10200", "2.00", "")
	s.same("November with the head office", s.trial(look), strings.NewReplacer("47.00", "49.00", "147.00", "149.00", "100.00 40.00", "100.00 42.00", "140.00/", "142.00/").Replace(november))
	s.same("November of the district", s.trial(look+"&below="+east), november)
	s.same("December", s.trial("from=2026-12-01&until=2026-12-31&below="+east), "10200 -147.00 40.00 8.00 0.00/115.00; 54100 140.00 8.00 40.00 108.00/0.00; 54200 7.00 0.00 0.00 7.00/0.00")

	// The statement of an open month names the offices that are not closed.
	if o := s.read("/ledger/trial-balance?currency=ETB&until=2026-11-30")["open"].(object); fmt.Sprint(o["count"]) != "1" || len(o["names"].([]any)) != 1 {
		t.Errorf("open offices: %v", o)
	}
	if o := s.read("/ledger/trial-balance?currency=ETB&until=2026-12-01&below=" + east)["open"].(object); fmt.Sprint(o["count"]) != "2" || !strings.Contains(fmt.Sprint(o["names"]), "Arada") {
		t.Errorf("open offices: %v", o)
	}
	list := s.read("/ledger/closings?before=2026-11-30")
	if items := list["items"].([]any); len(items) != 1 || items[0].(object)["until"] != nil || list["last_day"] != "2026-12-23" {
		t.Errorf("not closed yet: %v", list)
	}
	if items := s.items("/ledger/closings?search=bole"); len(items) != 1 || items[0].(object)["until"] != "2026-11-30" || items[0].(object)["by"] != "abel desta" || items[0].(object)["comment"] != "Month end" {
		t.Errorf("closed: %v", items)
	}

	// Opening again takes a second person.
	again := object{"office_id": bole, "below": false, "from": "2026-11-20", "comment": "The rent is missing"}
	request := s.waits("POST", "/ledger/closings/open", again)
	s.entry(bole, "2026-11-25", "54100", "10200", "9.00", "period_closed")
	s.says(request, "approve", "", 409, "own_request")
	s.second.says(request, "approve", "", 200, "approved")
	s.does("/ledger/closings/open", again, "not_closed")
	s.entry(bole, "2026-11-19", "54100", "10200", "9.00", "period_closed")
	s.entry(arada, "2026-11-25", "54100", "10200", "9.00", "period_closed")
	s.entry(bole, "2026-11-25", "54100", "10200", "9.00", "")
	with9 := strings.NewReplacer("47.00", "56.00", "147.00", "156.00", "100.00 40.00", "100.00 49.00", "140.00/", "149.00/").Replace(november)
	s.same("November after the correction", s.trial(look+"&below="+east), with9)
	s.booksFit()
	s.does("/ledger/closings", closes(east, "2026-12-20", true), "")
	s.same("November after closing later", s.trial(look+"&below="+east), with9)
	s.booksFit()
	s.does("/ledger/closings/open", object{"office_id": s.top(), "below": true, "from": "2026-01-01", "comment": "All open"}, "")
	s.same("November with everything open", s.trial(look+"&below="+east), with9)
	s.booksFit()
}

// While a period closes, entries for it still come in. Each one is either in
// the frozen sums or refused.
func TestClosingWhileBooking(t *testing.T) {
	t.Parallel()
	b := openBooks(t, 2, 0, 0)
	date, err := day.Parse("2026-11-30")
	if err != nil {
		t.Fatal(err)
	}
	bank, rent := uuid.MustParse(b.account("10200")), uuid.MustParse(b.account("54100"))
	var wait sync.WaitGroup
	var booked, refused int
	var count sync.Mutex
	closed := make(chan struct{})
	for n := range 6 {
		wait.Go(func() {
			for after := 0; after < 5; {
				select {
				case <-closed:
					after++
				default:
				}
				office := b.offices[n%2]
				err := b.book(func(ctx context.Context, tx pgx.Tx, c change.Record) error {
					_, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "test.late", Office: office, Date: date, Lines: []ledger.Line{
						{Office: office, Account: rent, Debit: b.amount("1.00")}, {Office: office, Account: bank, Credit: b.amount("1.00")}}})
					return err
				})
				count.Lock()
				if err == nil {
					booked++
				} else if strings.Contains(err.Error(), "closed") {
					refused++
				} else {
					t.Error(err)
				}
				count.Unlock()
			}
		})
	}
	b.does("/ledger/closings", closes(b.top(), "2026-11-30", true), "")
	close(closed)
	wait.Wait()
	t.Logf("%d booked, %d refused", booked, refused)
	if booked == 0 || refused < 30 {
		t.Errorf("%d booked, %d refused", booked, refused)
	}
	b.same("the sums", b.trial("until=2026-11-30"), fmt.Sprintf("10200 0.00 0.00 %d.00 0.00/%d.00; 54100 0.00 %d.00 0.00 %d.00/0.00", booked, booked, booked, booked))
	b.booksFit()
}

func TestStatements(t *testing.T) {
	t.Parallel()
	b := openBooks(t, 2, 4, 0) // 4,000.00 of savings, in cash, today
	s := b.tester
	s.income()
	east := s.items("/offices?search=east")[0].(object)["id"].(string)
	first, other := b.offices[0].String(), b.offices[1].String()
	s.entry(first, "2026-11-10", "10200", "41900", "900.00", "")
	s.entry(other, "2026-11-12", "54100", "10200", "200.00", "")
	s.entry(s.top(), "2026-11-12", "10200", "31100", "5000.00", "")
	s.entry(first, "2026-12-10", "10200", "41900", "300.00", "")
	s.entry(first, "2026-12-11", "10200", "22100", "1000.00", "")
	// A client of one branch pays one of another: 250.00 between the branches.
	if err := b.pay(b.clients[0], b.clients[1], "250.00"); err != nil {
		t.Fatal(err)
	}
	december := "from=2026-12-01&until=2026-12-31"
	before := "&compare_from=2026-11-01&compare_until=2026-11-30"
	for range 2 {
		s.same("balance sheet", s.statement("kind=balance&until=2026-12-31&compare_until=2026-11-30"),
			"assets 11000.00 (5700.00), Cash with tellers 4000.00, Bank 7000.00; liabilities 5000.00 (0.00), Client savings 4000.00, Borrowings 1000.00; "+
				"equity 6000.00 (5700.00), Share capital 5000.00, Result that is not closed yet 1000.00; result 1000.00")
		s.same("income", s.statement("kind=income&"+december+before), "income 300.00 (900.00), Other income 300.00; expense 0.00 (200.00), Rent and admin 0.00; result 300.00")
		s.same("cash flow", s.statement("kind=cash_flow&"+december),
			"start 5700.00, Bank 5700.00; operating 4300.00, Result of the days 300.00, Client savings 4000.00; investing 0.00; financing 1000.00, Borrowings 1000.00; "+
				"end 11000.00, Cash with tellers 4000.00, Bank 7000.00; result 300.00")
		// One branch shows what it owes the other. For the district, as for all, it is taken out.
		if got := s.trial(december + "&below=" + first); !strings.Contains(got, "18000 0.00 0.00 250.00 0.00/250.00") {
			t.Errorf("one branch: %s", got)
		}
		for _, of := range []string{"", "&below=" + east} {
			if got := s.trial(december + of); strings.Contains(got, "18000") {
				t.Errorf("money between branches: %s", got)
			}
		}
		if err := ledger.Count(ctx, s.in()); err != nil {
			t.Fatal(err)
		}
	}

	// The parts together are the income statement.
	results := func(query string) string {
		a := s.read("/ledger/results?currency=ETB&" + query)
		var list []string
		for _, r := range append(a["items"].([]any), a["total"]) {
			r := r.(object)
			name := "Total"
			if o, ok := r["office"].(object); ok {
				name = fmt.Sprint(o["name"], "+", r["below"])
			}
			list = append(list, fmt.Sprint(name, " ", r["income"], " ", r["expense"], " ", r["result"], " ", r["before"]))
		}
		return strings.Join(list, "; ")
	}
	name := s.items("/offices?limit=200")
	head := ""
	for _, o := range name {
		if o.(object)["id"] == s.top() {
			head = o.(object)["name"].(string)
		}
	}
	s.same("results", results("from=2026-11-01&until=2026-12-31"+before), head+"+0 0.00 0.00 0.00 0.00; District East+2 1200.00 200.00 1000.00 700.00; Total 1200.00 200.00 1000.00 700.00")
	s.same("results of the district", results("from=2026-11-01&until=2026-12-31&below="+east),
		"District East+0 0.00 0.00 0.00 <nil>; Branch 0+0 1200.00 0.00 1200.00 <nil>; Branch 1+0 0.00 200.00 -200.00 <nil>; Total 1200.00 200.00 1000.00 <nil>")

	between := s.read("/ledger/between-offices?currency=ETB&below=" + east)
	if items := between["items"].([]any); len(items) != 3 || items[1].(object)["net"] != "-250.00" || items[2].(object)["gets"] != "250.00" || between["total"].(object)["net"] != "0.00" {
		t.Errorf("between offices: %v", between)
	}
	if got := s.read("/ledger/between-offices?currency=ETB"); got["total"].(object)["net"] != "0.00" || got["opening"] != nil {
		t.Errorf("between offices: %v", got)
	}

	for query, code := range map[string]string{"kind=income&until=2026-12-31": "date_missing", "kind=income&from=2026-12-31&until=2026-12-01": "date_order", "kind=income&from=2026-12-01&until=2026-12-31&compare_until=2026-11-30": "date_missing"} {
		if status, a := s.sendOnly("GET", "/ledger/statement?currency=ETB&"+query, nil, uuid.Must(uuid.NewV7())); status != 422 || a["code"] != code {
			t.Errorf("%s: %d %v, expected %s", query, status, a, code)
		}
	}
	// The general ledger ends where the trial balance of the same day does.
	if got := s.trial("until=2026-12-24"); !strings.Contains(got, "10200 0.00 7200.00 200.00 7000.00/0.00") || s.balance("10200") != "ETB 7000.00" {
		t.Errorf("trial balance: %s, ledger %s", got, s.balance("10200"))
	}
	s.booksFit()
}

// The old books come in one office after the other. Until the last one is
// there, what offices owe each other is not zero, and nobody has to stop.
func TestOpeningBetweenOffices(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	bole, arada := s.office("Bole", "BL", "Branch", east), s.office("Arada", "AR", "Branch", east)
	form := func(office, debit, credit string) object {
		return object{"office_id": office, "currency": "ETB", "date": "2026-07-07", "debit": []object{part(s.account(debit), "300.00")}, "credit": []object{part(s.account(credit), "300.00")}}
	}
	s.does("/ledger/opening-balances", form(bole, "18000", "31100"), "")
	s.booksFit()
	if got := s.read("/ledger/between-offices?currency=ETB"); got["total"].(object)["net"] != "300.00" || got["opening"] != "300.00" {
		t.Errorf("between offices: %v", got)
	}
	s.does("/ledger/opening-balances", form(arada, "10200", "18000"), "")
	s.booksFit()
	if got := s.read("/ledger/between-offices?currency=ETB"); got["total"].(object)["net"] != "0.00" || got["opening"] != nil {
		t.Errorf("between offices: %v", got)
	}
	s.does("/ledger/opening-balances", form(east, "10200", "22700"), "opening_suspense")

	// A one sided amount from anywhere else is found the same night.
	s.copy.db.Exec(t, `INSERT INTO ledger.account_total AS t (account_id, office_id, currency, debit, credit) VALUES ($1, $2, 'ETB', 1, 0)
		ON CONFLICT (account_id, office_id, currency) DO UPDATE SET debit = t.debit + 1`, s.account("18000"), bole)
	wrong, err := ledger.Check(ctx, s.copy.db.App)
	if err != nil || !strings.Contains(fmt.Sprint(wrong), "between offices") {
		t.Errorf("found: %v %v", wrong, err)
	}
}

func TestSuspense(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	bole := s.office("Bole", "BL", "Branch", east)
	tigist, away := s.employee("Tigist", bole), s.employee("Sara", s.office("Arada", "AR", "Branch", east))
	form := object{"office_id": bole, "currency": "ETB", "direction": "in", "amount": "2200.00", "account_id": s.account("10200"), "received_on": "2026-12-17",
		"reference": "BANK 77", "known": "Account number has a wrong digit", "owner_id": tigist, "due_on": "2026-12-26"}
	for expected, change := range map[string]object{"due_past": {"due_on": "2026-12-23"}, "other_office": {"owner_id": away}, "not_found": {"owner_id": newID()}, "date_later": {"received_on": "2026-12-25"},
		"amount_wrong": {"amount": "0.00"}, "account_not_manual": {"account_id": s.account("12100")}} {
		s.does("/ledger/suspense", with(form, change), expected)
	}
	a := s.does("/ledger/suspense", form, "")
	id := a["id"].(string)
	gone := s.does("/ledger/suspense", with(form, object{"direction": "out", "amount": "50.00", "known": "The bank took it", "received_on": "2026-12-24", "due_on": "2026-12-31"}), "")["id"].(string)
	if got := s.balance("22700"); got != "ETB 2150.00" {
		t.Errorf("not matched: %s", got)
	}
	s.booksFit()
	list := s.read("/ledger/suspense")
	first := list["items"].([]any)[0].(object)
	if first["id"] != id || fmt.Sprint(first["days"]) != "7" || first["late"] != false || first["owner"].(object)["id"] != tigist || fmt.Sprint(list["open"], list["late"], list["oldest"]) != "2 0 7" ||
		fmt.Sprint(list["sums"]) != "[map[currency:ETB in:2200.00 out:50.00]]" {
		t.Errorf("list: %v", list)
	}
	s.moveBusinessDate("2026-12-28")
	if got := s.items("/ledger/suspense?state=late"); len(got) != 1 || got[0].(object)["late"] != true || fmt.Sprint(got[0].(object)["days"]) != "11" {
		t.Errorf("late: %v", got)
	}
	for query, want := range map[string]int{"?search=wrong+digit": 1, "?search=2200": 1, "?search=nothing": 0, "?owner=" + tigist: 2, "?owner=" + away: 0, "?below=" + bole: 2, "?state=solved": 0, "?limit=1": 1} {
		if got := len(s.items("/ledger/suspense" + query)); got != want {
			t.Errorf("%q: %d, expected %d", query, got, want)
		}
	}
	next := s.read("/ledger/suspense?limit=1")["next"].(string)
	if got := s.items("/ledger/suspense?limit=1&cursor=" + next); len(got) != 1 || got[0].(object)["id"] != gone {
		t.Errorf("second page: %v", got)
	}
	change := object{"version": 1, "known": "The client called", "owner_id": tigist, "due_on": "2026-12-30"}
	s.put("/ledger/suspense/"+id, change, "")
	s.put("/ledger/suspense/"+id, change, "changed_meanwhile")
	s.put("/ledger/suspense/"+newID(), change, "not_found")

	solve := object{"version": 2, "comment": "The bank named the sender", "parts": []object{part(s.account("22100"), "2000.00"), part(s.account("10200"), "200.00")}}
	path := "/ledger/suspense/" + id + "/solve"
	s.does(path, with(solve, object{"parts": []object{part(s.account("22100"), "2000.00")}}), "parts_not_whole")
	s.does(path, with(solve, object{"parts": []object{part(s.account("21100"), "2200.00")}}), "account_not_manual")
	s.does(path, with(solve, object{"version": 1}), "changed_meanwhile")
	s.does(path, solve, "")
	s.does(path, solve, "solved_already")
	s.put("/ledger/suspense/"+id, with(change, object{"version": 3}), "solved_already")
	s.does("/ledger/suspense/"+gone+"/solve", object{"version": 1, "comment": "A fee of the bank", "parts": []object{part(s.account("54100"), "50.00")}}, "")
	if x := s.read("/ledger/suspense/" + id); x["solved_on"] != "2026-12-28" || x["solution"] != "The bank named the sender" || x["solved_entry"] == nil || fmt.Sprint(x["days"]) != "11" {
		t.Errorf("solved: %v", x)
	}
	if got := s.balance("22700"); got != "ETB 0.00" {
		t.Errorf("not matched: %s", got)
	}
	if got := s.items("/ledger/suspense?state=solved"); len(got) != 2 {
		t.Errorf("solved: %v", got)
	}
	s.booksFit()
}

func TestYearEnd(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	if a := s.read("/ledger/years"); a["next"] != nil || len(a["steps"].([]any)) != 0 {
		t.Errorf("without entries: %v", a)
	}
	s.income()
	east := s.office("District East", "DE", "District", s.top())
	bole, arada := s.office("Bole", "BL", "Branch", east), s.office("Arada", "AR", "Branch", east)
	owner := s.employee("Tigist", s.top())
	s.entry(bole, "2026-06-01", "10200", "41900", "500.00", "")
	s.entry(bole, "2026-06-02", "54100", "10200", "200.00", "")
	s.entry(arada, "2026-07-07", "10200", "41900", "100.10", "")
	s.entry(bole, "2026-07-08", "54100", "10200", "50.00", "") // the new year
	item := s.does("/ledger/suspense", object{"office_id": arada, "currency": "ETB", "direction": "in", "amount": "5.00", "account_id": s.account("10200"), "received_on": "2026-06-30",
		"known": "No name", "owner_id": owner, "due_on": "2026-12-31"}, "")["id"].(string)
	steps := func() string {
		var list []string
		for _, x := range s.read("/ledger/years")["steps"].([]any) {
			if x := x.(object); x["done"] != true {
				list = append(list, fmt.Sprint(x["step"], " ", x["count"], " ", x["names"]))
			}
		}
		return strings.Join(list, "; ")
	}
	end := object{"ends_on": "2026-07-07", "comment": "Year 2018"}
	next := s.read("/ledger/years")["next"].(object)
	if next["starts_on"] != "2025-07-08" || next["ends_on"] != "2026-07-07" || fmt.Sprint(next["results"]) != "[map[amount:400.10 currency:ETB]]" {
		t.Errorf("next year: %v", next)
	}
	if got := steps(); !strings.HasPrefix(got, "offices 2 [") || !strings.HasSuffix(got, "suspense 1 [Arada, 5.00 ETB]") {
		t.Errorf("steps: %s", got)
	}
	s.does("/ledger/years", end, "year_not_ready")
	s.does("/ledger/closings", closes(s.top(), "2026-07-07", true), "")
	s.does("/ledger/closings", closes(bole, "2026-10-31", true), "")
	s.does("/ledger/suspense/"+item+"/solve", object{"version": 1, "comment": "Found", "parts": []object{part(s.account("22100"), "5.00")}}, "")
	s.same("steps", steps(), "")
	s.does("/ledger/years", with(end, object{"ends_on": "2027-07-07"}), "year_wrong")
	year := "from=2025-07-08&until=2026-07-07"
	income := s.statement("kind=income&" + year)
	s.same("income of the year", income, "income 600.10, Other income 600.10; expense 200.00, Rent and admin 200.00; result 400.10")
	flow := s.statement("kind=cash_flow&" + year)

	// An account that was switched off meanwhile is emptied all the same.
	s.put("/ledger/accounts/"+s.account("54100"), object{"version": 1, "code": "54100", "name": "Rent and admin", "kind": "expense", "header": false, "parent_id": s.account("50000"),
		"manual": "both", "description": "", "status": "disabled"}, "")
	request := s.waits("POST", "/ledger/years", end)
	if r := s.second.read("/requests/" + request)["request"].(object); r["amount"] != "400.1" || r["money"] != true {
		t.Errorf("request: %v", r)
	}
	s.second.says(request, "approve", "", 200, "approved")

	for range 2 {
		s.same("income after the year end", s.statement("kind=income&"+year), income)
		s.same("cash flow after the year end", s.statement("kind=cash_flow&"+year), flow)
		s.same("balance sheet of the last day", s.statement("kind=balance&until=2026-07-07"),
			"assets 400.10, Bank 400.10; liabilities 0.00; equity 400.10, Retained earnings 400.10; result 0.00")
		// Bole was closed until October already; its sums hold the year end too.
		s.same("October of Bole", s.trial("from=2026-07-08&until=2026-10-31&below="+bole), "10200 300.00 0.00 50.00 250.00/0.00; 32100 -300.00 0.00 0.00 0.00/300.00; 54100 0.00 50.00 0.00 50.00/0.00")
		s.booksFit()
	}
	years := s.read("/ledger/years")
	if y := years["items"].([]any)[0].(object); y["ends_on"] != "2026-07-07" || y["by"] != "abel desta" || fmt.Sprint(y["results"]) != "[map[amount:400.10 currency:ETB]]" || y["account"].(object)["code"] != "32100" {
		t.Errorf("ended: %v", y)
	}
	if n := years["next"].(object); n["starts_on"] != "2026-07-08" || n["ends_on"] != "2027-07-07" || !strings.Contains(steps(), "over 196") {
		t.Errorf("next: %v %s", n, steps())
	}
	// The old year stays closed, also for an office that opens later.
	s.does("/ledger/years", end, "year_wrong")
	s.does("/ledger/closings/open", object{"office_id": bole, "below": false, "from": "2026-07-07", "comment": "No"}, "year_closed")
	s.does("/ledger/closings/open", object{"office_id": bole, "below": false, "from": "2026-07-08", "comment": "Yes"}, "")
	s.entry(s.office("Mekane", "MK", "Branch", east), "2026-07-07", "54200", "10200", "1.00", "period_closed")
	s.entry(bole, "2026-07-08", "54200", "10200", "1.00", "")
	s.booksFit()
	if got := s.read("/ledger/closings")["year_until"]; got != "2026-07-07" {
		t.Errorf("closed for good until %v", got)
	}
}
