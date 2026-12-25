package app

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/testvault"
)

// buildReports builds the report program once for all tests.
var buildReports = sync.OnceValues(func() (string, error) {
	folder, err := os.MkdirTemp("", "binas-report-")
	if err != nil {
		return "", err
	}
	file := filepath.Join(folder, "report")
	if out, err := exec.Command("go", "build", "-o", file, "../../../report/cmd/report").CombinedOutput(); err != nil {
		return "", fmt.Errorf("%w: %s", err, out)
	}
	return file, nil
})

// withReports starts the real report program next to the core. Like on a
// server, its login is in the group binas_report and nothing else.
func withReports(t testing.TB, c *config.Config) *exec.Cmd {
	t.Helper()
	program, err := buildReports()
	if err != nil {
		t.Fatal(err)
	}
	i := c.Institutions[0]
	access := testvault.For(t, "report", i.Code, i.Database.Name).Config
	i.Hosts, i.Database.VaultRole = nil, "report-"+i.Code+"-app"
	file := filepath.Join(t.TempDir(), "institutions.json")
	if err := os.WriteFile(file, jsonOf(t, []config.Institution{i}), 0o600); err != nil {
		t.Fatal(err)
	}
	health, door := free(t), free(t)
	server := exec.Command(program, "serve")
	server.Env = append(os.Environ(), "BINAS_ENVIRONMENT=test", "BINAS_INSTITUTIONS="+file, "BINAS_LISTEN="+health, "BINAS_INSIDE_LISTEN="+door,
		"BINAS_VAULT_ADDRESS="+access.Address, "BINAS_VAULT_ROLE_FILE="+access.RoleFile, "BINAS_VAULT_SECRET_FILE="+access.SecretFile, "BINAS_DRAIN=0s")
	var log strings.Builder
	server.Stdout, server.Stderr = &log, &log
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if server.ProcessState != nil {
			return
		}
		_ = server.Process.Signal(os.Interrupt)
		if err := server.Wait(); err != nil || t.Failed() {
			t.Logf("report program: %v\n%s", err, log.String())
		}
	})
	c.Report = "http://" + door
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if w, err := http.Get("http://" + health + "/v1/health/ready"); err == nil {
			w.Body.Close()
			if w.StatusCode == 200 {
				return server
			}
		}
		if time.Now().After(end) {
			t.Fatalf("the report program does not get ready:\n%s", log.String())
		}
	}
}

func (s tester) report(name string) string {
	s.t.Helper()
	for _, r := range s.items("/reports") {
		if r := r.(object); r["name"] == name {
			return "/reports/" + r["id"].(string)
		}
	}
	s.t.Fatalf("no report %s", name)
	return ""
}

func (s tester) run(name string, choices object) object {
	s.t.Helper()
	return s.ask("POST", s.report(name)+"/run", object{"choices": choices}, "")
}

// table writes a result as lines, with the totals as the last one.
func table(result object) string {
	var lines []string
	line := func(row []any) {
		var cells []string
		for _, c := range row {
			if c == nil {
				c = "-"
			}
			cells = append(cells, c.(string))
		}
		lines = append(lines, strings.Join(cells, " | "))
	}
	for _, r := range result["rows"].([]any) {
		line(r.([]any))
	}
	if totals, ok := result["totals"].([]any); ok {
		line(totals)
	}
	return strings.Join(lines, "\n")
}

func (s tester) expects(name string, choices object, want string) {
	s.t.Helper()
	if got := table(s.run(name, choices)); got != want {
		s.t.Errorf("%s %v:\n%s\nwant\n%s", name, choices, got, want)
	}
}

