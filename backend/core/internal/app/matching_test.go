package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/core/internal/jobs"
)

// ofBank books one amount on the account of the bank, below zero when it went out.
func (s tester) ofBank(office, date, amount, reference string) {
	s.t.Helper()
	debit, credit := "10200", "54100"
	if a, out := strings.CutPrefix(amount, "-"); out {
		debit, credit, amount = credit, debit, a
	}
	in := object{"office_id": office, "currency": "ETB", "date": date, "comment": "Booked in " + office[:4], "debit": []object{part(s.account(debit), amount)}, "credit": []object{part(s.account(credit), amount)}}
	if reference != "" {
		in["reference"] = reference
	}
	s.does("/ledger/entries", in, "")
}

// statementLines loads a statement and gives the keys of the lines by their number.
func (s tester) statementLines(source, name string, records, in, out string, lines ...string) map[string]string {
	s.t.Helper()
	f := s.uploads("bank_statement", name, "Account,Line,Date,Money in,Money out,Balance,Reference,Description\n"+strings.Join(lines, "\n")+"\n", "")
	if fmt.Sprint(f["file"].(object)["wrong"]) != "0" {
		s.t.Fatal(wrongs(f))
	}
	s.does("/imports/"+idOf(f)+"/load", old("Records", records, "Money in", in, "Money out", out), "")
	f = s.untilState(idOf(f), "done")
	s.expect("loaded", sums(f), fmt.Sprintf("Records %s %s %s, Money in %s %s %s, Money out %s %s %s", records, records, records, in, in, in, out, out, out))
	return s.openLines(source, "statement")
}

func (s tester) openLines(source, side string) map[string]string {
	s.t.Helper()
	list := map[string]string{}
	for _, l := range s.items("/matching/lines?limit=100&source=" + source + "&side=" + side) {
		l := l.(object)
		name := fmt.Sprint(l["number"])
		if side == "books" {
			name = fmt.Sprint(l["direction"], " ", l["amount"], " ", l["date"])
		}
		list[name] = l["id"].(string)
	}
	return list
}

