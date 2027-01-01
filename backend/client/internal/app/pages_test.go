package app

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"binascore.local/backend/platform/inside"
)

const one = `0190a000-0000-7000-8000-000000000002`

const statementText = `{"account":{"id":"` + one + `","kind":"savings","number":"0001010000017","product":"Plain savings","currency":"ETB","balance":"1234.50","free":"1234.50","state":"active","opened_on":"2026-01-01"},
	"name":"ማርታ አበበ","from":"2026-12-01","until":"2026-12-31","today":"2027-01-04","start":"1000.00","in":"1234567.00","out":"1234332.50","end":"1234.50",
	"lines":[{"id":"` + one + `","date":"2026-12-03","kind":"deposit","amount":"1234567.00","balance":"1235567.00"},{"id":"` + client1 + `","date":"2026-12-09","kind":"transfer","amount":"-1234332.50","balance":"1234.50","text":"0001010000024"}]}`

const client1 = `0190a000-0000-7000-8000-000000000001`

// pages are all questions after the sign in: what the app asks, where it goes
// in the core, with what, and the least that the core answers.
var pages = []struct{ method, path, body, core, in, answer string }{
	{"GET", "/accounts", "", "/accounts", `null`, `{"today":"2027-01-04","items":[{"id":"` + one + `","kind":"loan","number":"1","product":"Savings","currency":"ETB","balance":"1.00","free":"0","state":"active","opened_on":"2026-01-01","late":"1.00","next_on":"2027-01-09","next_amount":"5.00","amount":"9.00"}]}`},
	{"GET", "/accounts/" + one, "", "/accounts/one", `{"id":"` + one + `"}`, `{"account":{"id":"` + one + `","kind":"share","number":"1","product":"Shares","currency":"ETB","balance":"1.00","free":"0","state":"active","opened_on":"2026-01-01","shares":3},"held":"0","fees":[{"name":"Card","amount":"5.00","due_on":"2027-01-09"}],"parts":[{"number":1,"due_on":"2027-01-09","amount":"5.00","paid":"0","late":false}],"price":"100.00","lines":[]}`},
	{"GET", "/loans/" + one, "", "/loans/one", `{"id":"` + one + `"}`, `{"account":{"id":"` + one + `","kind":"loan","number":"1","product":"Loan","currency":"ETB","balance":"1.00","free":"0","state":"active","opened_on":"2026-01-01"},"rate":"18","open":"1.00","charged":{"principal":"1","interest":"1","fees":"1","total":"3"},"paid":{"principal":"1","interest":"1","fees":"1","total":"3"},"late_days":0,"payments":12,"paid_payments":3,"plan":[{"number":1,"due_on":"2027-01-09","principal":"1","interest":"1","fees":"1","total":"3","open":"0","done_on":"2027-01-08"}],"fees":[],"guarantors":[{"name":"Yonas","amount":"5"}],"lines":[]}`},
	{"GET", "/statement?account=" + one + "&from=2026-12-01&until=2026-12-31", "", "/statement", `{"account":"` + one + `","from":"2026-12-01","until":"2026-12-31"}`, statementText},
	{"GET", "/products", "", "/products", `null`, `{"items":[{"id":"` + one + `","kind":"loan","name":"Business loan","currency":"ETB","rate":"18","least":"1","usual":"2","most":"3","count_least":1,"count_usual":2,"count_most":3,"every":1,"unit":"months"}]}`},
	{"POST", "/loan-cost", `{"product_id":"` + one + `","amount":"500","count":12}`, "/loan-cost", "", `{"currency":"ETB","rate":"18","payout":"1","apart":"1","interest":"1","fees":"1","cost":"1","repaid":"1","true_rate":"20","plan":[],"start_fees":[],"later":["Late fee"]}`},
	{"GET", "/requests", "", "/requests", `null`, `{"items":[{"id":"` + one + `","number":"R-1","what":"loan","product_id":"` + one + `","product":"Loan","asked_at":"2027-01-04T08:00:00Z","state":"working","stage":"checks","answer":"Yes","answered_on":"2027-01-04","details":{"amount":"5","field":"name","note":"n"}}]}`},
	{"POST", "/requests", `{"id":"` + one + `","what":"data","details":{"field":"name","note":"Abebe"}}`, "/requests/new", "", doneText},
	{"POST", "/requests/" + one + "/withdraw", "", "/requests/withdraw", `{"id":"` + one + `"}`, doneText},
	{"GET", "/guarantees", "", "/guarantees", `null`, `{"items":[{"id":"` + one + `","borrower":"Yonas","product":"Loan","currency":"ETB","loan":"9","amount":"5","answer":"waiting","may_answer":true}]}`},
	{"POST", "/guarantees/" + one, `{"yes":false,"pin":"738204"}`, "/guarantees/answer", `{"id":"` + one + `","yes":false,"pin":"738204"}`, doneText},
	{"GET", "/complaints", "", "/complaints", `null`, `{"items":[]}`},
	{"POST", "/complaints", `{"id":"` + one + `","about":"fee","said":"Why?","call":true}`, "/complaints/new", "", `{"id":"` + one + `","number":"C-1","about":"fee","said":"Why?","taken_at":"2027-01-04T08:00:00Z","due_on":"2027-01-09","state":"answered","answer":"Sorry","answered_on":"2027-01-05","money_back":"ETB 5.00"}`},
	{"GET", "/inbox?cursor=abc", "", "/inbox", `{"cursor":"abc"}`, `{"items":[{"id":"` + one + `","kind":"k","title":"t","text":"x","at":"2027-01-04T08:00:00Z","read":false}],"next":"n","unread":1}`},
	{"POST", "/inbox/read", `{"until":"` + one + `"}`, "/inbox/read", "", doneText},
	{"GET", "/ways", "", "/ways", `null`, `{"sms":true,"email":false}`},
	{"PUT", "/ways", `{"sms":true,"email":false}`, "/ways/save", "", doneText},
	{"GET", "/my-data", "", "/my-data", `null`, `{"name":"Marta","local_name":"ማርታ","number":"7","born_on":"1995-02-01","mobile":"…78","email":"m…","address":"Bole","work":"Trade","branch":"Bole","officer":"Abel","papers":[{"kind":"Passport","number":"…12","valid_until":"2030-01-01"}],"permissions":[{"what":"bureau","given":true,"on_day":"2027-01-04"}]}`},
	{"PUT", "/my-data/permissions", `{"what":"offers","given":true}`, "/my-data/permission", "", doneText},
	{"GET", "/branches", "", "/branches", `null`, `{"items":[{"name":"Bole","own":true,"place":"Cameroon St","phone":"011","latitude":"8.9","longitude":"38.7","services":[{"name":"Teller","open":true,"opens":"08:00","closes":"16:00"}]}]}`},
}

