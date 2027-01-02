package app

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/partner/migrations"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
)

// scene is the partner program with a played partner and a played core.
type scene struct {
	*testing.T
	db     testdb.Database
	in     *program.Institution
	app    *App
	core   *inside.Other
	secret string // folder of the secrets
	got    atomic.Int32
	answer atomic.Pointer[http.HandlerFunc]
	line   inside.PartnerLine
	asks   atomic.Pointer[http.Handler] // what the core says
}

func newScene(t *testing.T) *scene {
	t.Helper()
	db := testdb.New(t, migrations.Sets()[1:]...)
	v := testvault.For(t, "partner", "t"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], db.Name)
	db.Install(t, "partner", v.Institution, "test")
	if err := pgx.BeginFunc(t.Context(), db.Owner, func(tx pgx.Tx) error {
		_, err := personal.AddKey(t.Context(), tx, v.Open(t), v.DataKey)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := &scene{T: t, db: db, secret: "secret/data/partner-" + v.Institution + "/"}
	s.says(`{"code":"00","id":"ETS-7","name":"Bekele Worku"}`)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.got.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		(*s.answer.Load())(w, r)
	}))
	t.Cleanup(server.Close)
	authority := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))
	testvault.Call(t, "POST", s.secret+"ETSW-test", map[string]any{"data": map[string]string{"authority": authority, "key": "test key"}})

	played := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { (*s.asks.Load()).ServeHTTP(w, r) }))
	t.Cleanup(played.Close)

	u, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	port, _ := strconv.Atoi(u.Port())
	a, err := New(t.Context(), config.Config{Environment: "test", Release: "r1", Core: played.URL, MaxConnections: 10, Vault: v.Config, Reachable: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Institutions: []config.Institution{{Code: v.Institution, Database: config.Database{Host: u.Hostname(), Port: port, Name: db.Name, VaultRole: "partner-" + v.Institution + "-app", TLS: "disable"}}}},
		slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	s.app, s.in = a, a.institutions.List[0]
	door := httptest.NewServer(a.Inside())
	t.Cleanup(door.Close)
	s.core = inside.NewOther(door.URL, inside.CorePartner())
	s.line = inside.PartnerLine{Code: "ETSW", Secret: "partner-" + v.Institution + "/ETSW-test", Test: true, Type: "json", Address: server.URL, SignIn: "key", WaitSeconds: 2}
	return s
}

func (s *scene) says(text string) {
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, text) })
	s.answer.Store(&h)
}

func (s *scene) does(h http.HandlerFunc) { s.answer.Store(&h) }

var send = inside.PartnerService{Service: "send", Method: "POST", Path: "/pay/{to_number}",
	Fields:  []inside.PartnerField{{Ours: "reference", Theirs: "ref"}, {Ours: "amount", Theirs: "amount"}, {Ours: "to_name", Theirs: "name"}},
	Reads:   []inside.PartnerRead{{What: "code", Theirs: "code"}, {What: "partner_reference", Theirs: "id"}, {What: "name", Theirs: "name"}},
	Answers: []inside.PartnerAnswer{{Theirs: "00", Result: "paid"}, {Theirs: "14", Result: "failed", Why: "No such account"}}}

func (s *scene) call(partner uuid.UUID, reference string, change func(*inside.PartnerCall)) inside.PartnerCall {
	c := inside.PartnerCall{ID: uuid.Must(uuid.NewV7()), PartnerID: partner, Line: s.line, Service: send, MovesMoney: true, Reference: reference, Amount: "1500.00",
		Values: map[string]string{"reference": reference, "amount": "1500.00", "to_number": "1000123456789", "to_name": "Bekele Worku"}}
	if change != nil {
		change(&c)
	}
	return c
}

func (s *scene) ask(c inside.PartnerCall) inside.PartnerResult {
	s.Helper()
	r, err := inside.Ask[inside.PartnerResult](s.Context(), s.core, s.in, "POST", "/calls", c)
	if err != nil {
		s.Fatal(err)
	}
	return r
}

