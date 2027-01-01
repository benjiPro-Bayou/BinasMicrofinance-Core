package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func uid(n int) string { return fmt.Sprintf("0190a000-0000-7000-8000-%012d", n) }

func (s *scene) answers(path, text string) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.says[path] = text
}

func (s *scene) asks(method, path, body string) map[string]any {
	s.Helper()
	status, text := s.ask(method, path, "session-1", body)
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil || status != 200 {
		s.Fatalf("%s %s: %d %s", method, path, status, text)
	}
	return out
}

func account(n int, kind, state, currency string) string {
	return fmt.Sprintf(`{"id":"%s","kind":"%s","number":"%d","product":"P","currency":"%s","balance":"1","free":"1","state":"%s","opened_on":"2026-01-01"}`, uid(n), kind, n, currency, state)
}

func (s *scene) owns(list ...string) {
	s.answers("/accounts", `{"today":"2027-01-04","items":[`+strings.Join(list, ",")+`]}`)
}

func (s *scene) cards() string {
	s.Helper()
	got := s.asks("GET", "/cards", "")
	var out []string
	for _, x := range got["items"].([]any) {
		c := x.(map[string]any)
		out = append(out, strings.TrimSpace(fmt.Sprintln(c["account"].(map[string]any)["number"], c["name"], c["color"], c["hidden"], c["pays"], c["may_pay"])))
	}
	return fmt.Sprint(strings.Join(out, ", "), " default ", got["default_id"], " lost ", got["lost"])
}

// A26.1, A26.2, A26.4 and A26.8. The core never hears of any of it (A26.14).
func TestCards(t *testing.T) {
	s := newScene(t)
	s.owns(account(1, "savings", "active", "ETB"), account(2, "loan", "active", "ETB"), account(3, "savings", "active", "USD"), account(4, "deposit", "active", "ETB"), account(5, "savings", "active", "ETB"))
	s.expect("at the start", s.cards(), "1 <nil> <nil> false true true, 3 <nil> <nil> false true false, 4 <nil> <nil> false true false, 5 <nil> <nil> false true true default <nil> lost false")
	form := func(chosen int, rest string) string {
		return `{"default_id":"` + uid(chosen) + `","items":[{"account_id":"` + uid(5) + `","name":" Secret house ","color":"gold","hidden":true,"pays":true},{"account_id":"` + uid(1) + `","hidden":false,"pays":false}` + rest + `]}`
	}
	for _, no := range []int{1, 2, 3, 4} {
		s.expect(fmt.Sprint("the default ", no), s.problem("PUT", "/cards", "session-1", form(no, "")), "422 card_cannot_pay")
	}
	s.expect("twice", s.problem("PUT", "/cards", "session-1", form(5, `,{"account_id":"`+uid(1)+`","hidden":false,"pays":false}`)), "422 card_twice")
	s.expect("a loan", s.problem("PUT", "/cards", "session-1", form(5, `,{"account_id":"`+uid(2)+`","hidden":false,"pays":false}`)), "422 card_unknown")
	s.asks("PUT", "/cards", form(5, ""))
	s.expect("arranged", s.cards(), "5 Secret house gold true true true, 1 <nil> <nil> false false true, 3 <nil> <nil> false true false, 4 <nil> <nil> false true false default "+uid(5)+" lost false")
	var plain int
	if err := s.in.Pool.QueryRow(t.Context(), `SELECT count(*) FROM cards.card WHERE position('house'::bytea IN name) > 0`).Scan(&plain); err != nil || plain != 0 {
		t.Errorf("the name can be read in the database: %d %v", plain, err)
	}

	// Blocked, closed, or with a second owner, for which the core does not give it any more.
	s.owns(account(1, "savings", "active", "ETB"), account(5, "savings", "dormant", "ETB"))
	s.expect("it stopped", s.cards(), "5 Secret house gold true true false, 1 <nil> <nil> false false true default <nil> lost true")
	s.owns(account(1, "savings", "active", "ETB"), account(5, "savings", "active", "ETB"))
	s.expect("it does not come back by itself", s.cards(), "5 Secret house gold true true true, 1 <nil> <nil> false false true default <nil> lost true")
	s.asks("PUT", "/cards", `{"items":[{"account_id":"`+uid(1)+`","hidden":false,"pays":true}]}`)
	s.expect("ask me each time", s.cards(), "1 <nil> <nil> false true true, 5 <nil> <nil> false true true default <nil> lost false")
	s.lock.Lock()
	defer s.lock.Unlock()
	if text, _ := json.Marshal(s.asked); strings.Contains(string(text), "Secret") || strings.Contains(string(text), "gold") {
		t.Errorf("the core hears of the cards: %s", text)
	}
}

