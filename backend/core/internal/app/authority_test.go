package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/authority"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// reportID gives the ready report with a name.
func (s tester) reportID(name string) string { return strings.TrimPrefix(s.report(name), "/reports/") }

// birrOf gives the balance of some accounts of the ledger together.
func (s tester) birrOf(codes ...string) string {
	s.t.Helper()
	sum := decimal.Zero
	for _, c := range codes {
		if text := strings.TrimPrefix(s.balance(c), "ETB "); text != "" {
			sum = sum.Add(decimal.RequireFromString(text))
		}
	}
	return sum.StringFixed(2)
}

// The ratios equal the ledger, change from the portal with a second person, and
// people hear when one comes near its limit or passes it (15.10, A15.6).
func TestRatios(t *testing.T) {
	t.Parallel()
	x := withServed(t)
	_, _, loan, _ := x.borrows()
	rahel, dawit := x.staff("rahel.watch", "Compliance officer", nil), x.staff("dawit.watch", "Compliance officer", nil)
	rahel.second, dawit.second = &dawit, &rahel

	list := rahel.items("/authority/ratios")
	ids := map[string]string{}
	for _, r := range list {
		r := r.(object)
		ids[r["content"].(object)["name"].(string)] = r["id"].(string)
		if r["last"] != nil {
			t.Errorf("a figure before the first day end: %v", r)
		}
	}
	cash, late, large := ids["Cash and bank to savings"], ids["Loans more than 90 days late"], ids["Largest client to own capital"]
	if len(ids) != 4 || cash == "" || late == "" || large == "" {
		t.Fatalf("the samples: %v", ids)
	}
	figure := func(from []any, id string) object {
		t.Helper()
		for _, f := range from {
			if f := f.(object); f["ratio_id"] == id {
				return f
			}
		}
		t.Fatalf("no figure of %s in %v", id, from)
		return nil
	}
	is := rahel.items("/authority/ratios/now")
	f := figure(is, cash)
	x.expect("cash and savings are those of the ledger", words(f["top"], f["bottom"], f["state"], f["day"]), x.birrOf("10100", "10110", "10200")+" "+x.birrOf("21100", "21200")+" fine 2026-12-24")
	f = figure(is, large)
	x.expect("the largest client", words(f["top"], f["percent"], f["state"]), "40000.00 2.00 fine")
	f = figure(is, late)
	x.expect("late loans", words(f["top"], f["bottom"], f["percent"], f["state"]), "0.00 80000.00 0.00 fine")
	x.expect("loans in the ledger", x.birrOf("12100"), "80000.00")

	// The limit changes with a second person.
	account := func(code string, more object) object {
		return with(object{"source": "account", "account_id": x.account(code)}, more)
	}
	form := object{"version": 0, "name": "Cash at the vault", "active": true, "at_least": true, "limit": "10", "warning": "12.5", "top": []any{account("10100", nil)}, "bottom": []any{account("20000", nil)}, "basis": "The board"}
	id := newID()
	path := "/authority/ratios/" + id
	rahel.put(path, with(form, object{"warning": "9"}), "warning_side")
	rahel.put(path, with(form, object{"name": "cash AND bank to savings"}), "name_used")
	rahel.put(path, with(form, object{"top": []any{object{"source": "account"}}}), "account_unknown")
	rahel.put(path, with(form, object{"top": []any{object{"source": "late_loans"}}}), "field_missing")
	rahel.put(path, with(form, object{"top": []any{object{"source": "ratio", "ratio_id": cash}}}), "source_wrong")
	alone := rahel.alone()
	asked := alone.waits("PUT", path, form)
	alone.says(asked, "approve", "", 409, "own_request")
	dawit.says(asked, "approve", "", 200, "approved")
	x.abel.ask("GET", "/authority/ratios", nil, "not_allowed")

	// A header counts everything below it, risk weights and minus count too.
	half := with(form, object{"version": 1, "top": []any{account("10100", object{"percent": 50}), account("10110", object{"minus": true})}, "bottom": []any{account("10000", nil)}})
	rahel.put(path, half, "")
	f = figure(rahel.items("/authority/ratios/now"), id)
	want := decimal.RequireFromString(x.birrOf("10100")).Div(decimal.NewFromInt(2)).Sub(decimal.RequireFromString(x.birrOf("10110")))
	all := rahel.read("/ledger/statement?kind=balance&currency=ETB&until=2026-12-24")
	x.expect("weights and minus", fmt.Sprint(f["top"]), want.StringFixed(2))
	if text := fmt.Sprint(all); !strings.Contains(text, fmt.Sprint(f["bottom"])) {
		t.Errorf("all assets are %v, the balance sheet says %s", f["bottom"], text)
	}

	// Every day end keeps them. Rahel hears it once when one gets worse.
	keep := func() {
		t.Helper()
		if err := pgx.BeginFunc(ctx, x.in().Pool, func(tx pgx.Tx) error { return authority.KeepRatios(ctx, tx, change.Record{}) }); err != nil {
			t.Fatal(err)
		}
	}
	keep()
	keep() // a step of a day end that runs again
	x.copy.db.Exec(t, `UPDATE organisation.business_date SET date = '2026-12-25'`)
	kept := figure([]any{rahel.items("/authority/ratios/" + cash + "/days")[0]}, cash)
	x.expect("the kept day", words(kept["day"], kept["state"], kept["limit"], len(rahel.items("/authority/ratios/"+cash+"/days"))), "2026-12-24 fine 20.00 1")
	remind := func() {
		t.Helper()
		if err := x.app.lookAtAuthority(ctx, x.in()); err != nil {
			t.Fatal(err)
		}
	}
	remind()
	heard := func() string {
		t.Helper()
		return fmt.Sprintf("%d near, %d past", strings.Count(rahel.notices(), "A ratio is close to its limit"), strings.Count(rahel.notices(), "A ratio is past its limit"))
	}
	before := heard()
	x.copy.db.Exec(t, `UPDATE loans.account SET past = 100, owed = greatest(owed, 100), late_days = 91 WHERE id = '`+loan+`'`)
	f = figure(rahel.items("/authority/ratios/now"), late)
	x.expect("half of the loans are late", words(f["top"], f["percent"], f["state"]), "40000.00 50.00 broken")
	x.entry(x.bole, "2026-12-25", "31100", "10200", "1100000", "")
	f = figure(rahel.items("/authority/ratios/now"), large)
	x.expect("less capital", words(f["percent"], f["state"]), "4.44 warning")
	numbers := rahel.read("/authority/numbers")
	x.expect("the numbers are those of the last day", words(numbers["broken"], numbers["warnings"]), "1 0")
	x.expect("before the day end", before, "0 near, 1 past")
	keep()
	remind()
	remind()
	x.expect("told once", heard(), "1 near, 2 past")
	numbers = rahel.read("/authority/numbers")
	x.expect("the numbers of now", words(numbers["broken"], numbers["warnings"]), "2 1")
	if _, err := x.copy.db.App.Exec(ctx, `UPDATE authority.ratio_day SET percent = 1`); err == nil {
		t.Error("a kept figure can be changed")
	}
}