func TestMatching(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	east := s.office("District East", "DE", "District", s.top())
	bole, far := s.office("Bole", "BL", "Branch", east), s.office("Arada", "AR", "Branch", s.top())
	tigist, sara := s.employee("Tigist", east), s.employee("Sara", far)
	bank := newID()
	form := object{"version": 0, "name": "Awash Bank", "kind": "bank", "account_id": s.account("10200"), "office_id": east, "below": true, "currency": "ETB", "starts_on": "2026-12-20", "owner_id": tigist, "days": 5, "status": "active"}
	for expected, change := range map[string]object{"other_office": {"owner_id": sara}, "account_unknown": {"account_id": newID()}, "statement_account_kind": {"account_id": s.account("54100")}, "account_header": {"account_id": s.account("10000")},
		"currency_not_active": {"currency": "XXX"}, "not_found": {"owner_id": newID()}} {
		s.put("/matching/sources/"+bank, with(form, change), expected)
	}
	s.put("/matching/sources/"+bank, form, "")
	s.put("/matching/sources/"+newID(), form, "statement_account_twice")
	s.put("/matching/sources/"+newID(), with(form, object{"office_id": far, "owner_id": sara}), "name_used")
	s.put("/matching/sources/"+newID(), with(form, object{"office_id": bole, "below": false, "name": "Twice"}), "statement_account_twice")
	s.put("/matching/sources/"+bank, with(form, object{"version": 1, "starts_on": "2026-12-01"}), "statement_account_fixed")
	s.put("/matching/sources/"+bank, with(form, object{"version": 7}), "changed_meanwhile")

	s.ofBank(bole, "2026-12-20", "1000.00", "TT 100-1")
	s.ofBank(east, "2026-12-21", "-200.00", "")
	s.ofBank(bole, "2026-12-22", "75.00", "")
	s.ofBank(bole, "2026-12-22", "75.00", "")
	s.ofBank(bole, "2026-12-22", "60.00", "X1")
	s.ofBank(east, "2026-12-23", "40.00", "X2")
	s.ofBank(far, "2026-12-22", "999.00", "")

	wrong := s.uploads("bank_statement", "wrong.csv", "Account,Line,Date,Money in,Money out,Reference\nNo Bank,1,2026-12-22,5,,\nAwash Bank,2,2026-12-22,5,5,\nAwash Bank,3,2026-12-25,5,,\nAwash Bank,4,2026-12-19,,5,\nAwash Bank,5,2026-12-22,5.001,,\nAwash Bank,6,2026-12-22,,,\n", "")
	s.expect("wrong", wrongs(wrong), "2 Account: there is no open account with the name No Bank\n3 Money in: write one amount above zero, as money in or as money out\n4 Date: the day is not after the business date\n"+
		"5 Date: statements of this account begin on 2026-12-20\n6 Money in: this currency has fewer decimals\n7 Money in: write one amount above zero, as money in or as money out")

	lines := s.statementLines(bank, "december.csv", "6", "1475", "215",
		"Awash Bank,A1,2026-12-22,\"1,000.00\",,1000.00,tt1001,Transfer", "awash bank,A2,2026-12-21,,200.00,800.00,,Cash taken", "Awash Bank,A3,2026-12-22,75.00,,875.00,,Paid in",
		"Awash Bank,A4,2026-12-23,300.00,,1175.00,Z9,Who knows", "Awash Bank,A5,2026-12-23,,15.00,1160.00,,Fee", "Awash Bank,A6,2026-12-24,100.00,,1260.00,,Two together")
	run := "/matching/sources/" + bank + "/run"
	if got := s.alone().does(run, nil, ""); fmt.Sprint(got) != "map[collected:6 matched:2]" {
		t.Errorf("run: %v", got)
	}
	if got := s.alone().does(run, nil, ""); fmt.Sprint(got) != "map[collected:0 matched:0]" {
		t.Errorf("second run: %v", got)
	}
	// 75.00 is in the books twice, so a person decides.
	books := s.openLines(bank, "books")
	if left := s.openLines(bank, "statement"); len(left) != 4 || left["A1"] != "" || left["A2"] != "" || len(books) != 3 {
		t.Errorf("open: %v %v", left, books)
	}
	full := s.read("/matching/sources/" + bank)
	s.expect("balances", fmt.Sprint(full["until"], " ", full["statement"], " ", full["books"], " ", full["open_statement"], " ", full["open_books"], " ", full["unexplained"]), "2026-12-24 1260.00 1050.00 460.00 250.00 0.00")
	third := s.read("/matching/lines/" + lines["A3"])
	if got := third["proposals"].([]any); len(got) != 2 || third["line"].(object)["owner"].(object)["id"] != tigist || third["line"].(object)["due_on"] != "2026-12-29" {
		t.Errorf("A3: %v", third)
	}

	// By hand, with a second person.
	match := object{"source_id": bank, "lines": []string{lines["A6"], books["in 60.00 2026-12-22"], books["in 40.00 2026-12-23"]}, "comment": "Paid in together"}
	s.does("/matching/matches", with(match, object{"lines": []string{lines["A6"], books["in 60.00 2026-12-22"]}}), "match_sums")
	s.does("/matching/matches", with(match, object{"lines": []string{lines["A6"], newID()}}), "not_found")
	s.does("/matching/matches", with(match, object{"lines": []string{lines["A6"], lines["A6"]}}), "field_wrong")
	request := s.waits("POST", "/matching/matches", match)
	if shown := fmt.Sprint(s.second.read("/requests/" + request)["lines"]); !strings.Contains(shown, "A6, 100") || !strings.Contains(shown, "Awash Bank") {
		t.Errorf("request: %s", shown)
	}
	s.second.says(request, "approve", "", 200, "approved")
	s.does("/matching/matches", match, "matched_already")
	done := s.items("/matching/lines?state=matched&side=statement&source=" + bank)
	if len(done) != 3 || done[0].(object)["id"] != lines["A6"] {
		t.Fatalf("matched: %v", done)
	}
	id := done[0].(object)["match_id"].(string)
	if m := s.read("/matching/matches/" + id); m["automatic"] != false || m["comment"] != "Paid in together" || len(m["lines"].([]any)) != 3 || strings.Count(m["by"].(string), "-") > 3 {
		t.Errorf("match: %v", m)
	}
	auto := s.read("/matching/lines/" + lines["A1"])["line"].(object)["match_id"].(string)
	if m := s.read("/matching/matches/" + auto); m["automatic"] != true {
		t.Errorf("match: %v", m)
	}
	undo := object{"comment": "Another client"}
	s.does("/matching/matches/"+auto+"/undo", undo, "")
	s.does("/matching/matches/"+auto+"/undo", undo, "match_undone")
	s.does("/matching/matches/"+newID()+"/undo", undo, "not_found")
	if got := s.alone().does(run, nil, ""); fmt.Sprint(got) != "map[collected:0 matched:0]" {
		t.Errorf("what a person undid stays open: %v", got)
	}

	// The books take over what only the bank knows.
	fee := object{"version": 1, "account_id": s.account("54100"), "comment": "Fee of the bank"}
	s.does("/matching/lines/"+lines["A5"]+"/book", with(fee, object{"account_id": s.account("12100")}), "account_not_manual")
	s.does("/matching/lines/"+lines["A5"]+"/book", with(fee, object{"version": 3}), "changed_meanwhile")
	s.does("/matching/lines/"+books["in 75.00 2026-12-22"]+"/book", fee, "only_statement")
	s.does("/matching/lines/"+lines["A5"]+"/book", fee, "")
	s.does("/matching/lines/"+lines["A5"]+"/book", fee, "matched_already")
	s.does("/matching/lines/"+lines["A4"]+"/book", object{"version": 1, "comment": "Nobody knows the sender"}, "")
	if aside := s.items("/ledger/suspense")[0].(object); aside["amount"] != "300.00" || aside["owner"].(object)["id"] != tigist || aside["due_on"] != "2026-12-29" || aside["received_on"] != "2026-12-23" || aside["reference"] != "Z9" {
		t.Errorf("suspense: %v", aside)
	}
	s.booksFit()

	// Every open line has an owner and a last day (A4.9).
	change := object{"version": 1, "owner_id": tigist, "due_on": "2026-12-26"}
	s.put("/matching/lines/"+lines["A3"], with(change, object{"due_on": "2026-12-23"}), "due_past")
	s.put("/matching/lines/"+lines["A3"], with(change, object{"owner_id": sara}), "other_office")
	s.put("/matching/lines/"+lines["A3"], change, "")
	s.put("/matching/lines/"+lines["A3"], change, "changed_meanwhile")
	s.put("/matching/lines/"+lines["A5"], change, "matched_already")
	s.put("/matching/lines/"+newID(), change, "not_found")
	s.moveBusinessDate("2026-12-28")
	late := s.items("/matching/lines?state=late&side=statement&source=" + bank)
	if len(late) != 1 || late[0].(object)["late"] != true || fmt.Sprint(late[0].(object)["days"]) != "6" {
		t.Errorf("late: %v", late)
	}
	if x := s.items("/matching/sources")[0].(object); fmt.Sprint(x["open_statement"], x["open_books"], x["late"], x["oldest"]) != "2 3 1 8" || x["last_statement"] != "2026-12-24" {
		t.Errorf("source: %v", x)
	}
	for query, want := range map[string]int{"&search=paid": 1, "&search=75": 1, "&search=nothing": 0, "&owner=" + tigist: 2, "&owner=" + sara: 0, "&limit=1": 1} {
		if got := len(s.items("/matching/lines?side=statement&source=" + bank + query)); got != want {
			t.Errorf("%q: %d, expected %d", query, got, want)
		}
	}
	for _, state := range []string{"open", "matched"} {
		path := "/matching/lines?limit=1&side=statement&source=" + bank + "&state=" + state
		page := s.read(path)
		if got := s.items(path + "&cursor=" + page["next"].(string)); len(got) != 1 || got[0].(object)["id"] == page["items"].([]any)[0].(object)["id"] {
			t.Errorf("second page of %s: %v", state, got)
		}
	}
	// The same line does not come twice.
	twice := s.uploads("bank_statement", "again.csv", "Account,Line,Date,Money in\nAwash Bank,A1,2026-12-22,5\n", "")
	s.expect("twice", wrongs(twice), "2 Line: this line of the statement is here already")

	s.put("/matching/sources/"+bank, with(form, object{"version": 1, "status": "closed"}), "")
	s.does(run, nil, "statement_account_closed")
	for _, path := range []string{"/matching/sources/", "/matching/lines/", "/matching/matches/"} {
		if code, a := s.send("GET", path+newID(), nil, uuid.Nil); code != 404 {
			t.Errorf("%s: %d %v", path, code, a)
		}
	}
}

