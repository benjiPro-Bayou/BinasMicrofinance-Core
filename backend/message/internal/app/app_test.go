package app

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/message/internal/hooks"
	"binascore.local/backend/message/migrations"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
)

var ctx = context.Background()

// company is an SMS company as this program sees it.
type company struct {
	*httptest.Server
	mu      sync.Mutex
	got     []map[string]string
	status  int    // of the answer to a new message
	arrived string // the answer when we ask for a message
}

func newCompany(t *testing.T) *company {
	c := &company{status: 200, arrived: "sent"}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer company key" {
			w.WriteHeader(401)
			return
		}
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(map[string]string{"state": c.arrived})
			return
		}
		if c.status != 200 {
			w.WriteHeader(c.status)
			return
		}
		var m map[string]string
		_ = json.NewDecoder(r.Body).Decode(&m)
		c.got = append(c.got, m)
		_ = json.NewEncoder(w).Encode(map[string]string{"reference": "r" + strconv.Itoa(len(c.got))})
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *company) say(status int, arrived string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.status, c.arrived = status, arrived
}

func (c *company) texts() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var list []string
	for _, m := range c.got {
		list = append(list, m["to"]+": "+m["text"])
	}
	return list
}

// mailbox is a small mail server that takes everything.
type mailbox struct {
	port int
	mu   sync.Mutex
	got  []string
}

func newMailbox(t *testing.T) *mailbox {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	b := &mailbox{port: l.Addr().(*net.TCPAddr).Port}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go b.serve(c)
		}
	}()
	return b
}

func (b *mailbox) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	fmt.Fprint(c, "220 test\r\n")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch word := strings.ToUpper(line[:4]); word {
		case "EHLO":
			fmt.Fprint(c, "250-test\r\n250 AUTH PLAIN\r\n")
		case "AUTH":
			fmt.Fprint(c, "235 good\r\n")
		case "DATA":
			fmt.Fprint(c, "354 go\r\n")
			var all strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				all.WriteString(l)
			}
			b.mu.Lock()
			b.got = append(b.got, all.String())
			b.mu.Unlock()
			fmt.Fprint(c, "250 taken\r\n")
		case "QUIT":
			fmt.Fprint(c, "221 bye\r\n")
			return
		default:
			fmt.Fprint(c, "250 fine\r\n")
		}
	}
}

func (b *mailbox) all() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string{}, b.got...)
}

// scene is the real message program with its real database and Vault, and a
// core that says what the test wants.
type scene struct {
	*testing.T
	app    *App
	db     testdb.Database
	vault  testvault.Vault
	in     *program.Institution
	first  *company
	second *company
	mail   *mailbox

	mu       sync.Mutex
	settings inside.MessageSettings
	waiting  []inside.Message
	happened []events.Event
	again    inside.NewCode
	asked    int
	coreDown bool
}

const phone = "+251911234567"