func (s *scene) expect(what, got, want string) {
	s.Helper()
	if got != want {
		s.Errorf("%s: %q, want %q", what, got, want)
	}
}

func (s *scene) messages(partner uuid.UUID, query string) inside.PartnerMessages {
	s.Helper()
	m, err := inside.Ask[inside.PartnerMessages](s.Context(), s.core, s.in, "GET", "/partners/"+partner.String()+"/messages"+query, nil)
	if err != nil {
		s.Fatal(err)
	}
	return m
}

// The same message asked for twice reaches the partner once, also at the same
// moment and after a crash in the middle.
func TestAMessageGoesOutOnce(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	partner := uuid.Must(uuid.NewV7())
	first := s.call(partner, "BC-1", nil)
	r := s.ask(first)
	s.expect("paid", r.Result+" "+r.Found["partner_reference"]+" "+r.Found["name"], "paid ETS-7 Bekele Worku")
	r = s.ask(first)
	s.expect("asked again", r.Result+" "+r.Code, "paid 00")

	both := s.call(partner, "BC-2", nil)
	slow := make(chan struct{})
	s.does(func(w http.ResponseWriter, _ *http.Request) { <-slow; _, _ = io.WriteString(w, `{"code":"00"}`) })
	answers := make([]inside.PartnerResult, 5)
	var wait sync.WaitGroup
	for n := range answers {
		wait.Go(func() { answers[n], _ = s.app.traffic[s.in.Code].Call(s.Context(), both) })
	}
	time.Sleep(300 * time.Millisecond)
	close(slow)
	wait.Wait()
	paid, open := 0, 0
	for _, r := range answers {
		switch r.Result {
		case inside.ResultPaid:
			paid++
		case inside.ResultUnknown:
			open++
		}
	}
	if paid < 1 || paid+open != 5 || s.got.Load() != 2 {
		t.Errorf("five at once: %d paid, %d unknown, the partner got %d of 2", paid, open, s.got.Load())
	}

	// A crash leaves the row without a result.
	crashed := s.call(partner, "BC-3", nil)
	s.db.Exec(t, `INSERT INTO traffic.message (id, partner_id, service, moves_money, test, reference, amount, sent) VALUES ($1, $2, 'send', true, false, 'BC-3', '1', '')`, crashed.ID, partner)
	s.expect("after a crash", s.ask(crashed).Result, "unknown")
	if s.got.Load() != 2 {
		t.Error("a message went out again after a crash")
	}
}

