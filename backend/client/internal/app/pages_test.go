package app

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"

	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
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
	{"GET", "/menu?language=am", "", "/menu", `flat {"token":"session-1","language":"am","menu":"online-banking"}`, `{"items":[{"key":"k","opens":"group","name":"ክፍያ","icon":"Receipt","items":[{"key":"b","opens":"screen","name":"Bills","help":"h","icon":"Receipt","screen":"bills","off":"Later"}]}],"refused":["loan-apply"]}`},
	{"GET", "/branches", "", "/branches", `null`, `{"items":[{"name":"Bole","own":true,"place":"Cameroon St","phone":"011","latitude":"8.9","longitude":"38.7","services":[{"name":"Teller","open":true,"opens":"08:00","closes":"16:00"}]}]}`},
	{"GET", "/pay/places?language=am", "", "/pay/places", `{"language":"am"}`, `{"banks":[{"id":"` + one + `","name":"Sample","kind":"bank"}],"billers":[{"id":"` + one + `","name":"Water","number_name":"Meter","currency":"ETB","finds":true,"least":"1","most":"9","forms":[{"id":"` + one + `","title":"T","fields":[{"key":"k","kind":"list","label":"L","help":"h","needed":true,"least":1,"most":2,"choices":[{"value":"1","label":"One"}]}]}]}]}`},
	{"POST", "/pay/find", `{"value":"marta","currency":"ETB"}`, "/pay/find", "", `{"id":"` + one + `","shown":"marta","name":"Marta A.","here":false,"bank":"Sample","payer":"7"}`},
	{"POST", "/pay/ask", `{"kind":"own","account_id":"` + one + `","to_account_id":"` + client1 + `","amount":"5","note":"n"}`, "/pay/ask", "", `{"id":"` + one + `","kind":"own","account_id":"` + one + `","name":"Savings","to":"…17","currency":"ETB","enough":true,"ends_at":"2027-01-04T08:00:00Z","late":false,"same_day":true,"amount":"5.00","fee":"0.00","total":"5.00"}`},
	{"GET", "/wallets", "", "/wallets", `null`, `{"items":[{"id":"` + one + `","name":"Wallet","text":"t","currency":"ETB","phone":"••5678","balance_most":"30000.00"}]}`},
	{"POST", "/wallets", `{"id":"` + one + `","product_id":"` + client1 + `","pin":"738204"}`, "/wallets/open", "", doneText},
	{"GET", "/phone-loans?language=am", "", "/phone-loans", `{"language":"am"}`, `{"items":[{"id":"` + one + `","kind":"cash","name":"Small loan","text":"t","currency":"ETB","least":"100.00","most":"500.00","count":1,"counts":[1,2],"every":1,"unit":"months","share":20,"why_not":"late"}]}`},
	{"POST", "/phone-loans/" + one + "/cost", `{"account_id":"` + one + `","amount":"500","language":"am","count":3}`, "/phone-loans/cost", `{"offer":"` + one + `","ask":{"account_id":"` + one + `","amount":"500","language":"am","count":3}}`, `{"terms":"t1","title":"Facts","in_language":true,"currency":"ETB","amount":"500.00","payout":"500.00","apart":"0.00","repaid":"520.00","costs":[{"name":"Interest","says":"20.00"}],"good_to_know":[],"plan":[],"share":20}`},
	{"POST", "/phone-loans/" + one + "/take", `{"loan_id":"` + client1 + `","account_id":"` + one + `","amount":"500","language":"am","terms":"t1","pin":"738204","proof":{"nonce":"n1","signature":"c2ln"}}`, "/phone-loans/take", `{"offer":"` + one + `","yes":{"loan_id":"` + client1 + `","account_id":"` + one + `","amount":"500","language":"am","terms":"t1","pin":"738204","proof":{"nonce":"n1","signature":"c2ln"}}}`, doneText},
	{"POST", "/loans/" + one + "/give-back", `{"pin":"738204"}`, "/loans/give-back", `{"id":"` + one + `","pin":"738204"}`, doneText},
	{"GET", "/mini-apps?language=am", "", "/mini-apps", `{"language":"am"}`, `{"items":[{"id":"` + one + `","name":"Rides","text":"Cars","icon":"Car","company":"Rides PLC","asks":["name","phone"],"decided":true,"shares":["name"]}]}`},
	{"POST", "/mini-apps/" + one + "/open", `{"language":"am","shares":["name"]}`, "/mini-apps/open", `{"id":"` + one + `","language":"am","shares":["name"]}`, `{"address":"https://rides.example/?ticket=A"}`},
	{"POST", "/mini-apps/" + one + "/shares", `{"shares":[]}`, "/mini-apps/shares", `{"id":"` + one + `","shares":[]}`, doneText},
	{"POST", "/me/code", "", "/web/code", `flat {"token":"session-1"}`, `{"by":"sms","end":"…44","until":"2027-01-04T08:00:00Z","test_code":"123456"}`},
	{"GET", "/me/app", "", "/web/app", `flat {"token":"session-1"}`, `{"linked":true,"recovery":9}`},
	{"POST", "/me/app", "", "/web/app/start", `flat {"token":"session-1"}`, `{"linked":false,"recovery":0,"key":"ABC","address":"otpauth://totp/x"}`},
	{"POST", "/me/app/link", `{"code":"123456","fresh":"654321"}`, "/web/app/link", `flat {"token":"session-1","code":"123456","fresh":"654321"}`, `{"codes":["ABCDE-FGHJK"]}`},
	{"POST", "/me/app/unlink", `{"pin":"123456"}`, "/web/app/unlink", `flat {"token":"session-1","code":"123456"}`, doneText},
	{"POST", "/me/recovery-codes", `{"pin":"123456"}`, "/web/recovery", `flat {"token":"session-1","code":"123456"}`, `{"codes":["ABCDE-FGHJK"]}`},
	{"GET", "/repeats", "", "/repeats", `null`, `{"today":"2027-01-04","items":[{"id":"` + one + `","name":"Rent","account_id":"` + one + `","account_number":"17","to":"…24","currency":"ETB","amount":"5.00","every":1,"unit":"months","first_on":"2027-01-09","next_on":"2027-02-09","state":"active","last_on":"2027-01-09","last":"again"}]}`},
	{"POST", "/repeats", `{"id":"` + one + `","name":"Rent","account_id":"` + one + `","found_id":"` + client1 + `","amount":"5","every":1,"unit":"months","first_on":"2027-01-09","pin":"123456"}`, "/repeats/new", "", doneText},
	{"POST", "/repeats/" + one + "/stop", "", "/repeats/stop", `{"id":"` + one + `"}`, doneText},
	{"GET", "/surveys", "", "/surveys", `null`, `{"items":[{"id":"` + one + `","version":2,"name":"Our service","text":"t","questions":[{"question":"How was it?","answers":["Good","Bad"]}]}]}`},
	{"POST", "/surveys/" + one, `{"id":"` + client1 + `","version":2,"answers":[0]}`, "/surveys/answer", `{"survey":"` + one + `","input":{"id":"` + client1 + `","version":2,"answers":[0]}}`, doneText},
	{"GET", "/statements", "", "/statements", `null`, `{"monthly":["` + one + `"],"items":[{"account_id":"` + one + `","from":"2026-12-01","until":"2026-12-31","made_on":"2027-01-01"}]}`},
	{"PUT", "/statements/monthly", `{"account_id":"` + one + `","on":true}`, "/statements/monthly", "", doneText},
	{"GET", "/year?year=2026", "", "/year", `{"year":2026}`, yearText},
	{"GET", "/payments?month=2027-01", "", "/pay/month", `{"month":"2027-01"}`, `{"today":"2027-01-04","items":[` + ownText + `]}`},
	{"GET", "/payments/" + one, "", "/pay/one", `{"id":"` + one + `"}`, ownText},
	{"GET", "/aliases", "", "/aliases", `flat {"token":"session-1"}`, `{"items":[{"id":"` + one + `","kind":"phone","shown":"…44","state":"active","version":1,"wide":true,"accounts":[{"account":{"id":"` + one + `","number":"17"},"currency":"ETB"}]}]}`},
	{"POST", "/aliases", `{"id":"` + one + `","version":0,"kind":"name","value":"marta","accounts":["` + one + `"],"wide":false,"pin":"738204"}`, "/aliases/save", `flat {"token":"session-1","id":"` + one + `","version":0,"kind":"name","value":"marta","accounts":["` + one + `"],"wide":false,"pin":"738204"}`, doneText},
	{"POST", "/aliases/" + one + "/state", `{"version":1,"state":"paused"}`, "/aliases/state", `flat {"token":"session-1","id":"` + one + `","version":1,"state":"paused"}`, doneText},
	{"POST", "/aliases/" + one + "/code", "", "/aliases/code", `flat {"token":"session-1","id":"` + one + `"}`, `{"until":"2027-01-04T08:00:00Z","test_code":"123456"}`},
	{"POST", "/aliases/" + one + "/proof", `{"code":"123456"}`, "/aliases/proof", `flat {"token":"session-1","id":"` + one + `","code":"123456"}`, doneText},
}