func newScene(t *testing.T, change func(*config.Config)) *scene {
	t.Helper()
	db := testdb.New(t, migrations.Sets()[1:]...)
	v := testvault.For(t, "message", "t"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], db.Name)
	db.Install(t, "message", v.Institution, "test")
	if err := pgx.BeginFunc(ctx, db.Owner, func(tx pgx.Tx) error {
		_, err := personal.AddKey(ctx, tx, v.Open(t), v.DataKey)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := &scene{T: t, db: db, vault: v, first: newCompany(t), second: newCompany(t), mail: newMailbox(t)}
	s.secret("sms", map[string]string{"key": "company key"})
	s.secret("sms_second", map[string]string{"key": "company key"})
	s.secret("email", map[string]string{"username": "u", "password": "p"})
	english := func(body string) []inside.Text { return []inside.Text{{Language: "en", Title: "Title é", Body: body}} }
	s.settings = inside.MessageSettings{MainLanguage: "en", TimeZone: "Africa/Addis_Ababa", QuietFrom: "00:00", QuietUntil: "00:00",
		Connections: []inside.Connection{
			{Name: "sms", Sender: "gateway", Address: s.first.URL, FromName: "Binas", Reports: true},
			{Name: "sms_second", Sender: "gateway", Address: s.second.URL, FromName: "Binas", Reports: true},
			{Name: "email", Sender: "smtp", Address: "127.0.0.1", Port: s.mail.port, Encryption: "none", FromName: "Binas", FromAddress: "no-reply@binas.test"}},
		Rules: []inside.Rule{
			{Kind: "a.code", Class: inside.CodeClass, First: []string{"sms"}, Second: "sms_second", SecondAfter: 1, TextVersion: 3, Texts: english("[code] is your code")},
			{Kind: "a.alert", Class: inside.SecurityClass, First: []string{"sms"}, Second: "email", SecondAfter: 1, TextVersion: 2,
				Texts: append(english("Hello [name]"), inside.Text{Language: "am", Title: "ሰላም", Body: "ሰላም [name]"})},
			{Kind: "a.reminder", Class: inside.ReminderClass, First: []string{"sms"}, SecondAfter: 60, Texts: english("Pay [name]")},
		}}

	u, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	port, _ := strconv.Atoi(u.Port())
	core := httptest.NewUnstartedServer(nil)
	cfg := config.Config{Environment: "test", Release: "r1", MaxConnections: 15, Vault: v.Config, Core: "http://" + core.Listener.Addr().String(),
		Reachable: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Institutions: []config.Institution{{Code: v.Institution, Database: config.Database{
			Host: u.Hostname(), Port: port, Name: db.Name, VaultRole: "message-" + v.Institution + "-app", TLS: "disable"}}}}
	if change != nil {
		change(&cfg)
	}
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	s.app, s.in = a, a.institutions.List[0]
	core.Config.Handler = s.core(inside.NewDoor(a.institutions, inside.CoreMessage(), slog.New(slog.DiscardHandler)))
	core.Start()
	t.Cleanup(core.Close)
	return s
}

func (s *scene) secret(name string, values map[string]string) {
	s.Helper()
	testvault.Call(s, "POST", "secret/data/message-"+s.vault.Institution+"/"+name, map[string]any{"data": values})
}

func (s *scene) core(d *inside.Door) http.Handler {
	type nothing = struct{}
	inside.Handle(d, "GET /message-settings", func(context.Context, *program.Institution, *http.Request, nothing) (inside.MessageSettings, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.settings, nil
	})
	inside.Handle(d, "GET /messages", func(_ context.Context, _ *program.Institution, r *http.Request, _ nothing) ([]inside.Message, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		after, err := inside.ReadPlace(r.URL.Query().Get("after"))
		return s.waiting[min(int(after.Position), len(s.waiting)):], err
	})
	inside.Handle(d, "GET /events", func(_ context.Context, _ *program.Institution, r *http.Request, _ nothing) (inside.Events, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		now := inside.Place{Transaction: 1, Position: int64(len(s.happened))}
		if r.URL.Query().Get("from") == "now" {
			return inside.Events{Now: now}, nil
		}
		after, err := inside.ReadPlace(r.URL.Query().Get("after"))
		page := inside.Events{Now: now}
		for i := int(after.Position); i < len(s.happened); i++ {
			page.Items = append(page.Items, inside.PlacedEvent{Place: inside.Place{Transaction: 1, Position: int64(i + 1)}, Event: s.happened[i]})
		}
		return page, err
	})
	inside.Handle(d, "POST /codes/{id}/again", func(context.Context, *program.Institution, *http.Request, nothing) (inside.NewCode, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.asked++
		return s.again, nil
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		down := s.coreDown
		s.mu.Unlock()
		if down {
			w.WriteHeader(502)
			return
		}
		d.ServeHTTP(w, r)
	})
}

func (s *scene) set(change func()) { s.mu.Lock(); defer s.mu.Unlock(); change() }

func (s *scene) message(kind, language, email string, values map[string]string) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	s.set(func() {
		s.waiting = append(s.waiting, inside.Message{ID: id, Place: inside.Place{Transaction: 1, Position: int64(len(s.waiting) + 1)},
			Kind: kind, Language: language, Phone: phone, Email: email, Values: values})
	})
	return id
}

func (s *scene) work() {
	s.Helper()
	short, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	app := s.app // a test may put another one in its place
	go func() { app.Work(short); close(done) }()
	s.Cleanup(func() { stop(); <-done })
}

func (s *scene) until(what string, is func() bool) {
	s.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if is() {
			return
		}
	}
	s.Fatalf("not within 20 seconds: %s\n%s", what, s.ways())
}