func payment(n int, kind, state, currency, total, back string) string {
	return fmt.Sprintf(`{"id":"%s","kind":"%s","state":"%s","number":"P-%d","at":"2027-01-04T08:00:00Z","date":"2027-01-04","account_id":"%s","account_number":"17","name":"Water","to":"7","place_id":"%s","currency":"%s","amount":"%s","fee":"0.25","total":"%s","returned":"%s","wants_code":true,"code":"1111 2222","their_reference":"W-77"}`,
		uid(n), kind, state, n, one, other, currency, total, total, back)
}

func (s *scene) paid(list ...string) {
	s.answers("/pay/month", `{"today":"2027-01-04","items":[`+strings.Join(list, ",")+`]}`)
}

// spent gives the categories with something in them.
func (s *scene) spent(month string) string {
	s.Helper()
	got := s.asks("GET", "/budgets"+month, "")
	out := []string{fmt.Sprint(got["month"])}
	for _, x := range got["items"].([]any) {
		if b := x.(map[string]any); b["spent"] != "0.00" || b["limit"] != nil {
			out = append(out, fmt.Sprint(b["category"], " ", b["spent"], " of ", b["limit"], " at ", b["level"]))
		}
	}
	return strings.Join(out, ", ")
}

// told waits until the core was told so many times, and a moment longer for one too many.
func (s *scene) told(want int) {
	s.Helper()
	many := func() int {
		s.lock.Lock()
		defer s.lock.Unlock()
		return s.many["/budget"]
	}
	for until := time.Now().Add(5 * time.Second); many() < want && time.Now().Before(until); {
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
	if got := many(); got != want {
		s.Errorf("the core was told %d times, want %d", got, want)
	}
}

// A26.9 to A26.11, A26.13 and A26.14.
func TestBudgets(t *testing.T) {
	s := newScene(t)
	s.paid()
	s.expect("nothing yet", s.spent(""), "2027-01")
	s.expect("no limit of zero", s.problem("PUT", "/budgets", "session-1", `{"category":"food","limit":"0"}`), "422 limit_form")
	s.asks("PUT", "/budgets", `{"category":"bills","limit":"100","level":50}`)
	s.asks("PUT", "/budgets", `{"category":"fun","limit":"40","level":90,"repeats":false}`)

	// Only what was spent counts: no own move, no loan, no other currency, and not what came back.
	s.paid(payment(11, "bill", "paid", "ETB", "20.10", "0"), payment(12, "bill", "returned", "ETB", "50.00", "50.00"), payment(13, "own", "paid", "ETB", "900", "0"), payment(14, "loan", "paid", "ETB", "900", "0"),
		payment(15, "person", "checking", "ETB", "29.90", "0"), payment(16, "bank", "paid", "USD", "900", "0"), payment(17, "bank", "paid", "ETB", "0.01", "0"))
	s.expect("added up", s.spent(""), "2027-01, bills 20.10 of 100.00 at 50, family 29.90 of <nil> at <nil>, fun 0.00 of 40.00 at 90, other 0.01 of <nil> at <nil>")
	s.told(0)

	// One that changes its category is in the other budget at once, and that one passes its level.
	s.answers("/pay/one", payment(15, "person", "checking", "ETB", "29.90", "0"))
	s.asks("PUT", "/payments/"+uid(15)+"/category", `{"category":"bills"}`)
	s.expect("another category", s.spent(""), "2027-01, bills 50.00 of 100.00 at 50, fun 0.00 of 40.00 at 90, other 0.01 of <nil> at <nil>")
	s.told(1)
	if got, _ := json.Marshal(s.got("/budget")); !same(string(got), `{"token":"session-1","in":{"full":false}}`) {
		t.Errorf("the core hears %s", got)
	}

	// A bill is paid. The category goes no further, and the next bill there starts with it.
	yes := func(n int, category string) string {
		return `{"id":"` + uid(n) + `","total":"50.00","pin":"738204",` + proofText + `,"category":"` + category + `"}`
	}
	s.paid(payment(15, "person", "checking", "ETB", "29.90", "0"), payment(18, "bill", "paid", "ETB", "50.00", "0"))
	s.answers("/pay/make", payment(18, "bill", "paid", "ETB", "50.00", "0"))
	s.expect("on the receipt", fmt.Sprint(s.asks("POST", "/pay", yes(18, "fun"))["category"]), "fun")
	if got, _ := json.Marshal(s.got("/pay/make")); !same(string(got), `{"token":"session-1","in":{"id":"`+uid(18)+`","total":"50.00","pin":"738204",`+proofText+`}}`) {
		t.Errorf("the core hears %s", got)
	}
	s.told(2)
	if got, _ := json.Marshal(s.got("/budget")); !strings.Contains(string(got), "true") {
		t.Errorf("both levels at once are the limit: %s", got)
	}
	s.expect("twice is once", s.spent(""), "2027-01, bills 29.90 of 100.00 at 50, fun 50.00 of 40.00 at 90")
	s.told(2)
	s.answers("/pay/ask", `{"id":"`+uid(19)+`","kind":"bill","account_id":"`+one+`","name":"Water","to":"7","currency":"ETB","enough":true,"ends_at":"2027-01-04T08:00:00Z","late":false,"same_day":true}`)
	s.expect("the next bill", fmt.Sprint(s.asks("POST", "/pay/ask", `{"kind":"bill","account_id":"`+one+`","biller_id":"`+other.String()+`"}`)["category"]), "fun")
	s.expect("another biller", fmt.Sprint(s.asks("POST", "/pay/ask", `{"kind":"bill","account_id":"`+one+`","biller_id":"`+uid(77)+`"}`)["category"]), "bills")

	// The next month begins at zero. Only a limit that repeats is there, and the past keeps its own.
	s.paid()
	s.expect("the next month", s.spent("?month=2027-02"), "2027-02, bills 0.00 of 100.00 at 50")
	s.asks("PUT", "/budgets", `{"category":"bills"}`)
	s.expect("without a limit", s.spent(""), "2027-01, fun 0.00 of 40.00 at 90")
	s.expect("before all of it", s.spent("?month=2026-12"), "2026-12")
}

// What the core did not take is told later, and not lost.
func TestBudgetIsToldLater(t *testing.T) {
	s := newScene(t)
	s.paid(payment(11, "bill", "paid", "ETB", "95", "0"))
	s.answers("/budget", `"away"`) // no answer that can be read
	s.asks("PUT", "/budgets", `{"category":"bills","limit":"100"}`)
	s.told(1)
	s.answers("/budget", doneText)
	s.asks("GET", "/budgets", "")
	s.told(2)
	s.asks("GET", "/budgets", "")
	s.told(2)
}

func TestReceivers(t *testing.T) {
	s := newScene(t)
	s.answers("/names", `{"accounts":{},"receivers":[{"id":"`+one+`","name":"Eden","alias":"eden","bank":"00000000-0000-0000-0000-000000000000","shown":"Eden G."},{"id":"`+uid(3)+`","name":"Rent","bank":"`+one+`","number":"1000"}]}`)
	got, _ := json.Marshal(s.asks("GET", "/receivers", ""))
	if !same(string(got), `{"items":[{"id":"`+one+`","name":"Eden","alias":"eden","shown":"Eden G."},{"id":"`+uid(3)+`","name":"Rent","shown":"","bank_id":"`+one+`","number":"1000"}]}`) {
		t.Errorf("the receivers: %s", got)
	}
	s.asks("POST", "/receivers", `{"name":"Rent","shown":"Abel","bank_id":"`+one+`","number":"1000"}`)
	got, _ = json.Marshal(s.got("/names/receiver"))
	if !same(string(got), `{"token":"session-1","receiver":{"id":"00000000-0000-0000-0000-000000000000","name":"Rent","shown":"Abel","bank":"`+one+`","number":"1000"}}`) {
		t.Errorf("the core hears %s", got)
	}
	s.asks("POST", "/receivers/"+one+"/remove", "")
	got, _ = json.Marshal(s.got("/names/receiver"))
	if !strings.Contains(string(got), `"remove":true`) || !strings.Contains(string(got), one) {
		t.Errorf("the core hears %s", got)
	}
}

// A3.12: a receipt never says "paid" before it is. The PDF can be read without
// a password and is known to the page for checks.
func TestReceiptAsAFile(t *testing.T) {
	s := newScene(t)
	for state, want := range map[string]string{"checking": "Being checked. It is not paid yet.", "paid": "Paid", "returned": "Not paid. The money came back."} {
		s.answers("/pay/one", payment(11, "bill", state, "ETB", "1234.50", "0"))
		got := s.asks("GET", "/payments/"+uid(11)+"/file", "")
		content, _ := json.Marshal(got["content"])
		var file []byte
		if err := json.Unmarshal(content, &file); err != nil {
			t.Fatal(err)
		}
		words := s.reads(file)
		for _, want := range []string{"Sample MFI", want, "P-11", "ETB 1,234.50", "W-77", "1111 2222", "Marta Abebe", fmt.Sprint(got["number"])} {
			if words != "" && !strings.Contains(words, want) {
				t.Errorf("%s: the page has no %q:\n%s", state, want, words)
			}
		}
		s.expect("its name", fmt.Sprint(got["name"]), "receipt-P-11.pdf")
		s.expect("the page for checks", s.looks(fmt.Sprint(got["number"]), file), "This file is ours and nobody changed it.")
	}
}
