package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/imports"
)

func (s tester) file(method, path, content string) (int, string) {
	s.t.Helper()
	r := httptest.NewRequest(method, "http://"+s.copy.config.Hosts[0]+"/v1"+path, strings.NewReader(content))
	r.Header.Set("X-Forwarded-For", "10.0.0.7")
	r.Header.Set("Content-Type", "application/octet-stream")
	for name, value := range s.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	if err := fitsAgreement(method, path, w.Code, w.Header(), w.Body.Bytes()); err != nil {
		s.t.Errorf("%s %s: %d does not fit the agreement: %v", method, path, w.Code, err)
	}
	return w.Code, w.Body.String()
}

// uploads sends a file and waits for the trial.
func (s tester) uploads(kind, name, content, expected string) object {
	s.t.Helper()
	code, body := s.file("POST", "/import-kinds/"+kind+"/files?name="+url.QueryEscape(name), content)
	var a object
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		s.t.Fatal(code, body)
	}
	if got, _ := a["code"].(string); got != expected || (expected == "") != (code == 200) {
		s.t.Fatalf("%s: %d %v, expected %q", name, code, a, expected)
	}
	if expected != "" {
		return a
	}
	return s.untilState(a["id"].(string), "tried")
}

// untilState does the background work of a server.
func (s tester) untilState(id, state string) object {
	s.t.Helper()
	var f object
	if err := s.app.imports.Work(ctx, s.in()); err != nil {
		s.t.Log(err)
	}
	s.until("the file is "+state, func() bool {
		f = s.read("/imports/" + id)
		return f["file"].(object)["state"] == state
	})
	return f
}

func counts(f object) string {
	o := f["file"].(object)
	return fmt.Sprint(o["rows"], " rows, ", o["records"], " records, ", o["good"], " good, ", o["wrong"], " wrong, ", o["added"], " added")
}

func wrongs(f object) string {
	var list []string
	for _, w := range f["wrong"].([]any) {
		w := w.(object)
		list = append(list, fmt.Sprint(w["row"], " ", w["column"], ": ", w["reason"]))
	}
	return strings.Join(list, "\n")
}

func sums(f object) string {
	var list []string
	for _, x := range f["file"].(object)["sums"].([]any) {
		x := x.(object)
		list = append(list, fmt.Sprint(x["name"], " ", x["old"], " ", x["file"], " ", x["loaded"]))
	}
	return strings.Join(list, ", ")
}

func (s tester) expect(what, got, want string) {
	s.t.Helper()
	if got != want {
		s.t.Errorf("%s:\n%s\nwant\n%s", what, got, want)
	}
}

func old(pairs ...string) object {
	list := []object{}
	for n := 0; n < len(pairs); n += 2 {
		list = append(list, object{"name": pairs[n], "value": pairs[n+1]})
	}
	return object{"old": list}
}

func idOf(f object) string { return f["file"].(object)["id"].(string) }

