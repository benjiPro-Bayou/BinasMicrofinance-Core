package app

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"binascore.local/backend/platform/config"
)

// clock is the time that the reports see.
type clock struct {
	sync.Mutex
	at time.Time
}

func (c *clock) set(t *testing.T, text string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		t.Fatal(err)
	}
	c.Lock()
	defer c.Unlock()
	c.at = at
}

func (c *clock) add(d time.Duration) { c.Lock(); defer c.Unlock(); c.at = c.at.Add(d) }

func (c *clock) now() time.Time { c.Lock(); defer c.Unlock(); return c.at }

func withKept(t *testing.T) (s tester, c *clock, server *exec.Cmd) {
	t.Helper()
	s = withMessages(t, "2026-12-24", true, func(c *config.Config) { server = withReports(t, c); keepFiles(t, &c.Institutions[0]) })
	testSenders(s)
	if err := s.app.makeFilePlaces(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	c = &clock{}
	c.set(t, "2026-12-24T09:00:00Z") // noon in Addis Ababa
	s.app.reports.Now = c.now
	return s, c, server
}

// makes does the work of the background until nothing is due.
func (s tester) makes() {
	s.t.Helper()
	if err := s.app.reports.Work(ctx, s.in(), time.Now().Add(time.Minute)); err != nil {
		s.t.Fatal(err)
	}
}

// columnsOf writes some fields of each record, one line for each.
func columnsOf(list []any, fields ...string) string {
	var lines []string
	for _, x := range list {
		var line []string
		for _, f := range fields {
			if v := x.(object)[f]; v != nil {
				line = append(line, fmt.Sprint(v))
			}
		}
		lines = append(lines, strings.Join(line, " "))
	}
	return strings.Join(lines, "\n")
}

func (s tester) keptReports() string {
	s.t.Helper()
	return columnsOf(s.items("/kept-reports"), "report", "form", "state", "rows")
}

func (s tester) sent(path string) string {
	s.t.Helper()
	return columnsOf(s.items(path+"/sent"), "who", "state", "tries", "problem")
}

func TestReportsByTime(t *testing.T) {
	t.Parallel()
	s, now, server := withKept(t)
	bole, adama := s.office("Bole", "BL", "Branch", s.top()), s.office("Adama", "AD", "Branch", s.top())
	for office, amount := range map[string]string{bole: "250.50", adama: "1000.00"} {
		s.does("/ledger/entries", object{"office_id": office, "currency": "ETB", "date": "2026-12-24", "comment": "Rent",
			"debit": []object{part(s.account("54100"), amount)}, "credit": []object{part(s.account("10200"), amount)}}, "")
	}
	user := func(name, office, role string) (string, tester) {
		id, code := s.newUser(name, object{"office_id": office, "roles": []any{s.as(role)}})
		return id, s.begin(name, code)
	}
	managerID, manager := user("bole.manager", bole, "Branch manager")
	accountantID, accountant := user("hana.accountant", s.top(), "Accountant")
	tellerID, _ := user("sara.teller", bole, "Teller")
	managers := s.role("Branch manager")["id"]

	report := strings.TrimPrefix(s.report("Journal"), "/reports/")
	form := object{"version": 0, "report_id": report, "currency": "ETB", "every": "day", "at": "07:00", "form": "excel", "large": false,
		"people": []any{accountantID}, "roles": []any{managers}, "status": "active"}
	path := "/report-schedules/" + newID()
	for want, more := range map[string]object{
		"field_missing":    {"every": "week"},
		"person_no_report": {"people": []any{tellerID}},
		"person_no_office": {"people": []any{managerID}, "office_id": adama},
		"person_outside":   {"people": []any{newID()}},
		"role_no_report":   {"roles": []any{s.role("Teller")["id"]}},
		"not_found":        {"report_id": newID()},
	} {
		s.put(path, with(form, more), want)
	}
	s.put(path, with(form, object{"people": []any{}, "roles": []any{}}), "field_missing")
	s.put(path, with(form, object{"month_day": 3}), "field_missing")
	manager.ask("GET", "/report-schedules", nil, "not_allowed")

	request := s.waits("PUT", path, form)
	if got := s.say(request); !strings.Contains(got, "Every day at 07:00") || !strings.Contains(got, "hana accountant") || !strings.Contains(got, "Branch manager") || !strings.Contains(got, "The offices of each person") {
		t.Errorf("the second person reads: %s", got)
	}
	now.set(t, "2026-12-25T03:59:00Z")
	s.makes()
	if got := s.items("/report-schedules"); len(got) != 0 {
		t.Errorf("a sending without a second person: %v", got)
	}
	s.second.says(request, "approve", "", 200, "approved")
	if got := s.read(path); got["next_at"] != "2026-12-25T04:00:00Z" {
		t.Errorf("next: %v", got["next_at"])
	}
	s.makes()
	if got := s.sent(path); got != "" {
		t.Errorf("sent before its time: %s", got)
	}

	// The day before is still open, so it waits, and that is no try.
	now.add(2 * time.Minute)
	s.makes()
	waits := "bole manager waiting 0 the business day before is not closed yet"
	if got := s.sent(path); !strings.Contains(got, waits) {
		t.Errorf("the day is open: %s", got)
	}
	s.moveBusinessDate("2026-12-25")
	now.add(5 * time.Minute)
	s.makes()
	if got := s.read(path)["last"].(object); fmt.Sprint(got["ready"], got["open"], got["failed"], got["stopped"]) != "2 0 0 0" || got["due_at"] != "2026-12-25T04:00:00Z" {
		t.Errorf("the last sending: %v", got)
	}

	// Each one has only the own offices. The manager may not take files out, so it is there to read.
	if got := manager.keptReports(); got != "Journal screen ready 2" {
		t.Errorf("the manager has: %s", got)
	}
	if got := accountant.keptReports(); got != "Journal excel ready 4" {
		t.Errorf("the accountant has: %s", got)
	}
	if n := manager.notices(); !strings.HasPrefix(n, "Your report is ready") {
		t.Errorf("the manager hears: %s", n)
	}
	own := manager.items("/kept-reports")[0].(object)
	opened := manager.read("/kept-reports/" + own["id"].(string))
	if got := table(opened); !strings.Contains(got, "Bole") || strings.Contains(got, "Adama") {
		t.Errorf("the manager reads:\n%s", got)
	}
	if facts := fmt.Sprint(own["choices"]); !strings.Contains(facts, "2026-12-24") || strings.Contains(facts, "2026-12-25") || opened["made_by"] != "the system, for bole manager" {
		t.Errorf("the days: %s, made by %v", facts, opened["made_by"])
	}
	theirs := accountant.items("/kept-reports")[0].(object)
	file := "/kept-reports/" + theirs["id"].(string) + "/file"
	if code, content := accountant.file("GET", file, ""); code != 200 || !strings.HasPrefix(content, "PK") {
		t.Errorf("the file of the accountant: %d", code)
	}
	if name := theirs["file"]; name != fmt.Sprintf("Journal-RP-%v.xlsx", theirs["number"]) {
		t.Errorf("the name of the file: %v", name)
	}
	accountant.ask("GET", "/kept-reports/"+theirs["id"].(string), nil, "not_found") // a file is no page
	s.ask("GET", "/kept-reports/"+own["id"].(string), nil, "not_found")             // of somebody else
	made := columnsOf(s.items("/report-runs"), "report", "who", "what", "rows")
	for _, line := range []string{"Journal bole manager made 2", "Journal bole manager seen 2", "Journal hana accountant excel 4"} {
		if !strings.Contains(made, line) {
			t.Errorf("%q is not in the list:\n%s", line, made)
		}
	}

	// Once is enough, and a manager who moves loses the old branch.
	s.makes()
	if n := s.copy.db.Count(t, `SELECT count(*) FROM reports.kept`); n != 2 {
		t.Errorf("%d reports, expected 2", n)
	}
	s.put("/users/"+managerID, object{"version": 2, "username": "bole.manager", "first_name": "bole", "last_name": "manager", "email": "bole@binas.test",
		"office_id": adama, "needs_app": false, "starts_on": "2020-01-01", "status": "active"}, "")
	manager.ask("GET", "/kept-reports/"+own["id"].(string), nil, "report_not_yours")

	// Without the report program there are three tries, and then one alert.
	_ = server.Process.Signal(os.Interrupt)
	_ = server.Wait()
	s.moveBusinessDate("2026-12-26")
	now.set(t, "2026-12-26T04:00:00Z")
	for _, wait := range []time.Duration{0, 5 * time.Minute, 20 * time.Minute} {
		if got := s.second.notices(); strings.Contains(got, "A report was not sent") {
			t.Errorf("an alert before the third try: %s", got)
		}
		now.add(wait)
		s.makes()
	}
	if got := s.sent(path); strings.Count(got, "failed 3 the report program does not answer") != 2 {
		t.Errorf("after three tries: %s", got)
	}
	if got := s.second.notices(); strings.Count(got, "A report was not sent") != 1 {
		t.Errorf("the administrators hear: %s", got)
	}
	s.put(path, with(form, object{"version": 1, "status": "off"}), "")
	if got := s.read(path); got["next_at"] != nil {
		t.Errorf("switched off, but next at %v", got["next_at"])
	}
}

func TestKeptReports(t *testing.T) {
	t.Parallel()
	s, now, _ := withKept(t)
	define := func(name, query string, more object) string {
		id := newID()
		s.put("/report-definitions/"+id, with(object{"version": 0, "name": name, "description": "Sample", "area": "offices", "kind": "table", "on_home": false, "dates": "none",
			"by_currency": false, "by_account": false, "by_staff": false, "totals": []string{}, "query": query, "roles": []any{}, "status": "active"}, more), "")
		return "/reports/" + id
	}
	long := define("Long", `SELECT n AS "Number" FROM generate_series(1, 30000) AS n`, object{"totals": []string{"Number"}})
	nothing := object{"choices": object{}, "form": "csv"}

	// Too long for one person alone: the reason comes at once, without more tries.
	s.ask("POST", long+"/kept", nothing, "")
	s.makes()
	if got := s.items("/kept-reports")[0].(object); got["state"] != "failed" || !strings.Contains(fmt.Sprint(got["problem"]), "second person") || got["by_time"] != false {
		t.Errorf("a long one: %v", got)
	}
	if n := s.notices(); !strings.HasPrefix(n, "Your report could not be made") {
		t.Errorf("the person hears: %s", n)
	}
	request := s.waits("POST", long+"/large-file", nothing)
	s.makes()
	if n := s.copy.db.Count(t, `SELECT count(*) FROM reports.kept`); n != 1 {
		t.Error("a large file without a second person")
	}
	s.second.says(request, "approve", "", 200, "approved")
	s.makes()
	large := s.items("/kept-reports")[0].(object)
	code, content := s.file("GET", "/kept-reports/"+large["id"].(string)+"/file", "")
	if code != 200 || large["rows"] != number(30000) || !strings.Contains(content, "\n30000") || !strings.Contains(content, "450015000") {
		t.Errorf("the large file: %d, %v", code, large)
	}

	// A server that stopped in the middle is replaced, but not for ever.
	s.ask("POST", s.report("Open offices")+"/kept", object{"choices": object{}, "form": "csv"}, "")
	stops := func(tries int) string {
		s.copy.db.Exec(t, `UPDATE reports.kept SET state = 'running', tries = $1, next_at = $2 WHERE id = $3`, tries, now.now(), s.items("/kept-reports")[0].(object)["id"])
		s.makes()
		return fmt.Sprint(s.items("/kept-reports")[0].(object)["state"])
	}
	s.copy.db.Exec(t, `INSERT INTO reports.kept (due_at, next_at, report_id, user_id, choices, form, large) SELECT due_at, next_at, report_id, user_id, choices, form, large FROM reports.kept WHERE state = 'waiting'`)
	if got := stops(3); got != "failed" {
		t.Errorf("after three stops: %s", got)
	}

	// Numbers show their last four digits, but not for those who may read them.
	secret := define("Accounts", `SELECT '0001-01-000123-4' AS "Account"`, object{"hidden": []string{"Account"}})
	s.put("/report-definitions/"+newID(), object{"version": 0, "name": "Both", "description": "Sample", "area": "offices", "kind": "table", "on_home": false, "dates": "none",
		"by_currency": false, "by_account": false, "by_staff": false, "totals": []string{"A"}, "hidden": []string{"A"}, "query": "SELECT 1 AS \"A\"", "roles": []any{}, "status": "active"}, "hidden_total")
	_, first := s.newUser("bole.manager", object{"roles": []any{s.as("Branch manager")}})
	manager := s.begin("bole.manager", first)
	if got := table(manager.ask("POST", secret+"/run", object{"choices": object{}}, "")); got != "••••-••-•••123-4" {
		t.Errorf("hidden digits: %s", got)
	}
	if got := table(s.ask("POST", secret+"/run", object{"choices": object{}}, "")); got != "0001-01-000123-4" {
		t.Errorf("whole numbers: %s", got)
	}
	manager.ask("POST", secret+"/kept", nothing, "no_exports")
	for range 10 {
		manager.ask("POST", secret+"/kept", object{"choices": object{}, "form": "screen"}, "")
	}
	manager.ask("POST", secret+"/kept", object{"choices": object{}, "form": "screen"}, "reports_waiting")
	s.makes()
	mine := manager.items("/kept-reports?limit=1")[0].(object)
	if got := table(manager.read("/kept-reports/" + mine["id"].(string))); got != "••••-••-•••123-4" {
		t.Errorf("hidden digits of a kept one: %s", got)
	}

	// After its time only the line stays.
	files := `SELECT count(*) FROM files.file WHERE made`
	if n := s.copy.db.Count(t, files); n != 12 {
		t.Errorf("%d files, expected 12", n)
	}
	now.add(401 * 24 * time.Hour)
	if err := s.app.reports.Forget(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	if n := s.copy.db.Count(t, files); n != 0 {
		t.Errorf("%d files stay", n)
	}
	manager.ask("GET", "/kept-reports/"+mine["id"].(string), nil, "not_found")
	if got := manager.items("/kept-reports?limit=1")[0].(object)["state"]; got != "removed" {
		t.Errorf("after its time: %v", got)
	}
}