// ways shows every way the messages took, in order.
func (s *scene) ways() string {
	s.Helper()
	rows, err := s.db.App.Query(ctx, `SELECT connection || ' ' || state || ' ' || problem FROM delivery.sending ORDER BY id`)
	if err != nil {
		s.Fatal(err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		s.Fatal(err)
	}
	for i := range list {
		list[i] = strings.TrimSpace(list[i])
	}
	return strings.Join(list, ", ")
}

// ask sends a request through the door, as the core does.
func ask[Out any](s *scene, method, path string, in any) (Out, error) {
	server := httptest.NewServer(s.app.Inside())
	defer server.Close()
	return inside.Ask[Out](ctx, inside.NewOther(server.URL, inside.CoreMessage()), s.in, method, path, in)
}

func (s *scene) code() inside.Code {
	return inside.Code{ID: uuid.Must(uuid.NewV7()), Kind: "a.code", Language: "en", Phone: phone, Code: "123456", EndsAt: time.Now().Add(5 * time.Minute)}
}

func TestSecondWayAfterTheFirst(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.work()
	// The company takes the SMS and says later that it arrived: no email.
	s.first.say(200, "delivered")
	s.message("a.alert", "am", "x@y.test", map[string]string{"name": "Sara"})
	s.until("delivered", func() bool { return s.ways() == "sms delivered" })
	if got := s.first.texts(); len(got) != 1 || got[0] != phone+": ሰላም Sara" {
		t.Errorf("sent %q", got)
	}
	// It never says that the next one arrived: after the time, email is used.
	s.first.say(200, "sent")
	s.message("a.alert", "so", "x@y.test", map[string]string{"name": "Abebe"})
	s.until("email", func() bool { return s.ways() == "sms delivered, sms sent, email sent" })
	mail := s.mail.all()[0]
	_, body, _ := strings.Cut(mail, "\r\n\r\n")
	text, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(body, "\r\n", ""))
	if string(text) != "Hello Abebe" || !strings.Contains(mail, "Subject: =?utf-8?q?Title_=C3=A9?=\r\n") {
		t.Errorf("mail: %s", mail)
	}
	// An email is only ever "sent", because nobody reports more.
	// The company refuses: the second way at once.
	s.first.say(400, "")
	s.message("a.alert", "en", "x@y.test", map[string]string{"name": "Hana"})
	s.until("refused", func() bool {
		return strings.HasSuffix(s.ways(), ", sms failed refused_by_company, email sent")
	})
	list, err := ask[inside.Deliveries](s, "GET", "/deliveries?state=failed", nil)
	if err != nil || len(list.Items) != 1 || list.Items[0].To != "+•••••••••567" || list.Items[0].Text != "" {
		t.Errorf("report: %+v %v", list, err)
	}
	c, err := ask[inside.DayCount](s, "GET", "/deliveries/today", nil)
	if err != nil || c != (inside.DayCount{Sent: 4, Delivered: 1, Second: 2, Failed: 1}) {
		t.Errorf("today: %+v %v", c, err)
	}
	if n := s.db.Count(t, `SELECT count(*) FROM delivery.message m WHERE m::text LIKE '%911234567%' OR m::text LIKE '%Sara%' OR encode(sealed, 'escape') LIKE '%Sara%'`); n != 0 {
		t.Error("personal data is readable in the database")
	}
}

func TestACompanyThatNeverReports(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.settings.Connections[0].Reports = false
	s.work()
	s.message("a.alert", "en", "x@y.test", map[string]string{"name": "Sara"})
	s.until("decided", func() bool {
		return s.db.Count(t, `SELECT count(*) FROM delivery.message WHERE second_state = 'not_needed'`) == 1
	})
	if s.ways() != "sms sent" { // it stays "sent", and nobody gets it twice
		t.Errorf("ways: %s", s.ways())
	}
}

func TestMessagesThatCannotBeSent(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.settings.Rules[1].Second = ""
	s.work()
	s.message("a.alert", "en", "", map[string]string{}) // no value for the field
	s.message("b.unknown", "en", "", nil)
	s.until("failed", func() bool { return s.db.Count(t, `SELECT count(*) FROM delivery.sending WHERE state = 'failed'`) == 2 })
	if s.ways() != "sms failed no_text, none failed no_address" || len(s.first.texts()) != 0 {
		t.Errorf("ways: %s", s.ways())
	}
	// A company that is down for a moment gets the same message again.
	s.first.say(503, "")
	s.message("a.alert", "en", "", map[string]string{"name": "Sara"})
	s.until("tried", func() bool { return strings.HasSuffix(s.ways(), "sms waiting no_answer") })
	s.first.say(200, "delivered")
	s.db.Exec(t, `UPDATE delivery.sending SET next_at = now() WHERE state = 'waiting'`)
	s.until("sent", func() bool { return strings.HasSuffix(s.ways(), "sms delivered") })
}