func TestReports(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true, func(c *config.Config) { withReports(t, c) })
	testSenders(s)
	east := s.office("District East", "DE", "District", s.top())
	bole, adama := s.office("Bole", "BL", "Branch", east), s.office("Adama", "AD", "Branch", s.top())
	book := func(office, date, comment, debit, credit, amount string) {
		s.does("/ledger/entries", object{"office_id": office, "currency": "ETB", "date": date, "comment": comment,
			"debit": []object{part(s.account(debit), amount)}, "credit": []object{part(s.account(credit), amount)}}, "")
	}
	book(bole, "2026-12-10", "Rent", "54100", "10200", "100.00")
	book(bole, "2026-12-23", "Rent again", "54100", "10200", "250.50")
	book(adama, "2026-12-23", "Rent in Adama", "54100", "10200", "1000.00")
	name := func(code string) string {
		return s.read("/ledger/accounts/" + s.account(code))["account"].(object)["name"].(string)
	}
	rent, bank := "54100 | "+name("54100"), "10200 | "+name("10200")

	period := object{"from": "2026-12-20", "to": "2026-12-24", "currency": "ETB"}
	s.expects("Trial balance", period, bank+" | -100.00 | 0.00 | 1250.50 | 0.00 | 1350.50\n"+rent+" | 100.00 | 1250.50 | 0.00 | 1350.50 | 0.00\n"+
		"- | - | 0.00 | 1250.50 | 1250.50 | 1350.50 | 1350.50")
	s.expects("Trial balance", with(period, object{"office_id": east}), bank+" | -100.00 | 0.00 | 250.50 | 0.00 | 350.50\n"+rent+" | 100.00 | 250.50 | 0.00 | 350.50 | 0.00\n"+
		"- | - | 0.00 | 250.50 | 250.50 | 350.50 | 350.50")
	s.expects("Balance sheet", object{"day": "2026-12-22", "currency": "ETB"}, "Assets | "+bank+" | -100.00 | -\nEquity | - | Result that is not closed yet | - | -100.00\n- | - | - | -100.00 | -100.00")
	s.expects("Income statement", period, rent+" | - | 1250.50 | -1250.50\n- | - | 0.00 | 1250.50 | -1250.50")
	entry := func(comment string) string {
		return fmt.Sprint(s.copy.db.Count(t, `SELECT number FROM ledger.entry WHERE comment = $1`, comment))
	}
	s.expects("General ledger", with(period, object{"account_id": s.account("10200"), "office_id": bole}),
		"2026-12-20 | - | - | At the start | - | - | -100.00\n2026-12-23 | "+entry("Rent again")+" | Bole | Rent again | - | 250.50 | -350.50\n- | - | - | - | 0.00 | 250.50 | -")
	if got := s.run("Journal", period); got["count"].(any) == nil || fmt.Sprint(got["count"]) != "4" || got["open_day"] != true {
		t.Errorf("journal: %v", got)
	}
	if got := s.run("Balance sheet", object{"day": "2026-12-22", "currency": "ETB"}); got["open_day"] != false || got["made_by"] != "abel desta" {
		t.Errorf("a day that is over: %v", got)
	}
	s.expects("Open offices", object{}, "4")
	if got := table(s.run("Offices and staff", object{})); !strings.Contains(got, "District East | Bole | Branch") {
		t.Errorf("offices and staff:\n%s", got)
	}

	// What is missing or wrong.
	s.ask("POST", s.report("Trial balance")+"/run", object{"choices": object{"from": "2026-12-20", "to": "2026-12-24"}}, "field_missing")
	s.ask("POST", s.report("Trial balance")+"/run", object{"choices": with(period, object{"to": "2026-12-01"})}, "date_order")
	s.ask("POST", "/reports/"+newID()+"/run", object{"choices": object{}}, "not_found")

	// A branch manager sees only the own branch, whatever is asked.
	_, code := s.newUser("bole.manager", object{"office_id": bole, "roles": []any{s.as("Branch manager", object{"office_id": bole})}})
	manager := s.begin("bole.manager", code)
	manager.expects("Income statement", period, rent+" | - | 250.50 | -250.50\n- | - | 0.00 | 250.50 | -250.50")
	manager.expects("Open offices", object{}, "1")
	manager.ask("POST", manager.report("Income statement")+"/run", object{"choices": with(period, object{"office_id": adama})}, "outside_office")
	manager.ask("POST", manager.report("Income statement")+"/file", object{"choices": period, "form": "excel"}, "no_exports")
	manager.ask("POST", manager.report("Income statement")+"/run", object{"choices": period, "print": true}, "no_exports")
	manager.refused("/report-definitions", "not_allowed")
	manager.refused("/report-runs", "not_allowed")

	// A letter about one member of staff, but not of another office.
	person := newID()
	s.put("/employees/"+person, object{"version": 0, "office_id": adama, "first_name": "Sara", "last_name": "Bekele", "loan_officer": false, "joined_on": "2025-02-03", "status": "active"}, "")
	if got := s.run("Employment letter", object{"staff_id": person}); table(got) != "Sara | Bekele | Adama | 2025-02-03" || !strings.Contains(got["letter"].(string), "{First name}") {
		t.Errorf("the letter: %v", got)
	}
	manager.ask("POST", manager.report("Employment letter")+"/run", object{"choices": object{"staff_id": person}}, "employee_unknown")
	s.ask("POST", "/report-tries", object{"name": "", "kind": "letter", "totals": []string{}, "query": "SELECT 1 AS a", "letter": "{a} {b}", "choices": object{}}, "letter_field")

	// Files hold their number and their maker.
	file := s.ask("POST", s.report("Trial balance")+"/file", object{"choices": period, "form": "csv"}, "")
	text, _ := base64.StdEncoding.DecodeString(file["content"].(string))
	for _, part := range []string{"Number,RP-" + fmt.Sprint(file["number"]), "Made by,abel desta", "From,2026-12-20", "Office,All offices", "1350.50", "Open,"} {
		if !strings.Contains(string(text), part) {
			t.Errorf("the file has no %q:\n%s", part, text)
		}
	}
	file = s.ask("POST", s.report("Trial balance")+"/file", object{"choices": period, "form": "excel"}, "")
	if file["name"] != "Trial-balance-RP-"+fmt.Sprint(file["number"])+".xlsx" {
		t.Errorf("the name of the file: %v", file["name"])
	}
	excel, _ := base64.StdEncoding.DecodeString(file["content"].(string))
	z, err := zip.NewReader(bytes.NewReader(excel), int64(len(excel)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := z.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	if sheet, _ := io.ReadAll(r); !strings.Contains(string(sheet), "<v>1350.50</v>") {
		t.Errorf("the sheet: %s", sheet)
	}

	// Everything that was opened is written down.
	runs := s.items("/report-runs?search=trial&what=excel")
	if len(runs) != 1 || runs[0].(object)["who"] != "abel desta" || fmt.Sprint(runs[0].(object)["rows"]) != "2" {
		t.Errorf("the list of what was made: %v", runs)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'look' AND action = 'reports.report.view' AND record_type = 'reports.run'`); n < 10 {
		t.Errorf("the audit trail has %d reports", n)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM reports.run WHERE ended_at IS NULL`); n != 0 {
		t.Errorf("%d reports have no end", n)
	}
	if _, err := s.copy.db.Owner.Exec(ctx, `UPDATE reports.run SET problem = 'x'`); err == nil {
		t.Error("a finished report was changed")
	}
}

func TestNewReports(t *testing.T) {
	t.Parallel()
	var server *exec.Cmd
	s := withMessages(t, "2026-12-24", true, func(c *config.Config) { server = withReports(t, c) })
	testSenders(s)
	bole := s.office("Bole", "BL", "Branch", s.top())
	adama := s.office("Adama", "AD", "Branch", s.top())

	names := ""
	for _, v := range s.items("/report-sources") {
		names += v.(object)["name"].(string) + " "
	}
	if names != "report.access_users report.accounts_accounts report.accounts_charges report.accounts_days report.accounts_movements report.accounts_out report.accounts_standing report.accounts_stops report.accounts_terms "+
		"report.cash_counts report.cash_lines report.cash_turns report.clients_clients report.clients_extra_fields report.clients_groups report.clients_numbers report.clients_social report.collections_sheets report.complaints_complaints report.counter_cheques report.counter_payments report.counter_readings report.deaths_deaths report.groups_meetings report.groups_members "+
		"report.ledger_accounts report.ledger_client_money report.ledger_days report.ledger_lines report.limits_above report.limits_stopped report.loans_loans report.loans_movements report.organisation_business_date report.organisation_offices report.organisation_staff report.possible_debts "+
		"report.products_extra_fields report.products_items report.provisions_loans report.provisions_sums report.recovery_late report.recovery_promises report.remittances report.shares_accounts report.shares_dividends report.surveys_taken " {
		t.Errorf("the sources: %s", names)
	}

	try := func(query, expected string) object {
		t.Helper()
		return s.ask("POST", "/report-tries", object{"name": "", "kind": "table", "totals": []string{}, "query": query, "choices": object{"day": "2026-12-24"}}, expected)
	}
	good := `SELECT office AS "Office", opened_on AS "Opened" FROM report.organisation_offices WHERE opened_on <= :day ORDER BY 1`
	if got := try(good, ""); fmt.Sprint(got["count"]) != "3" {
		t.Errorf("a try: %v", got)
	}
	for _, bad := range []string{
		"SELECT * FROM platform.audit_line", "SELECT * FROM access.user_account", "SELECT * FROM organisation.employee", "SELECT * FROM reports.run", "SELECT program FROM platform.request",
		"DELETE FROM report.organisation_offices", "SELECT nothing FROM report.organisation_offices", "SELECT set_config('binas.report_key', 'x', true)", "SELECT 1/0", "SELECT ARRAY[1]",
		"SELECT 1 WHERE :currency = 'ETB'",
	} {
		try(bad, "query_wrong")
	}
	if got := try("SELECT n FROM generate_series(1, 30000) AS n", ""); got["more"] != true || len(got["rows"].([]any)) != 100 {
		t.Errorf("a long one: %v rows, more %v", len(got["rows"].([]any)), got["more"])
	}

	// The login itself holds, also without the check of the words.
	u := s.copy.config.Database
	s.copy.db.Exec(t, `CREATE ROLE `+s.copy.db.Name+`_reader LOGIN PASSWORD 'x' IN ROLE binas_report`)
	t.Cleanup(func() { s.copy.db.Exec(t, `DROP ROLE `+s.copy.db.Name+`_reader`) })
	reader, err := pgx.Connect(ctx, fmt.Sprintf("postgres://%s_reader:x@%s:%d/%s", s.copy.db.Name, u.Host, u.Port, u.Name))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close(ctx)
	for _, sql := range []string{"SELECT * FROM reports.run", "SELECT * FROM organisation.office", "SELECT * FROM ledger.line", "SELECT * FROM platform.audit_line", "SELECT * FROM products.extra",
		"DELETE FROM report.organisation_offices", "CREATE TABLE public.x (a text)", "SELECT ledger.count_totals()"} {
		if _, err := reader.Exec(ctx, sql); err == nil {
			t.Errorf("the login of the reports may do: %s", sql)
		}
	}
	// Without the key of a run, and with a wrong or an old one, there is nothing to see.
	offices := func(key string) (n int) {
		t.Helper()
		if _, err := reader.Exec(ctx, `SELECT set_config('binas.report_key', $1, false)`, key); err != nil {
			t.Fatal(err)
		}
		if err := reader.QueryRow(ctx, `SELECT count(*) FROM report.organisation_offices`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	open := uuid.NewString()
	s.copy.db.Exec(t, `INSERT INTO reports.run (key, name, user_id, user_office_id, what, offices, choices) VALUES ($1, 'x', uuidv7(), uuidv7(), 'tried', $2, '[]')`, open, []string{bole})
	old := uuid.NewString()
	s.copy.db.Exec(t, `INSERT INTO reports.run (key, name, user_id, user_office_id, what, choices, started_at) VALUES ($1, 'x', uuidv7(), uuidv7(), 'tried', '[]', now() - interval '6 minutes')`, old)
	for key, want := range map[string]int{"": 0, uuid.NewString(): 0, open: 1, old: 0} {
		if got := offices(key); got != want {
			t.Errorf("key %q shows %d offices, expected %d", key, got, want)
		}
	}

	// A new report waits for a second person; then only its role sees it.
	manager := s.role("Branch manager")["id"]
	form := object{"version": 0, "name": "Opened offices", "description": "When each office opened", "area": "offices", "kind": "table", "on_home": true, "dates": "day",
		"by_currency": false, "by_account": false, "by_staff": false, "totals": []string{}, "query": good, "roles": []any{manager}, "status": "active"}
	id := newID()
	path := "/report-definitions/" + id
	s.put(path, with(form, object{"dates": "none"}), "choice_missing")
	s.put(path, with(form, object{"by_currency": true}), "choice_unused")
	s.put(path, with(form, object{"name": "trial BALANCE"}), "name_used")
	s.put(path, with(form, object{"roles": []any{newID()}}), "role_unknown")
	request := s.waits("PUT", path, form)
	if a := s.read("/report-definitions"); strings.Contains(fmt.Sprint(a), "Opened offices") {
		t.Error("a report is there before the second person said yes")
	}
	s.second.says(request, "approve", "", 200, "approved")
	s.ask("POST", "/reports/"+id+"/run", object{"choices": object{"day": "2026-12-24"}}, "not_found") // the administrator has another role
	_, code := s.newUser("both.offices", object{"office_id": bole, "roles": []any{s.as("Branch manager", object{"office_id": bole}), s.as("Accountant")}})
	both := s.begin("both.offices", code)
	// The accountant sees all offices, but this report comes with the other role.
	if got := table(both.run("Opened offices", object{"day": "2026-12-24"})); !strings.HasPrefix(got, "Bole | ") || strings.Contains(got, "\n") {
		t.Errorf("one report through one role:\n%s", got)
	}
	both.ask("POST", "/reports/"+id+"/run", object{"choices": object{"day": "2026-12-24", "office_id": adama}}, "outside_office")
	both.ask("POST", "/reports/"+id+"/file", object{"choices": object{"day": "2026-12-24"}, "form": "csv"}, "no_exports")

	s.put(path, with(form, object{"version": 1, "status": "off", "roles": []any{}}), "")
	s.ask("POST", "/reports/"+id+"/run", object{"choices": object{"day": "2026-12-24"}}, "not_found")
	if got := s.read(path)["versions"].([]any); len(got) != 2 {
		t.Errorf("%d versions", len(got))
	}

	// Without the report program everything else goes on.
	_ = server.Process.Signal(os.Interrupt)
	_ = server.Wait()
	s.ask("POST", s.report("Open offices")+"/run", object{"choices": object{}}, "reports_away")
	s.read("/offices")
}