const yearText = `{"name":"ማርታ አበበ","year":2026,"from":"2026-01-01","until":"2026-12-31","over":false,"items":[{"kind":"savings","number":"17","product":"Plain savings","currency":"ETB","balance":"1234.50","interest":"70.00","tax":"3.50"},{"kind":"loan","number":"0009","product":"Business loan","currency":"ETB","balance":"8000.00","interest":"910.00"}]}`

const ownText = `{"id":"` + one + `","kind":"own","state":"paid","number":"P-1","at":"2027-01-04T08:00:00Z","date":"2027-01-04","account_id":"` + one + `","account_number":"17","name":"Savings","to":"…24","currency":"ETB","amount":"5.00","fee":"0.00","total":"5.00","returned":"0.00","wants_code":false}`

func playsPages(s *scene, d *inside.Door) {
	for _, p := range pages {
		s.says[p.core] = p.answer
	}
	for _, path := range []string{"/budget", "/pay/make", "/names", "/names/receiver"} {
		s.says[path] = doneText
	}
	for path := range s.says {
		inside.Handle(d, "POST /phones"+path, func(_ context.Context, _ *program.Institution, _ *http.Request, in map[string]any) (json.RawMessage, error) {
			s.hears(path, in)
			s.lock.Lock()
			defer s.lock.Unlock()
			if no := s.refuse.Load(); no != nil {
				return nil, *no
			}
			return json.RawMessage(s.says[path]), nil
		})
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
		got, _ := json.Marshal(s.got(p.core))
		want := `{"token":"session-1","in":` + in + `}`
		if rest, flat := strings.CutPrefix(in, "flat "); flat {
			want = rest
		}
		if !same(string(got), want) {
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

// reads gives the words of a file, or nothing on a machine without the reader.
func (s *scene) reads(file []byte) string {
	s.Helper()
	reader, err := exec.LookPath("pdftotext")
	if err != nil {
		return ""
	}
	at := filepath.Join(s.TempDir(), "open.pdf")
	if err := os.WriteFile(at, file, 0o600); err != nil {
		s.Fatal(err)
	}
	words, err := exec.CommandContext(s.Context(), reader, "-layout", at, "-").Output()
	if err != nil {
		s.Fatal(err)
	}
	return string(words)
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
	got, _ := json.Marshal(s.got("/statement"))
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
	if words := s.reads(plain); words != "" {
		for _, want := range []string{"Sample MFI", "ማርታ አበበ", "0001010000017", "2026-12-03", "+1,234,567.00", "1,235,567.00", "2026-12-09", "−1,234,332.50", "0001010000024", out.Number, "https://app.test/app/check"} {
			if !strings.Contains(words, want) {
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