// The core goes down and this program starts again: what is here goes out, and
// what waits in the core comes later, once.
func TestTheCoreIsAway(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	d := s.app.delivery[s.in.Code]
	if err := d.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	s.message("a.alert", "en", "", map[string]string{"name": "one"})
	for range 2 {
		if err := d.Take(ctx); err != nil {
			t.Fatal(err)
		}
	}
	s.set(func() { s.coreDown = true })
	s.message("a.alert", "en", "", map[string]string{"name": "two"})
	again, err := New(ctx, s.app.cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	s.app = again
	s.work()
	s.until("the first one", func() bool { return len(s.first.texts()) == 1 })
	s.set(func() { s.coreDown = false })
	s.until("both", func() bool { return len(s.first.texts()) == 2 })
	time.Sleep(1500 * time.Millisecond)
	if got := s.first.texts(); len(got) != 2 || !strings.HasSuffix(got[0], "one") || !strings.HasSuffix(got[1], "two") {
		t.Errorf("sent: %q", got)
	}
}

// All work starts at the same moment. Whatever comes first, a message that
// waits is not given up because the settings are not read yet.
func TestSendingBeforeTheSettings(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	d := s.app.delivery[s.in.Code]
	s.message("a.alert", "en", "", map[string]string{"name": "one"})
	if err := d.Take(ctx); err != nil {
		t.Fatal(err)
	}
	again, err := New(ctx, s.app.cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	s.set(func() { s.coreDown = true })
	if err := again.delivery[s.in.Code].SendLine(ctx, 1, 8); err != nil {
		t.Fatal(err)
	}
	if got := s.first.texts(); len(got) != 1 {
		t.Errorf("sent: %q, ways: %s", got, s.ways())
	}

	// Nothing was ever read: the work waits and says no error.
	if _, err := s.db.Owner.Exec(ctx, `DELETE FROM delivery.settings`); err != nil {
		t.Fatal(err)
	}
	empty, err := New(ctx, s.app.cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(empty.Close)
	if ready := empty.delivery[s.in.Code].SendLine(ctx, 1, 8); ready != nil {
		t.Error(ready)
	}
}

func TestTwoServersSendOnce(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	other, err := New(ctx, s.app.cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	for i := range 300 {
		s.message("a.alert", "en", "", map[string]string{"name": strconv.Itoa(i)})
	}
	s.work()
	s.app = other
	s.work()
	s.until("all", func() bool { return len(s.first.texts()) >= 300 })
	time.Sleep(time.Second)
	seen := map[string]bool{}
	for _, text := range s.first.texts() {
		seen[text] = true
	}
	if len(seen) != 300 || len(s.first.texts()) != 300 {
		t.Errorf("%d messages, %d different", len(s.first.texts()), len(seen))
	}
}

func TestCodes(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.work()
	send := func() inside.Sent {
		t.Helper()
		a, err := ask[inside.Sent](s, "POST", "/codes", s.code())
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	// Taken and delivered. Neither the answer nor the database holds the code.
	s.first.say(200, "delivered")
	if a := send(); a != (inside.Sent{OK: true}) {
		t.Errorf("answer: %+v", a)
	}
	s.until("delivered", func() bool { return s.ways() == "sms delivered" })
	// Not delivered in time: the second company sends a new code.
	s.first.say(200, "sent")
	s.set(func() { s.again = inside.NewCode{Needed: true, Code: "777777"} })
	send()
	s.until("second company", func() bool { return len(s.second.texts()) == 1 })
	if got := s.second.texts()[0]; got != phone+": 777777 is your code" {
		t.Errorf("second: %s", got)
	}
	// The person signed in meanwhile: nothing more is sent.
	s.set(func() { s.again = inside.NewCode{}; s.asked = 0 })
	send()
	s.until("asked", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.asked == 1 })
	time.Sleep(500 * time.Millisecond)
	if len(s.second.texts()) != 1 {
		t.Error("a code was sent after the sign in")
	}
	// Refused: the second company gets the same code at once.
	s.first.say(400, "")
	if a := send(); !a.OK || s.second.texts()[1] != phone+": 123456 is your code" {
		t.Errorf("at once: %+v %q", a, s.second.texts())
	}
	// Both refuse: the core hears it and can offer another way.
	s.second.say(400, "")
	if a := send(); a.OK || a.Problem != "refused_by_company" {
		t.Errorf("both refuse: %+v", a)
	}
	if n := s.db.Count(t, `SELECT count(*) FROM delivery.sending s WHERE s::text ~ '123456|777777'`) +
		s.db.Count(t, `SELECT count(*) FROM delivery.message m WHERE m::text ~ '123456|777777'`); n != 0 {
		t.Error("a code is in the database")
	}
}

// A server that stops in the middle of a code leaves no code behind. Another
// one asks the core for a new code.
func TestAServerStopsWhileSendingACode(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	s.again = inside.NewCode{Needed: true, Code: "888888"}
	s.first.say(200, "sent")
	if _, err := ask[inside.Sent](s, "POST", "/codes", s.code()); err != nil {
		t.Fatal(err)
	}
	s.db.Exec(t, `UPDATE delivery.sending SET state = 'waiting', next_at = now(), sent_at = NULL, reference = NULL`)
	s.work()
	s.until("a new code", func() bool { return len(s.second.texts()) == 1 })
	if got := s.ways(); got != "sms failed interrupted, sms_second sent" || !strings.Contains(s.second.texts()[0], "888888") {
		t.Errorf("%s; %q", got, s.second.texts())
	}
}

func TestTheTestSender(t *testing.T) {
	t.Parallel()
	use := func(s *scene) {
		for i := range s.settings.Connections {
			s.settings.Connections[i].Sender, s.settings.Connections[i].Reports = "test", true
		}
	}
	off := newScene(t, nil)
	use(off)
	if a, err := ask[inside.Sent](off, "POST", "/codes", off.code()); err != nil || a.OK || a.Problem != "test_sender_off" {
		t.Errorf("switched off: %+v %v", a, err)
	}
	on := newScene(t, func(c *config.Config) { c.TestSender = true })
	use(on)
	on.work()
	if a, err := ask[inside.Sent](on, "POST", "/codes", on.code()); err != nil || a != (inside.Sent{OK: true, Test: true}) {
		t.Errorf("switched on: %+v %v", a, err)
	}
	on.message("a.alert", "en", "", map[string]string{"name": "Sara"})
	on.until("delivered", func() bool { return on.ways() == "sms delivered, sms delivered" })
	list, err := ask[inside.Deliveries](on, "GET", "/deliveries", nil)
	if err != nil || len(list.Items) != 2 || list.Items[0].Text != "Hello Sara" || list.Items[1].Text != "" {
		t.Errorf("the text is for the tester, but never of a code: %+v %v", list, err)
	}
}

func TestATestOfEachConnection(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	try := func(connection, to string) inside.Sent {
		t.Helper()
		a, err := ask[inside.Sent](s, "POST", "/tests", inside.TestMessage{Connection: connection, To: to, Title: "TEST", Text: "TEST ሰላም"})
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	for connection, to := range map[string]string{"sms": phone, "sms_second": phone} {
		if a := try(connection, to); !a.OK || a.Parts != 1 {
			t.Errorf("%s: %+v", connection, a)
		}
	}
	if a := try("email", "x@y.test"); !a.OK || len(s.mail.all()) != 1 {
		t.Errorf("email: %+v", a)
	}
	if a := try("email", "x@y.test\r\nBcc: z@y.test"); a.OK || len(s.mail.all()) != 1 {
		t.Errorf("a second receiver was slipped in: %+v", a)
	}
	s.secret("sms", map[string]string{"key": "wrong"})
	if a := try("sms", phone); a.OK || a.Problem != "no_access" {
		t.Errorf("wrong key: %+v", a)
	}
	if n := s.db.Count(t, `SELECT count(*) FROM delivery.sending`); n != 0 {
		t.Error("tests are in the delivery report")
	}
	closed := newScene(t, func(c *config.Config) { c.Reachable = nil })
	if a, _ := ask[inside.Sent](closed, "POST", "/tests", inside.TestMessage{Connection: "sms", To: phone, Text: "x"}); a.OK || len(closed.first.texts()) != 0 {
		t.Error("an address inside our network was used")
	}
}

func TestTheDoorIsClosed(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	for _, c := range []struct{ institution, key string }{
		{s.in.Code, ""}, {s.in.Code, "wrong"}, {"other", testvault.InsideKey},
	} {
		r := httptest.NewRequest("GET", "/inside/"+c.institution+"/deliveries", nil)
		r.Header.Set("Authorization", "Bearer "+c.key)
		w := httptest.NewRecorder()
		s.app.Inside().ServeHTTP(w, r)
		if w.Code != 401 {
			t.Errorf("%+v: %d", c, w.Code)
		}
	}
	// The key changes while both programs run; the old one works until it is
	// taken out.
	name := "secret/data/inside-" + s.in.Code + "/core-message"
	testvault.Call(t, "POST", name, map[string]any{"data": map[string]string{"key": strings.Repeat("n", 40), "previous": testvault.InsideKey}})
	// The door reads its key again at most every two seconds.
	s.until("the new key", func() bool {
		_, err := ask[inside.Deliveries](s, "GET", "/deliveries", nil)
		return err == nil
	})
	old := httptest.NewRequest("GET", "/inside/"+s.in.Code+"/deliveries", nil)
	old.Header.Set("Authorization", "Bearer "+testvault.InsideKey)
	w := httptest.NewRecorder()
	s.app.Inside().ServeHTTP(w, old)
	if w.Code != 200 {
		t.Errorf("the key before: %d", w.Code)
	}
}

func TestHooks(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	var mu sync.Mutex
	var got []string
	status := 200
	key := "a key of the other system"
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		sent, _, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Binas-Signature"), "t="), ",")
		seconds, _ := strconv.ParseInt(sent, 10, 64)
		if hooks.Sign(key, time.Unix(seconds, 0), body) != r.Header.Get("Binas-Signature") {
			status = 401
		}
		w.WriteHeader(status)
		if status == 200 {
			var e events.Event
			_ = json.Unmarshal(body, &e)
			got = append(got, string(e.Payload))
		}
	}))
	t.Cleanup(receiver.Close)
	id := uuid.New()
	s.secret("hook-"+id.String(), map[string]string{"key": key})
	s.settings.Hooks = []inside.Hook{{ID: uuid.New(), Name: "broken", Address: "http://127.0.0.1:1/", Events: []string{"a.b.saved"}},
		{ID: id, Name: "good", Address: receiver.URL, Events: []string{"a.b.saved"}}}
	event := func(n int) {
		s.set(func() {
			today, _ := day.Parse("2026-12-24")
			s.happened = append(s.happened, events.Event{ID: uuid.New(), Type: "a.b.saved", Version: 1, BusinessDate: today, Payload: json.RawMessage(strconv.Itoa(n))})
		})
	}
	all := func() string { mu.Lock(); defer mu.Unlock(); return strings.Join(got, " ") }
	event(0) // before the hook existed
	s.work()
	s.until("both know their place", func() bool { return s.db.Count(t, `SELECT count(*) FROM hooks.place`) == 2 })
	for n := range 5 {
		event(n + 1)
	}
	s.until("five events", func() bool { return all() == "1 2 3 4 5" })
	mu.Lock()
	status = 500
	mu.Unlock()
	event(6)
	event(7)
	s.until("failing", func() bool {
		list, err := ask[[]inside.HookState](s, "GET", "/hooks", nil)
		return err == nil && strings.Contains(fmt.Sprint(list), "status_500")
	})
	mu.Lock()
	status = 200
	mu.Unlock()
	s.db.Exec(t, `UPDATE hooks.place SET next_at = now()`)
	s.until("in order after a failure", func() bool { return all() == "1 2 3 4 5 6 7" })
}

func TestReady(t *testing.T) {
	t.Parallel()
	s := newScene(t, nil)
	ready := func() int {
		w := httptest.NewRecorder()
		s.app.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/health/ready", nil))
		return w.Code
	}
	if ready() != 503 {
		t.Error("ready before any work was done")
	}
	s.set(func() { s.coreDown = true }) // the core is not needed to be ready
	s.work()
	s.until("ready", func() bool { return ready() == 200 })
	s.app.Stop()
	if ready() != 503 {
		t.Error("a stopping server is ready")
	}
}