func TestImportOfRecords(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	const offices = "Code,Name,Level,Belongs to,Opened on,City,Region\n" +
		"D-EA,East district,District,HO,2020-01-01,,x\n" +
		"ADM,Adama,Branch,D-EA,2020-01-01,Adama,x\n" + // needs the row above
		"\n" +
		"BSH,Bishoftu,branch,D-EA,2020-13-01,,x\n" +
		"MJO,Mojo,Branch,D-XX,2020-01-01,,x\n" +
		"MJ2,Mojo two,Branch,MJO,2020-01-01,,x\n" +
		"adm,Adama again,Branch,D-EA,2020-01-01,,x\n"
	top := s.read("/offices/" + s.top())["external_id"].(string)
	content := strings.ReplaceAll(offices, "HO", top)
	f := s.uploads("offices", `C:\old\offices.csv`, content, "")
	s.expect("trial", counts(f), "6 rows, 6 records, 2 good, 4 wrong, 0 added")
	s.expect("wrong rows", wrongs(f), "5 Opened on: write the day as 2026-12-24\n6 Belongs to: there is no office with the code D-XX\n"+
		"7 Belongs to: there is no office with the code MJO\n8 Code: the same is in row 3")
	if o := f["file"].(object); o["name"] != "offices.csv" || fmt.Sprint(o["ignored"]) != "[Region]" {
		t.Errorf("file: %v", o)
	}
	if got := s.items("/offices?search=adama"); len(got) != 0 {
		t.Errorf("the trial added %v", got)
	}

	// Nothing is added before the second person said yes.
	load := "/imports/" + idOf(f) + "/load"
	s.does(load, old(), "field_missing")
	s.does(load, old("Records", "x"), "number_wrong")
	s.does("/imports/"+idOf(f)+"/booking", old("Records", "6"), "field_wrong")
	request := s.waits("POST", load, old("Records", "6"))
	if w := s.read("/imports/" + idOf(f))["file"].(object); w["state"] != "tried" || w["waits"] == nil {
		t.Errorf("while it waits: %v", w)
	}
	if shown := fmt.Sprint(s.second.read("/requests/" + request)["lines"]); !strings.Contains(shown, "Records: file 6, old system 6") {
		t.Errorf("the checker reads %s", shown)
	}
	s.second.says(request, "approve", "", 200, "approved")
	f = s.untilState(idOf(f), "done")
	s.expect("done", counts(f), "6 rows, 6 records, 2 good, 4 wrong, 2 added")
	s.expect("sums", sums(f), "Records 6 6 2")
	s.expect("below the district", names(s.items("/offices?below="+s.items("/offices?search=east")[0].(object)["id"].(string))), "Adama, East district")
	adama := s.items("/offices?search=adama")[0].(object)["id"].(string)
	var code int
	if err := s.copy.db.App.QueryRow(ctx, `SELECT count(*) FROM numbers.office_code WHERE office_id = $1`, adama).Scan(&code); err != nil || code != 1 {
		t.Errorf("Adama has %d number codes: %v", code, err)
	}

	// The result file has every row; the wrong ones can go in again.
	status, result := s.file("GET", "/imports/"+idOf(f)+"/result", "")
	if status != 200 || !strings.Contains(result, "3,ADM,Adama,Branch,D-EA,2020-01-01,,,Adama,,,,Added,,") || !strings.Contains(result, "BSH") {
		t.Errorf("result: %d %s", status, result)
	}
	if _, result := s.file("GET", "/imports/"+idOf(f)+"/result?only_wrong=true", ""); strings.Count(result, "\n") != 5 || strings.Contains(result, "3,ADM") {
		t.Errorf("only the wrong rows: %s", result)
	}
	s.does(load, old("Records", "6"), "import_state")

	// The same file once more: its good rows are there already.
	f = s.uploads("offices", "again.csv", content, "")
	s.expect("again", counts(f), "6 rows, 6 records, 0 good, 6 wrong, 0 added")
	s.does("/imports/"+idOf(f)+"/load", old("Records", "6"), "import_nothing")

	f = s.uploads("employees", "staff.csv", "Code;First name;Last name;Office;Loan officer;Mobile;First day\n"+
		"E-1;Sara;Bekele;adm;Yes;0911223344;2021-05-01\nE-2;Dawit;Alemu;ADM;;12;2021-05-01\nE-3;=1+1;Alemu;ADM;maybe;;2021-05-01\n", "")
	s.expect("staff", counts(f), "3 rows, 3 records, 1 good, 2 wrong, 0 added")
	s.does("/imports/"+idOf(f)+"/load", old("Records", "3"), "")
	s.untilState(idOf(f), "done")
	if got := s.items("/employees?search=sara"); len(got) != 1 || got[0].(object)["first_name"] != "Sara" {
		t.Errorf("staff: %v", got)
	}
	if _, result := s.file("GET", "/imports/"+idOf(f)+"/result", ""); !strings.Contains(result, "'=1+1") {
		t.Errorf("a formula goes out: %s", result)
	}

	f = s.uploads("chart_of_accounts", "chart.csv", "Code,Name,Kind,Header,Belongs to,Entries by hand\n54000,Office,expense,yes,50000,\n54010,Paper,expense,,54000,debit\n54020,Pens,income,,54000,\n", "")
	s.expect("chart", counts(f), "3 rows, 3 records, 2 good, 1 wrong, 0 added")
	s.does("/imports/"+idOf(f)+"/load", old("Records", "3"), "")
	s.untilState(idOf(f), "done")
	s.account("54010")

	// Products come in as drafts, and ledger accounts by their codes.
	f = s.uploads("charge", "charges.csv", "Name,Applies to,Loan when,Type,Amount,Currency\nOld fee,Loan,At disbursal,Flat,25,ETB\nOdd fee,Bank,At disbursal,Flat,25,ETB\nOld fee two,Loan,At disbursal,Flat,-1,ETB\n", "")
	s.expect("charges", counts(f)+"\n"+wrongs(f), "3 rows, 3 records, 1 good, 2 wrong, 0 added\n3 Applies to: write one of: Loan, Savings, Client, Shares\n4 Amount: from 0 to 999999999999999")
	s.does("/imports/"+idOf(f)+"/load", old("Records", "3"), "")
	s.untilState(idOf(f), "done")

	// Files that are none.
	for _, bad := range []struct{ kind, content, expected string }{
		{"offices", "", "file_unreadable"}, {"offices", "Code,Name,Level,Belongs to,Opened on\n", "file_empty"}, {"offices", "Code,Name\nA,B\n", "column_missing"}, {"employees", "Code,code\nA,B\n", "column_twice"},
		{"clients", "Code\n", "not_found"}, {"offices", "PK\x03\x04rubbish", "file_unreadable"},
	} {
		s.uploads(bad.kind, "bad.csv", bad.content, bad.expected)
	}
	for _, form := range []string{"csv", "excel"} {
		for _, k := range s.items("/import-kinds") {
			if a := s.read("/import-kinds/" + k.(object)["kind"].(string) + "/template?form=" + form); a["content"] == "" {
				t.Errorf("template: %v", a)
			}
		}
	}
}