func playsPages(s *scene, d *inside.Door) {
	for _, p := range pages {
		plays[map[string]any](s, d, p.core, json.RawMessage(p.answer))
	}
}

func TestEveryPageIsCarried(t *testing.T) {
	s := newScene(t)
	for _, p := range pages {
		s.expect(p.path+" without a token", s.problem(p.method, p.path, "", p.body), "401 not_signed_in")
		status, text := s.ask(p.method, p.path, "session-1", p.body)
		if status != 200 || !same(text, p.answer) {
			t.Errorf("%s: %d %s", p.path, status, text)
		}
		in := p.in
		if in == "" {
			in = p.body
		}
		got, _ := json.Marshal(s.asked[p.core])
		if want := `{"token":"session-1","in":` + in + `}`; !same(string(got), want) {
			t.Errorf("the core got for %s: %s, want %s", p.path, got, want)
		}
	}
}

// looks fills in the page for checks.
func (s *scene) looks(number string, file []byte) string {
	s.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("number", number)
	if file != nil {
		w, _ := form.CreateFormFile("file", "statement.pdf")
		_, _ = w.Write(file)
	}
	_ = form.Close()
	r := httptest.NewRequest("POST", "http://app.test/app/check", &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	_, rest, _ := strings.Cut(w.Body.String(), "<strong>")
	title, _, _ := strings.Cut(rest, "</strong>")
	return title
}

// The file opens only with its password, holds the lines of the screen, and a
// changed file is found out (A8.19).
func TestStatementAsAFile(t *testing.T) {
	s := newScene(t)
	status, text := s.ask("POST", "/statement/file", "session-1", `{"account":"`+one+`","from":"2026-12-01","until":"2026-12-31","password":"coffee-41","language":"en"}`)
	var out struct {
		Number, Name string
		Content      []byte
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil || status != 200 {
		t.Fatal(status, text, err)
	}
	s.expect("its name", out.Name, "statement-0017-2026-12-01-2026-12-31.pdf")
	got, _ := json.Marshal(s.asked["/statement"])
	if strings.Contains(string(got), "coffee") {
		t.Errorf("the core hears the password: %s", got)
	}
	opens := func(password string) ([]byte, error) {
		var open bytes.Buffer
		err := api.Decrypt(t.Context(), bytes.NewReader(out.Content), &open, model.NewAESConfiguration(password, "", 256))
		return open.Bytes(), err
	}
	for _, wrong := range []string{"", "coffee-42"} {
		if _, err := opens(wrong); err == nil {
			t.Errorf("the file opens with %q", wrong)
		}
	}
	plain, err := opens("coffee-41")
	if err != nil {
		t.Fatal(err)
	}
	if reader, err := exec.LookPath("pdftotext"); err == nil { // not on every machine
		at := filepath.Join(t.TempDir(), "open.pdf")
		if err := os.WriteFile(at, plain, 0o600); err != nil {
			t.Fatal(err)
		}
		words, err := exec.CommandContext(t.Context(), reader, "-layout", at, "-").Output()
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"Sample MFI", "ማርታ አበበ", "0001010000017", "2026-12-03", "+1,234,567.00", "1,235,567.00", "2026-12-09", "−1,234,332.50", "0001010000024", out.Number, "https://app.test/app/check"} {
			if !strings.Contains(string(words), want) {
				t.Errorf("the page has no %q:\n%s", want, words)
			}
		}
	}

	s.expect("the same file", s.looks(strings.ToLower(out.Number), out.Content), "This file is ours and nobody changed it.")
	s.expect("only the number", s.looks(out.Number, nil), "We know this number.")
	s.expect("an unknown number", s.looks("MS22-2222-2222-2222", out.Content), "We do not know this number.")
	changed := bytes.Clone(out.Content)
	changed[len(changed)/2] ^= 1
	s.expect("a changed file", s.looks(out.Number, changed), "This file is not the one that we made.")
	s.expect("the file without its password", s.looks(out.Number, plain), "This file is not the one that we made.")
	s.expect("a password in Amharic", s.problem("POST", "/statement/file", "session-1", `{"account":"`+one+`","from":"2026-12-01","until":"2026-12-31","password":"ቡናቡናቡና"}`), "422 password_letters")
	if dir := os.Getenv("KEEP_STATEMENT"); dir != "" {
		_ = os.WriteFile(dir, plain, 0o600)
	}
}