// Who asked may go away. The payment is on its way all the same, and its
// answer is written down.
func TestTheAnswerIsKeptWhenNobodyWaits(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	c := s.call(uuid.Must(uuid.NewV7()), "BC-1", nil)
	s.does(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(400 * time.Millisecond)
		_, _ = io.WriteString(w, `{"code":"14"}`)
	})
	short, cancel := context.WithTimeout(s.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := inside.Ask[inside.PartnerResult](short, s.core, s.in, "POST", "/calls", c); err == nil {
		t.Error("this was too fast")
	}
	for range 50 {
		if s.db.Count(t, `SELECT count(*) FROM traffic.message WHERE result = 'failed'`) == 1 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("the answer is lost")
}

// Questions may be repeated, payments never.
func TestOnlyQuestionsAreRepeated(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	s.does(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	partner := uuid.Must(uuid.NewV7())
	question := func(c *inside.PartnerCall) { c.MovesMoney, c.Tries = false, 3 }
	s.expect("a question", s.ask(s.call(partner, "Q", question)).Result, "unknown")
	if got := s.got.Swap(0); got != 3 {
		t.Errorf("the question went out %d times", got)
	}
	s.expect("a payment", s.ask(s.call(partner, "P", func(c *inside.PartnerCall) { c.Tries = 3 })).Result, "unknown")
	if got := s.got.Load(); got != 1 {
		t.Errorf("the payment went out %d times", got)
	}
}

// The record shows no name, no whole number and no key (A19.18).
func TestTheRecordHidesPeople(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	partner := uuid.Must(uuid.NewV7())
	s.ask(s.call(partner, "BC-1", nil))
	m := s.messages(partner, "").Items[0]
	text := m.Sent + m.Answered
	for _, secret := range []string{"1000123456789", "Bekele", "test key"} {
		if strings.Contains(text, secret) {
			t.Errorf("the record shows %q: %s", secret, text)
		}
	}
	if !strings.Contains(text, "789") || !strings.Contains(text, "1500.00") || !strings.Contains(text, "ETS-7") {
		t.Errorf("the record helps nobody: %s", text)
	}

	s.says(`{"code":"14"}`)
	s.ask(s.call(partner, "BC-2", nil))
	s.ask(s.call(uuid.Must(uuid.NewV7()), "OTHER", nil))
	for query, want := range map[string]int{"": 2, "?result=failed": 1, "?reference=BC-1": 1, "?reference=OTHER": 0, "?before=" + m.ID.String(): 0} {
		if got := len(s.messages(partner, query).Items); got != want {
			t.Errorf("%q: %d, want %d", query, got, want)
		}
	}
}

func TestHealth(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	partner := uuid.Must(uuid.NewV7())
	live := func(c *inside.PartnerCall) { // its secret is not there
		c.Line.Test, c.Line.Secret = false, strings.Replace(c.Line.Secret, "-test", "-live", 1)
	}
	s.ask(s.call(partner, "T", nil))
	s.ask(s.call(partner, "L", live))
	since := url.QueryEscape(time.Now().Add(-time.Hour - time.Minute).UTC().Format(time.RFC3339))
	h, err := inside.Ask[inside.PartnerHealth](s.Context(), s.core, s.in, "GET", "/partners/"+partner.String()+"/health?since="+since, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.expect("without tests", fmt.Sprint(h.Payments, h.Paid, h.Failed, h.Unknown, h.Hours), "1 0 1 0 map[1:1]")
	s.expect("a live secret that is missing", *s.messages(partner, "?reference=L").Items[0].Result+" "+s.messages(partner, "?reference=L").Items[0].Problem, "not_sent no_access")
	if s.got.Load() != 1 {
		t.Error("the live payment used the secret of the tests")
	}
}

func TestPreview(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	look := func(values map[string]string) (inside.PartnerPreviewed, error) {
		return inside.Ask[inside.PartnerPreviewed](s.Context(), s.core, s.in, "POST", "/previews", inside.PartnerPreview{Type: "json", Service: send, Values: values})
	}
	p, err := look(map[string]string{"to_number": "1000123456789", "amount": "5", "to_name": "Bekele"})
	if err != nil {
		t.Fatal(err)
	}
	s.expect("the message", p.Head+" "+p.Body, `POST /pay/xxxxxxxxxx789 {"amount":"5","name":"xxxele"}`)
	if _, err := look(map[string]string{}); err == nil || !strings.Contains(err.Error(), "message_wrong") {
		t.Errorf("a path without its number: %v", err)
	}
	if s.got.Load() != 0 {
		t.Error("a preview was sent")
	}
}

// The work in the background only tidies up, hours apart. Nobody waits because
// it is long ago, and the entry sends people here all day.
func TestReadyBetweenTheWorkInTheBackground(t *testing.T) {
	t.Parallel()
	s := newScene(t)
	ready := func() int {
		w := httptest.NewRecorder()
		s.app.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/v1/health/ready", nil))
		return w.Code
	}
	if code := ready(); code != http.StatusOK {
		t.Errorf("without work for a long time: %d", code)
	}
	s.app.Stop()
	if code := ready(); code != http.StatusServiceUnavailable {
		t.Errorf("while it stops: %d", code)
	}
}