func TestImportOfBalances(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("East", "D-EA", "District", s.top())
	s.office("Adama", "ADM", "Branch", east)
	s.office("Mojo", "MJO", "Branch", east)
	const content = "Office,Date,Currency,Account,Debit,Credit\n" +
		"ADM,2026-12-23,ETB,10200,\"1,000.50\",\n" +
		"MJO,2026-12-23,ETB,10200,70.00,\n" +
		"ADM,2026-12-23,ETB,30000,,1000.50\n" +
		"MJO,2026-12-23,ETB,30000,,71.00\n"
	chart := map[string]string{}
	for _, a := range s.items("/ledger/accounts") {
		a := a.(object)
		if a["header"] == false {
			chart[a["kind"].(string)] = a["code"].(string)
		}
	}
	first := strings.ReplaceAll(content, "30000", chart["equity"])
	f := s.uploads("opening_balances", "balances.csv", first, "")
	s.expect("trial", counts(f), "4 rows, 2 records, 2 good, 2 wrong, 0 added")
	s.expect("wrong", wrongs(f), "3 : debit and credit are not equal\n5 : row 3 of the same record is wrong")
	s.expect("sums", sums(f), "Records <nil> 2 <nil>, Credit ETB <nil> 1071.5 <nil>, Debit ETB <nil> 1070.5 <nil>")
	path := "/imports/" + idOf(f) + "/booking"
	s.does("/imports/"+idOf(f)+"/load", old("Records", "2", "Debit ETB", "1", "Credit ETB", "1"), "field_wrong")

	// Two uploads of the same file: only one is booked.
	twin := s.uploads("opening_balances", "copy.csv", first, "")
	request := s.waits("POST", path, old("Records", "2", "Debit ETB", "1071.50", "Credit ETB", "1071.50"))
	if r := s.second.read("/requests/" + request)["request"].(object); r["money"] != true {
		t.Errorf("request: %v", r)
	}
	s.second.says(request, "approve", "", 200, "approved")
	f = s.untilState(idOf(f), "done")
	s.expect("compared", sums(f), "Records 2 2 1, Credit ETB 1071.5 1071.5 1000.5, Debit ETB 1071.5 1070.5 1000.5")
	s.does("/imports/"+idOf(twin)+"/booking", old("Records", "2", "Debit ETB", "1", "Credit ETB", "1"), "file_twice")
	s.expect("bank", s.balance("10200"), "ETB 1000.50")
	s.booksFit()

	// The corrected row alone.
	second := strings.Replace(first, "71.00", "70.00", 1)
	f = s.uploads("opening_balances", "corrected.csv", second, "")
	s.expect("corrected", counts(f), "4 rows, 2 records, 2 good, 2 wrong, 0 added")
	s.does("/imports/"+idOf(f)+"/booking", old("Records", "2", "Debit ETB", "1", "Credit ETB", "1"), "")
	s.untilState(idOf(f), "done")
	s.expect("bank", s.balance("10200"), "ETB 1070.50")

	entry := "Entry,Office,Date,Currency,Account,Debit,Credit,Comment\n1,ADM,2026-12-20,ETB,54100,5,,Rent\n1,ADM,2026-12-20,ETB,10200,,5,\n2,ADM,2026-10-01,ETB,54100,5,,Rent\n2,ADM,2026-10-01,ETB,10200,,5,\n" +
		"3,ADM,2026-12-20,ETB,99999,5,,Rent\n3,ADM,2026-12-20,ETB,10200,,5,\n4,ADM,2026-12-20,ETB,54100,5,5,Rent\n4,ADM,2026-12-19,ETB,10200,,5,\n"
	f = s.uploads("journal_entries", "entries.csv", entry, "")
	s.expect("entries", counts(f), "8 rows, 4 records, 2 good, 6 wrong, 0 added")
	s.does("/imports/"+idOf(f)+"/booking", old("Records", "4", "Debit ETB", "20", "Credit ETB", "25"), "")
	s.untilState(idOf(f), "done")
	s.expect("rent", s.balance("54100"), "ETB 5.00")
	s.booksFit()
}

