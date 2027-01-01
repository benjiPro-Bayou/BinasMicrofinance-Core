package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/authority"
	"binascore.local/backend/core/internal/committee"
	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/core/internal/devices"
	"binascore.local/backend/core/internal/limits"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/monitoring"
	"binascore.local/backend/core/internal/paying"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/recovery"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/core/internal/requests"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/storage"
	"binascore.local/backend/platform/testvault"
)

// number is how JSON gives a number to a test.
func number(n int) any {
	var v any
	_ = json.Unmarshal([]byte(strconv.Itoa(n)), &v)
	return v
}

func makeBucket(t *testing.T, name string) {
	t.Helper()
	b, err := storage.Open(storage.Config{Endpoint: os.Getenv("TEST_STORAGE"), Bucket: name, AccessKey: "test", SecretKey: "testtest", Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.MakeLocked(ctx); err != nil {
		t.Fatal(err)
	}
}

// built are the other programs, each built once for all tests.
var built = map[string]func() (string, error){"message": builds("message"), "client": builds("client")}

func builds(name string) func() (string, error) {
	return sync.OnceValues(func() (string, error) {
		folder, err := os.MkdirTemp("", "binas-"+name+"-")
		if err != nil {
			return "", err
		}
		file := filepath.Join(folder, name)
		if out, err := exec.Command("go", "build", "-o", file, "../../../"+name+"/cmd/"+name).CombinedOutput(); err != nil {
			return "", fmt.Errorf("%w: %s", err, out)
		}
		return file, nil
	})
}

// freePort is the last port that free gave.
var freePort = func() *atomic.Int32 {
	var n atomic.Int32
	n.Store(20000 + rand.Int32N(10000))
	return &n
}()

// free gives an address for another program that starts a moment later. The
// ports are below those that the system gives to test servers and connections,
// so nobody takes one in between.
func free(t testing.TB) string {
	t.Helper()
	for range 1000 {
		address := fmt.Sprintf("127.0.0.1:%d", 20000+freePort.Add(1)%12000)
		if l, err := net.Listen("tcp", address); err == nil {
			l.Close()
			return address
		}
	}
	t.Fatal("no port is free")
	return ""
}

// withMessages starts the real message program next to the core, the way a
// server does it: its own database, migrate, install, serve.
func withMessages(t testing.TB, date string, testSender bool, also ...func(*config.Config)) tester {
	t.Helper()
	health, door := free(t), free(t)
	s := signedInWith(t, date, func(c *config.Config) {
		c.TestSender, c.Message = testSender, "http://"+door
		for _, a := range also {
			a(c)
		}
	})
	sender := "off"
	if testSender {
		sender = "on"
	}
	s.beside("message", health, "BINAS_INSIDE_LISTEN="+door, "BINAS_TEST_SENDER="+sender, "BINAS_REACHABLE=127.0.0.0/8")
	return s
}

// beside starts another program of the same institution, the way a server does
// it: its own database, migrate, install, serve.
func (s tester) beside(program, listen string, settings ...string) {
	t := s.t
	t.Helper()
	core := httptest.NewServer(s.app.Inside())
	t.Cleanup(core.Close)
	name := program + "_" + s.copy.db.Name
	owner := name + "_owner"
	for _, sql := range []string{"CREATE ROLE " + owner + " NOLOGIN", "CREATE DATABASE " + name + " OWNER " + owner} {
		s.copy.db.Exec(t, sql)
	}
	t.Cleanup(func() {
		s.copy.db.Exec(t, "DROP DATABASE "+name+" WITH (FORCE)")
		s.copy.db.Exec(t, "DROP ROLE "+owner)
	})
	code := s.copy.config.Code
	v := testvault.For(t, program, code, name)
	v.Role(t, name, "1h")
	testvault.Call(t, "POST", "database/roles/"+program+"-"+code+"-owner", map[string]any{"db_name": name, "default_ttl": "1h", "max_ttl": "1h",
		"creation_statements": []string{`CREATE ROLE "{{name}}" LOGIN PASSWORD '{{password}}' VALID UNTIL '{{expiration}}' IN ROLE ` + owner}})

	file, err := built[program]()
	if err != nil {
		t.Fatal(err)
	}
	run := func(who string, words ...string) *exec.Cmd {
		access := v.Program(t, who)
		d := s.copy.config.Database
		d.Name, d.VaultRole = name, program+"-"+code+"-"+who
		institutions := filepath.Join(t.TempDir(), "institutions.json")
		if err := os.WriteFile(institutions, jsonOf(t, []config.Institution{{Code: code, Hosts: append([]string{"127.0.0.1"}, s.copy.config.Hosts...), Database: d}}), 0o600); err != nil {
			t.Fatal(err)
		}
		c := exec.Command(file, words...)
		c.Env = append(append(os.Environ(), "BINAS_ENVIRONMENT=test", "BINAS_INSTITUTIONS="+institutions, "BINAS_LISTEN="+listen,
			"BINAS_VAULT_ADDRESS="+access.Address, "BINAS_VAULT_ROLE_FILE="+access.RoleFile, "BINAS_VAULT_SECRET_FILE="+access.SecretFile,
			"BINAS_CORE_ADDRESS="+core.URL, "BINAS_DRAIN=0s"), settings...)
		return c
	}
	for _, words := range [][]string{{"migrate"}, {"install", "--institution", code}, {"new-key", "--institution", code}} {
		if out, err := run("owner", words...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %v: %s", words, err, out)
		}
	}
	server := run("app", "serve")
	var log strings.Builder
	server.Stdout, server.Stderr = &log, &log
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		if err := server.Wait(); err != nil || t.Failed() {
			t.Logf("%s program: %v\n%s", program, err, log.String())
		}
	})
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if w, err := http.Get("http://" + listen + "/v1/health/ready"); err == nil {
			w.Body.Close()
			if w.StatusCode == 200 {
				return
			}
		}
		if time.Now().After(end) {
			t.Fatalf("the %s program does not get ready:\n%s", program, log.String())
		}
	}
}