// TestMatchingAtNight: the day end matches by itself, and many lines take no
// longer than a day end can wait.
func TestMatchingAtNight(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	bank := newID()
	s.put("/matching/sources/"+bank, object{"version": 0, "name": "Telebirr", "kind": "mobile_money", "account_id": s.account("10200"), "office_id": s.top(), "below": true, "currency": "ETB", "starts_on": "2026-12-20",
		"owner_id": s.employee("Tigist", s.top()), "days": 3, "status": "active"}, "")
	const lines = 200
	var file []string
	for n := range lines {
		file = append(file, fmt.Sprintf("Telebirr,%d,2026-12-24,5.00,,,REF-%d,", n, n))
	}
	// Two entries have its reference, so the one without any does not count.
	file = append(file, "Telebirr,DUP,2026-12-24,7.00,,,DUP,")
	for _, reference := range []string{"DUP", "dup", ""} {
		s.ofBank(s.top(), "2026-12-24", "7.00", reference)
	}
	s.statementLines(bank, "telebirr.csv", "201", "1007", "0", file...)
	for n := range lines / 10 {
		s.ofBank(s.top(), "2026-12-24", "5.00", fmt.Sprintf("ref %d", n))
	}
	began := time.Now()
	s.app.jobs = books{tester: s}.engine("2026-12-24T21:31:00Z", jobs.Step{})
	if err := s.app.jobs.Work(ctx, s.in().Pool); err != nil {
		t.Fatal(err)
	}
	t.Log(time.Since(began))
	if x := s.items("/matching/sources")[0].(object); fmt.Sprint(x["open_statement"], x["open_books"]) != "181 3" {
		t.Errorf("after the day end: %v", x)
	}
}