// A server that stops in the middle goes on where it was, and adds nothing twice.
func TestImportGoesOn(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	var b strings.Builder
	b.WriteString("Code,First name,Last name,Office,First day\n")
	top := s.read("/offices/" + s.top())["external_id"].(string)
	const many = 600
	for n := range many {
		fmt.Fprintf(&b, "E-%d,Sara,Bekele,%s,2021-05-01\n", n, top)
	}
	f := s.uploads("employees", "many.csv", b.String(), "")
	s.expect("trial", counts(f), "600 rows, 600 records, 600 good, 0 wrong, 0 added")
	s.copy.db.Exec(t, `CREATE FUNCTION imports.stop() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF NEW.added > 100 THEN RAISE EXCEPTION 'the server falls' USING ERRCODE = '58000'; END IF; RETURN NEW; END $$`)
	s.copy.db.Exec(t, `CREATE TRIGGER stop BEFORE UPDATE ON imports.file FOR EACH ROW EXECUTE FUNCTION imports.stop()`)
	s.does("/imports/"+idOf(f)+"/load", old("Records", "600"), "")
	if err := s.app.imports.Work(ctx, s.in()); err == nil {
		t.Error("the trouble is not told")
	}
	if s.read("/imports/" + idOf(f))["file"].(object)["error"] == nil {
		t.Error("the file does not say that there was trouble")
	}
	var staff, added int
	if err := s.copy.db.App.QueryRow(ctx, `SELECT (SELECT count(*) FROM organisation.employee), (SELECT added FROM imports.file)`).Scan(&staff, &added); err != nil || staff != added || added == 0 || added > 100 {
		t.Errorf("%d members of staff and %d rows added: %v", staff, added, err)
	}
	s.copy.db.Exec(t, `DROP TRIGGER stop ON imports.file`)
	if err := s.app.imports.Work(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	f = s.untilState(idOf(f), "done")
	s.expect("done", counts(f)+", "+sums(f), "600 rows, 600 records, 600 good, 0 wrong, 600 added, Records 600 600 600")

	// Old rows go, and what became of them stays.
	s.copy.db.Exec(t, `ALTER TABLE imports.file DISABLE TRIGGER stays_done`)
	s.copy.db.Exec(t, `UPDATE imports.file SET uploaded_at = uploaded_at - interval '91 days'`)
	s.copy.db.Exec(t, `ALTER TABLE imports.file ENABLE TRIGGER stays_done`)
	if err := pgx.BeginFunc(ctx, s.copy.db.App, func(tx pgx.Tx) error { return imports.Forget(ctx, tx) }); err != nil {
		t.Fatal(err)
	}
	if code, body := s.file("GET", "/imports/"+idOf(f)+"/result", ""); code != 409 || !strings.Contains(body, "rows_gone") {
		t.Errorf("after 90 days: %d %s", code, body)
	}
}

func TestWhoMayImport(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)

	// A large file that leaves is told to the others, a small one is not.
	rules := s.read("/security-settings")
	s.put("/security-settings", object{"version": rules["version"], "rules": with(rules["rules"].(object), object{"export_told_rows": 10})}, "")
	for _, rows := range []int{10, 11} {
		f := s.uploads("employees", fmt.Sprintf("staff %d.csv", rows), "Code,First name,Last name,Office,First day\n"+strings.Repeat("E-1,Sara,Bekele,X,2021-05-01\n", rows), "")
		if code, _ := s.file("GET", "/imports/"+idOf(f)+"/result", ""); code != 200 {
			t.Errorf("result: %d", code)
		}
		if rows == 10 && strings.Contains(s.second.notices(), "A large file left the system") {
			t.Error("a small file is told")
		}
	}
	s.until("the other administrator is told", func() bool { return strings.Contains(s.second.notices(), "A large file left the system") })
	if strings.Contains(s.notices(), "A large file left the system") {
		t.Error("who took the file is told")
	}
	for role, may := range map[string]string{"Accountant": "chart_of_accounts journal_entries opening_balances", "Back office": "offices employees", "Teller": ""} {
		name := strings.ToLower(strings.ReplaceAll(role, " ", "")) + ".one"
		_, code := s.newUser(name, object{"roles": []any{s.as(role)}})
		b := s.begin(name, code)
		if may == "" {
			if code, _ := b.sendOnly("GET", "/import-kinds", nil, uuid.Nil); code != 403 {
				t.Errorf("%s sees the import: %d", role, code)
			}
			continue
		}
		for _, k := range b.items("/import-kinds") {
			k := k.(object)
			if want := strings.Contains(" "+may+" ", " "+k["kind"].(string)+" "); want && k["may"] != true {
				t.Errorf("%s may not import %s", role, k["kind"])
			}
		}
		if role == "Accountant" {
			if code, body := b.file("POST", "/import-kinds/offices/files?name=a.csv", "x"); code != 403 {
				t.Errorf("an accountant imports offices: %d %s", code, body)
			}
		}
	}
}