func (s tester) post(path string, body object) (int, object) {
	s.t.Helper()
	if body == nil {
		return s.send("POST", path, nil, uuid.Must(uuid.NewV7()))
	}
	return s.send("POST", path, body, uuid.Must(uuid.NewV7()))
}

func (s tester) until(what string, is func() bool) {
	s.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if is() {
			return
		}
	}
	s.t.Fatalf("not within 20 seconds: %s", what)
}

func (s tester) in() *program.Institution { return s.app.institutions.List[0] }

func testSenders(s tester) {
	s.t.Helper()
	for _, name := range []string{"sms", "sms_second", "email"} {
		s.put("/connections/"+name, object{"version": 0, "sender": "test"}, "")
	}
	time.Sleep(4 * time.Second) // the message program reads its rules every three seconds
}

// The whole way with both real programs: a code, its test answer, the second
// company, and a security message with its second way.
func TestCodesAndMessagesWithTheMessageProgram(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	who := access.Person{Kind: change.User, ID: uuid.New()}
	send := func(phone string) (access.SentCode, error) {
		return access.SendCode(ctx, s.app.messages, s.in(), who, access.SignInCode, personal.New(phone), "am")
	}
	check := func(code string) error { return access.CheckCode(ctx, s.in(), who, code, nil, access.SignInCode) }
	first, err := send("+251911234567")
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9]{6}$`).MatchString(first.TestCode) {
		t.Fatalf("the tester needs the code: %+v", first)
	}
	if err := check(first.TestCode); err != nil {
		t.Errorf("right code: %v", err)
	}
	if err := check(first.TestCode); !errors.Is(err, access.ErrCodeWrong) {
		t.Errorf("used twice: %v", err)
	}

	// The first company never says that it arrived. After 30 seconds, here ten,
	// the second company sends another code and the old one is over.
	s.put("/message-kinds/access.sign_in_code", object{"version": 0, "first": []string{"sms"}, "second": "sms_second", "second_after": 10,
		"texts": []object{{"language": "en", "title": "Code", "body": "[code] is your code."}}}, "")
	time.Sleep(4 * time.Second)
	old, err := send("+251911230001")
	if err != nil {
		t.Fatal(err)
	}
	list := func() []any { return s.items("/deliveries?kind=access.sign_in_code") }
	s.until("the second company", func() bool {
		l := list()[0].(object)
		return l["channel"] == "sms_second" && l["second"] == true
	})
	if err := check(old.TestCode); !errors.Is(err, access.ErrCodeWrong) {
		t.Errorf("the old code still works: %v", err)
	}
	for _, d := range list() {
		if d.(object)["test_text"] != nil || regexp.MustCompile(`91123`).MatchString(d.(object)["to"].(string)) {
			t.Errorf("the report shows too much: %v", d)
		}
	}

	// A security message in the transaction of a change, and one of a change
	// that was given up.
	keys, _ := s.in().Keys(ctx)
	to := messages.To{Phone: personal.New("+251911230000"), Email: personal.New("sara@binas.test"), Language: "en"}
	for _, keep := range []bool{false, true} {
		tx, err := s.in().Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.app.messages.Send(ctx, tx, keys, "access.new_device", to, map[string]string{"time": map[bool]string{true: "today", false: "never"}[keep]}); err != nil {
			t.Fatal(err)
		}
		if keep {
			err = tx.Commit(ctx)
		} else {
			err = tx.Rollback(ctx)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	s.until("the email after the refused SMS", func() bool {
		l := s.items("/deliveries?kind=access.new_device")
		return len(l) == 2 && l[0].(object)["channel"] == "email" && l[0].(object)["state"] == "delivered" &&
			l[1].(object)["problem"] == "refused_by_company" && strings.Contains(l[0].(object)["test_text"].(string), "on today.")
	})
	if c := s.read("/deliveries/today"); c["second"] == number(0) || c["failed"] == number(0) {
		t.Errorf("today: %v", c)
	}
}

func TestATestMessageFromTheScreen(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	body := object{"title": "Hello", "text": "ሰላም"}
	request := uuid.Must(uuid.NewV7())
	code, a := s.send("POST", "/connections/sms/test", body, request)
	if code != 200 || a["ok"] != true || a["test"] != true || a["text"] != "TEST ሰላም" {
		t.Errorf("%d %v", code, a)
	}
	if again, b := s.send("POST", "/connections/sms/test", body, request); again != 200 || b["text"] != a["text"] {
		t.Errorf("sent again: %d %v", again, b)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE action = 'messages.connection.test'`); n != 1 {
		t.Errorf("%d audit lines", n)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE new_values::text LIKE '%91123%'`); n != 0 {
		t.Error("the phone number is in the audit trail")
	}
	// The file storage is tested by the core itself.
	files := object{"title": "", "text": ""}
	if _, a := s.post("/connections/files/test", files); a["problem"] != "not_set_up" {
		t.Errorf("not set up: %v", a)
	}
	bucket := "t" + s.copy.vault.Institution
	s.put("/connections/files", object{"version": 0, "sender": "s3", "address": os.Getenv("TEST_STORAGE"), "bucket": bucket, "encryption": "none"}, "")
	if _, a := s.post("/connections/files/test", files); a["problem"] != "no_access" {
		t.Errorf("no key: %v", a)
	}
	testvault.Call(t, "POST", "secret/data/core-"+s.copy.config.Code+"/files",
		map[string]any{"data": map[string]string{"access_key": "test", "secret_key": "testtest"}})
	if _, a := s.post("/connections/files/test", files); a["problem"] != "no_access" {
		t.Errorf("no bucket: %v", a)
	}
	makeBucket(t, bucket)
	if code, a := s.post("/connections/files/test", files); code != 200 || a["ok"] != true {
		t.Errorf("files: %d %v", code, a)
	}
}

func TestHooksWithTheMessageProgram(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", false)
	got := make(chan string, 10)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r.Header.Get("Binas-Event") + " " + r.Header.Get("Binas-Signature")[:2]
	}))
	t.Cleanup(receiver.Close)
	u, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	u.Path = "/message_" + s.copy.db.Name
	own, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { own.Close(ctx) })
	id := newID()
	testvault.Call(t, "POST", "secret/data/message-"+s.copy.config.Code+"/hook-"+id, map[string]any{"data": map[string]string{"key": "a key for this hook"}})
	hook := object{"version": 0, "name": "Staff system", "address": receiver.URL + "/x", "events": []string{"organisation.office.saved"}, "active": true}
	s.put("/hooks/"+id, with(hook, object{"events": []string{"a.b.c"}}), "event_unknown")
	s.put("/hooks/"+id, with(hook, object{"address": "ftp://x"}), "address_wrong")
	s.put("/hooks/"+id, hook, "")
	s.put("/hooks/"+newID(), hook, "name_used")
	s.until("the hook finds its place", func() bool {
		n := 0
		return own.QueryRow(ctx, `SELECT count(*) FROM hooks.place`).Scan(&n) == nil && n == 1
	})
	district := s.office("District East", "DE", "District", s.top())
	s.put("/funds/"+newID(), object{"version": 0, "name": "Fund", "external_id": "F", "status": "active"}, "") // nobody listens
	s.office("Bole", "BLE", "Branch", district)
	for range 2 {
		select {
		case e := <-got:
			if e != "organisation.office.saved t=" {
				t.Errorf("got %q", e)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("no event")
		}
	}
	if h := s.items("/hooks")[0].(object); h["problem"] != nil {
		t.Errorf("state: %v", h)
	}
}

func TestMessageTexts(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	path := "/message-kinds/access.sign_in_code"
	text := func(language, title, body string) object {
		return object{"language": language, "title": title, "body": body}
	}
	form := func(version int, texts ...object) object {
		return object{"version": version, "first": []string{"sms"}, "second": "sms_second", "second_after": 30, "texts": texts}
	}
	good := text("en", "Code", "[code] is your code.")
	for name, c := range map[string]struct {
		form object
		code string
	}{
		"unknown field":      {form(0, text("en", "Code", "[code] for [name]")), "field_unknown"},
		"no code":            {form(0, text("en", "Code", "Hello")), "code_missing"},
		"a link":             {form(0, text("en", "Code", "[code] www.binas-bank.com")), "link"},
		"another link":       {form(0, text("en", "Code", "[code] at binas-help.info")), "link"},
		"no main language":   {form(0, text("am", "ኮድ", "[code] ኮድ")), "main_language"},
		"language twice":     {form(0, good, good), "language_wrong"},
		"no such language":   {form(0, good, text("de", "Code", "[code]")), "language_wrong"},
		"by email":           {with(form(0, good), object{"first": []string{"email"}, "second": "sms"}), "code_by_sms"},
		"then by email":      {with(form(0, good), object{"second": "email"}), "code_by_sms"},
		"same way twice":     {with(form(0, good), object{"second": "sms"}), "second_same"},
		"second as first":    {with(form(0, good), object{"first": []string{"sms_second"}}), "way_wrong"},
		"sign without sense": {form(0, text("en", "Code", "[code]\u0007")), "field_wrong"},
	} {
		if code, a := s.send("PUT", path, c.form, uuid.Must(uuid.NewV7())); code != 422 || a["code"] != c.code {
			t.Errorf("%s: %d %v, expected %s", name, code, a, c.code)
		}
	}
	s.put("/message-kinds/no.kind", form(0, good), "not_found")
	s.put(path, form(0, good), "")
	s.put(path, form(0, good), "changed_meanwhile")
	amharic := text("am", "ኮድ", "[code] የመግቢያ ኮድ ነው")
	s.put(path, form(1, good, amharic), "")
	s.put(path, with(form(2, amharic, good), object{"second_after": 60}), "") // only the time: no new version of the texts
	full := s.read(path)
	kind := full["kind"].(object)
	older := full["older"].([]any)
	if kind["version"] != number(3) || kind["text_version"] != number(2) || len(older) != 1 || len(full["texts"].([]any)) != 2 {
		t.Errorf("after three changes: %v", full)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE record_type = 'messages.rule' AND new_values->'texts' IS NOT NULL`); n != 3 {
		t.Errorf("%d audit lines", n)
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE messages.text SET body = 'x'`); err == nil {
		t.Error("an old text was changed")
	}
	s.put("/quiet-hours", object{"version": 0, "from": "22:00", "until": "06:30"}, "")
	if q := s.read("/quiet-hours"); q["until"] != "06:30" || q["time_zone"] != "Africa/Addis_Ababa" {
		t.Errorf("quiet hours: %v", q)
	}
	s.put("/quiet-hours", object{"version": 1, "from": "25:00", "until": "06:30"}, "field_wrong")
	// Without the message program everything but the report works.
	if code, a := s.send("GET", "/deliveries", nil, uuid.Nil); code != 503 || a["code"] != "messages_away" {
		t.Errorf("the message program is away: %d %v", code, a)
	}
	if l := s.items("/message-kinds"); len(l) != len(access.Messages())+len(approvals.Messages())+len(watch.Messages())+len(committee.Messages())+len(complaints.Messages())+len(recovery.Messages())+len(remittances.Messages())+len(accountMessages())+len(loanMessages())+len(limits.Messages())+len(reports.Messages())+len(monitoring.Messages())+len(authority.Messages())+len(payments.Messages())+len(devices.Messages())+len(requests.Messages())+len(paying.Messages()) {
		t.Errorf("%d kinds", len(l))
	}
}

func TestConnections(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	sms := object{"version": 0, "sender": "gateway", "address": "https://sms.example/send", "from_name": "Binas", "reports": true}
	mail := object{"version": 0, "sender": "smtp", "address": "mail.example", "port": 587, "encryption": "starttls", "from_name": "Binas", "from_address": "a@b.test"}
	for _, c := range []struct {
		name string
		form object
		code string
	}{
		{"sms", object{"version": 0, "sender": "test"}, "test_sender_off"}, // off by itself
		{"sms", with(sms, object{"sender": "smtp"}), "sender_wrong"},
		{"sms", with(sms, object{"address": "sms.example"}), "address_wrong"},
		{"sms", with(sms, object{"address": "https://user:password@sms.example"}), "address_wrong"},
		{"sms", with(sms, object{"from_name": ""}), "field_missing"},
		{"sms", with(sms, object{"password": "x"}), "field_wrong"},
		{"email", with(mail, object{"address": "mail.example\r\nX"}), "address_wrong"},
		{"email", with(mail, object{"from_address": "Binas <a@b.test>"}), "email_wrong"},
		{"email", with(mail, object{"port": 0}), "field_missing"},
		{"files", object{"version": 0, "sender": "s3", "address": "files:9000", "bucket": "A"}, "bucket_wrong"},
		{"sms", sms, ""}, {"email", mail, ""},
	} {
		s.put("/connections/"+c.name, c.form, c.code)
	}
	list := s.items("/connections")
	if len(list) != 4 || list[1].(object)["sender"] != "none" {
		t.Errorf("connections: %v", list)
	}
}

// Live refuses the test sender in the program, in its settings and in the
// database.
func TestLiveHasNoTestSender(t *testing.T) {
	t.Parallel()
	live := installed(t, "live", "2026-12-24")
	c := live.db.Change(t)
	for _, values := range []string{`'sms', 'test', '', 0, 'tls'`, `'email', 'smtp', 'x', 25, 'none'`} {
		_, err := live.db.Owner.Exec(ctx, `INSERT INTO messages.connection (name, sender, address, port, encryption, from_name, from_address, bucket, reports, change_id)
			VALUES (`+values+`, '', '', '', false, $1)`, c)
		if err == nil || !strings.Contains(err.Error(), "live takes no test sender") {
			t.Errorf("%s: %v", values, err)
		}
	}
}

func TestCodeRules(t *testing.T) {
	t.Parallel()
	s := signedInWith(t, "2026-12-24", func(c *config.Config) { c.TestSender = true })
	// A message program that takes everything.
	keys := inside.CoreMessage()
	door := inside.NewDoor(s.app.institutions, keys, quiet)
	inside.Handle(door, "POST /codes", func(_ context.Context, _ *program.Institution, _ *http.Request, c inside.Code) (inside.Sent, error) {
		return inside.Sent{OK: c.Phone != "+251900000000", Test: true}, nil
	})
	server := httptest.NewServer(door)
	defer server.Close()
	m, err := messages.New(s.app.cfg, inside.NewOther(server.URL, keys), nil, access.Messages())
	if err != nil {
		t.Fatal(err)
	}
	in := s.in()
	send := func(who access.Person) access.SentCode {
		t.Helper()
		c, err := access.SendCode(ctx, m, in, who, access.SignInCode, personal.New("+251911234567"), "en")
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	person := func() access.Person { return access.Person{Kind: change.User, ID: uuid.New()} }
	check := func(who access.Person, code string) error {
		return access.CheckCode(ctx, in, who, code, nil, access.SignInCode)
	}
	other := func(code string) string {
		if code == "000000" {
			return "111111"
		}
		return "000000"
	}

	a, b := person(), person()
	first, second := send(a), send(a)
	if err := check(a, first.TestCode); first.TestCode != second.TestCode && !errors.Is(err, access.ErrCodeWrong) {
		t.Errorf("an older code: %v", err)
	}
	if err := check(b, second.TestCode); !errors.Is(err, access.ErrCodeWrong) {
		t.Errorf("the code of somebody else: %v", err)
	}
	if err := check(a, second.TestCode); err != nil {
		t.Errorf("the newest code: %v", err)
	}
	c := send(b)
	for n := range 5 {
		want := access.ErrCodeWrong
		if n == 4 {
			want = access.ErrCodeStopped
		}
		if err := check(b, other(c.TestCode)); !errors.Is(err, want) {
			t.Errorf("wrong try %d: %v", n+1, err)
		}
	}
	if err := check(b, c.TestCode); !errors.Is(err, access.ErrCodeWrong) {
		t.Errorf("the right code after five wrong ones: %v", err)
	}
	// After its five minutes a code is over.
	d := send(b)
	s.copy.db.Exec(t, `ALTER TABLE access.code DISABLE TRIGGER USER`)
	s.copy.db.Exec(t, `UPDATE access.code SET ends_at = now() WHERE state = 'open'`)
	if err := check(b, d.TestCode); !errors.Is(err, access.ErrCodeWrong) {
		t.Errorf("an old code: %v", err)
	}
	if again, err := access.CodeAgain(ctx, in, d.ID); err != nil || again.Needed {
		t.Errorf("a new code for an old one: %+v %v", again, err)
	}
	// Six in one hour, codes by the second company included.
	e := person()
	last := access.SentCode{}
	for range 5 {
		last = send(e)
	}
	again, err := access.CodeAgain(ctx, in, last.ID)
	if err != nil || !again.Needed || check(e, last.TestCode) == nil && again.Code != last.TestCode {
		t.Errorf("again: %+v %v", again, err)
	}
	if _, err := access.SendCode(ctx, m, in, e, access.SignInCode, personal.New("+251911234567"), "en"); !errors.Is(err, access.ErrTooManyCodes) {
		t.Errorf("the seventh code: %v", err)
	}
	if err := check(e, again.Code); err != nil {
		t.Errorf("the code of the second company: %v", err)
	}
	// Codes that were used do not count: who signs in often is not held up.
	often := person()
	for range 8 {
		if err := check(often, send(often).TestCode); err != nil {
			t.Fatal(err)
		}
	}
	// Many at once: one of them is the newest, and none is lost to a deadlock.
	f := person()
	results := make(chan access.SentCode, 5)
	for range 5 {
		go func() {
			r, _ := access.SendCode(ctx, m, in, f, access.SignInCode, personal.New("+251911234567"), "en")
			results <- r
		}()
	}
	var codes []string
	for range 5 {
		codes = append(codes, (<-results).TestCode)
	}
	if slices.Contains(codes, "") {
		t.Errorf("codes at the same time: %q", codes)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM access.code WHERE subject_id = $1 AND state = 'open'`, f.ID); n != 1 {
		t.Errorf("%d open codes", n)
	}
	// Not sent: it does not work either.
	g := person()
	if _, err := access.SendCode(ctx, m, in, g, access.SignInCode, personal.New("+251900000000"), "en"); !errors.Is(err, messages.ErrNoCode) {
		t.Errorf("not sent: %v", err)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM access.code WHERE subject_id = $1 AND state = 'not_sent'`, g.ID); n != 1 {
		t.Error("a code that was not sent is open")
	}
	// Used by two at the same moment: once.
	h := person()
	code := send(h).TestCode
	good := make(chan error, 8)
	for range 8 {
		go func() { good <- check(h, code) }()
	}
	worked := 0
	for range 8 {
		if <-good == nil {
			worked++
		}
	}
	if worked != 1 {
		t.Errorf("one code worked %d times", worked)
	}
	var problem httpapi.Problem
	if err := pgx.BeginFunc(ctx, in.Pool, func(tx pgx.Tx) error {
		_, err := m.Send(ctx, tx, nil, access.SignInCode, messages.To{}, map[string]string{"code": "1"})
		return err
	}); err == nil || errors.As(err, &problem) {
		t.Errorf("a code went the slow way: %v", err)
	}
}