func TestAuthorityReports(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true, func(c *config.Config) { withReports(t, c) })
	testSenders(s)
	bole := s.office("Bole", "BL", "Branch", s.top())
	s.entry(bole, "2026-12-10", "54100", "10200", "100.00", "")
	s.entry(bole, "2026-12-11", "10200", "31100", "5000.00", "")
	rahel, dawit := s.staff("rahel.watch", "Compliance officer", nil), s.staff("dawit.watch", "Compliance officer", nil)
	rahel.second, dawit.second = &dawit, &rahel

	// The list with the last days.
	open := func() string {
		t.Helper()
		var out []string
		for _, r := range rahel.items("/authority/reports") {
			r := r.(object)
			out = append(out, words(r["form"].(object)["name"], r["until"], r["due_on"], r["state"], r["late"]))
		}
		return strings.Join(out, "; ")
	}
	s.expect("what is due", open(), "Balance sheet of the month 2026-12-31 2027-01-15 open false; Capital and liquidity 2026-12-31 2027-01-15 open false; Income statement of the quarter 2027-01-07 2027-02-06 open false")
	find := func(form string) (id, path string) {
		t.Helper()
		for _, r := range rahel.items("/authority/reports") {
			if r := r.(object); r["form"].(object)["name"] == form {
				return r["form"].(object)["id"].(string), "/authority/reports/" + r["id"].(string)
			}
		}
		t.Fatal("no report of " + form)
		return "", ""
	}
	form, sheet := find("Balance sheet of the month")
	_, lines := find("Capital and liquidity")
	version := func(path string) any { t.Helper(); return rahel.read(path)["report"].(object)["version"] }
	makes := func(who tester, path string, answer bool, reason, expected string) {
		t.Helper()
		body := object{"version": version(path), "answers": []bool{answer}}
		if reason != "" {
			body["reason"] = reason
		}
		who.does(path+"/versions", body, expected)
	}
	approves := func(who tester, path string, number int, expected string) {
		t.Helper()
		who.does(fmt.Sprintf("%s/versions/%d/approval", path, number), object{"version": version(path)}, expected)
	}
	receipt := func(path string, number int, on, text, expected string) {
		t.Helper()
		rahel.does(fmt.Sprintf("%s/versions/%d/receipt", path, number), object{"version": version(path), "sent_on": on, "receipt": text}, expected)
	}
	checks := func(path string) string {
		t.Helper()
		return columnsOf(rahel.read(path)["versions"].([]any)[0].(object)["checks"].([]any), "kind", "ok")
	}

	// As long as a check says no, nobody can approve it (A15.7).
	rahel.does(sheet+"/versions", object{"version": 1, "answers": []bool{}}, "answers_missing")
	makes(rahel, sheet, true, "", "")
	s.expect("before the period is over", checks(sheet), "period_over false\nbooks_closed false\nquestion true")
	approves(rahel, sheet, 1, "check_says_no")
	s.nights("2027-01-04")
	if n := len(rahel.items("/authority/ratios/" + rahel.items("/authority/ratios")[0].(object)["id"].(string) + "/days")); n == 0 {
		t.Error("the day end kept no ratios")
	}
	s.does("/ledger/closings", closes(s.top(), "2026-12-31", true), "")
	makes(rahel, sheet, false, "", "")
	approves(rahel, sheet, 2, "check_says_no")
	makes(rahel, sheet, true, "", "")
	s.expect("now", checks(sheet), "period_over true\nbooks_closed true\nquestion true")

	// The maker cannot approve, and nobody asks with the work of somebody else.
	approves(dawit, sheet, 3, "not_your_version")
	receipt(sheet, 3, "2027-01-04", "NBE-1", "not_approved")
	alone := rahel.alone()
	asked := alone.waits("POST", sheet+"/versions/3/approval", object{"version": version(sheet)})
	alone.says(asked, "approve", "", 409, "own_request")
	dawit.says(asked, "approve", "", 200, "approved")
	approves(rahel, sheet, 3, "version_done")
	approves(rahel, sheet, 9, "not_found")

	// Reminders before the last day, on it, and every day after it.
	remind := func(on string) (n int) {
		t.Helper()
		at, err := day.Parse(on)
		if err != nil {
			t.Fatal(err)
		}
		s.app.authority.Clock = func(context.Context, database.Querier) (day.Date, string, error) { return at, "", nil }
		if err := pgx.BeginFunc(ctx, s.in().Pool, func(tx pgx.Tx) error {
			keys, err := s.in().Keys(ctx)
			if err != nil {
				return err
			}
			return s.app.authority.Remind(ctx, tx, keys)
		}); err != nil {
			t.Fatal(err)
		}
		return strings.Count(rahel.notices(), "A report is")
	}
	for _, x := range []struct {
		on   string
		more int
	}{{"2027-01-09", 0}, {"2027-01-10", 2}, {"2027-01-10", 0}, {"2027-01-11", 2}} {
		before := strings.Count(rahel.notices(), "A report is")
		if got := remind(x.on) - before; got != x.more {
			t.Errorf("%s: %d messages, not %d", x.on, got, x.more)
		}
	}
	receipt(sheet, 3, "2026-12-31", "NBE-1", "date_wrong")
	receipt(sheet, 3, "2027-01-04", "NBE-1", "")
	before := strings.Count(rahel.notices(), "A report is late")
	remind("2027-01-16")
	remind("2027-01-17")
	if got := strings.Count(rahel.notices(), "A report is late") - before; got != 2 {
		t.Errorf("%d messages about the one that is late", got)
	}

	// A correction is a new version. Both stay, with receipt and names (A15.8).
	_, first := rahel.file("GET", sheet+"/versions/3/file", "")
	makes(rahel, sheet, true, "", "field_missing")
	makes(rahel, sheet, true, "A wrong account", "")
	if r := rahel.read(sheet)["report"].(object); words(r["state"], r["correcting"], r["versions"]) != "sent true 4" {
		t.Errorf("while it is corrected: %v", r)
	}
	approves(rahel, sheet, 4, "")
	receipt(sheet, 4, "2027-01-04", "NBE-2", "")
	full := rahel.read(sheet)
	s.expect("every version", columnsOf(full["versions"].([]any), "number", "state", "made_by", "approved_by", "receipt"),
		"4 sent rahel watch dawit watch NBE-2\n3 sent rahel watch dawit watch NBE-1\n2 replaced rahel watch\n1 replaced rahel watch")
	if _, again := rahel.file("GET", sheet+"/versions/3/file", ""); again != first || !strings.HasPrefix(first, "PK") {
		t.Error("the first file changed")
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE authority.version SET receipt = 'x' WHERE state = 'sent'`); err == nil {
		t.Error("a receipt can be changed")
	}
	rahel.ask("GET", sheet+"/versions/9/file", nil, "not_found")
	if got := rahel.sees("/authority/reports?list=sent&form="+form, "state"); got != "sent" {
		t.Errorf("sent: %s", got)
	}

	// Lines of the own: the figures are those of the ledger, and two must be equal.
	makes(rahel, lines, true, "", "")
	s.expect("the lines", checks(lines), "period_over true\nbooks_closed true\nlines_equal true\nquestion true")
	_, text := rahel.file("GET", lines+"/versions/1/file", "")
	for _, want := range []string{"All assets,4900.00", "Own capital,4900.00", "Until,2026-12-31"} {
		if !strings.Contains(text, want) {
			t.Errorf("the file does not say %s: %s", want, text)
		}
	}

	// A new report, with a ratio in it.
	ratio := rahel.items("/authority/ratios")[0].(object)["id"].(string)
	form = newID()
	weekly := object{"version": 0, "name": "Weekly ratio", "goes_to": "National Bank", "active": true, "every": "week", "days": 2, "remind_days": 1, "first_on": "2026-12-21", "file": "csv", "closed": false,
		"lines": []any{object{"text": "The ratio", "parts": []any{object{"source": "ratio", "ratio_id": ratio}}}}, "equal": []any{}, "questions": []any{}, "basis": "The board"}
	put := func(more object, expected string) {
		t.Helper()
		rahel.put("/authority/forms/"+form, with(weekly, more), expected)
	}
	put(object{"report_id": s.reportID("Balance sheet")}, "report_or_lines")
	put(object{"lines": []any{}, "report_id": s.reportID("General ledger")}, "report_not_fit")
	put(object{"lines": []any{object{"text": "x", "parts": []any{object{"source": "loans"}}}}}, "source_wrong")
	put(object{"equal": []any{object{"first": 1, "second": 2}}}, "line_unknown")
	put(object{"name": "capital AND liquidity"}, "name_used")
	put(nil, "")
	s.expect("one for each week", rahel.sees("/authority/reports?form="+form, "until"), "2026-12-27, 2027-01-03, 2027-01-10")
	put(object{"version": 1, "days": 1}, "")
	s.expect("the last days move", rahel.sees("/authority/reports?form="+form, "due_on"), "2026-12-28, 2027-01-04, 2027-01-11")
	if n := rahel.read("/authority/numbers"); words(n["open"], n["late"], n["sent"]) != "3 1 1" {
		t.Errorf("the numbers: %v", n)
	}
	week := "/authority/reports/" + rahel.items("/authority/reports?form=" + form)[0].(object)["id"].(string)
	rahel.does(week+"/versions", object{"version": version(week), "answers": []bool{}}, "ratio_not_kept")
	forms := rahel.items("/authority/forms")
	if len(forms) != 4 {
		t.Errorf("the forms: %v", forms)
	}
}
