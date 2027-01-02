package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/client/migrations"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
)

// scene is the program for clients with a played core. The core speaks with
// the real types, so a name that differs between the two is found here.
type scene struct {
	*testing.T
	app    *App
	in     *program.Institution
	down   atomic.Bool
	refuse atomic.Pointer[inside.Refusal]
	lock   sync.Mutex
	asked  map[string]any    // what the core got last, by address
	says   map[string]string // what the pages answer, by address
	many   map[string]int    // how often the core was asked
}

var (
	client = uuid.MustParse("0190a000-0000-7000-8000-000000000001")
	other  = uuid.MustParse("0190a000-0000-7000-8000-000000000002")
	at     = time.Date(2027, 1, 4, 8, 0, 0, 0, time.UTC)
)

func plays[In, Out any](s *scene, d *inside.Door, path string, out Out) {
	inside.Handle(d, "POST /phones"+path, func(_ context.Context, _ *program.Institution, _ *http.Request, in In) (Out, error) {
		s.hears(path, in)
		if no := s.refuse.Load(); no != nil {
			return out, *no
		}
		return out, nil
	})
}

func (s *scene) hears(path string, in any) {
	s.lock.Lock()
	defer s.lock.Unlock()
	s.asked[path] = in
	s.many[path]++
}

func (s *scene) got(path string) any {
	s.lock.Lock()
	defer s.lock.Unlock()
	return s.asked[path]
}

func newScene(t *testing.T) *scene {
	t.Helper()
	t.Parallel()
	db := testdb.New(t, migrations.Sets()[1:]...)
	v := testvault.For(t, "client", "t"+strings.ReplaceAll(uuid.NewString(), "-", "")[:16], db.Name)
	db.Install(t, "client", v.Institution, "test")
	if err := pgx.BeginFunc(t.Context(), db.Owner, func(tx pgx.Tx) error {
		_, err := personal.AddKey(t.Context(), tx, v.Open(t), v.DataKey)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s := &scene{T: t, asked: map[string]any{}, says: map[string]string{}, many: map[string]int{}}
	var door http.Handler
	played := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		door.ServeHTTP(w, r)
	}))
	t.Cleanup(played.Close)
	u, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	port, _ := strconv.Atoi(u.Port())
	a, err := New(t.Context(), config.Config{Environment: "test", Release: "r1", Core: played.URL, MaxConnections: 10, Vault: v.Config,
		Institutions: []config.Institution{{Code: v.Institution, Hosts: []string{"app.test"}, Database: config.Database{Host: u.Hostname(), Port: port, Name: db.Name, VaultRole: "client-" + v.Institution + "-app", TLS: "disable"}}}},
		slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	s.app, s.in = a, a.institutions.List[0]
	d := inside.NewDoor(a.institutions, inside.CoreClient(), slog.New(slog.DiscardHandler))
	door = d

	try := inside.PhoneTry{Token: "try-1", Kind: "new_phone", Step: inside.StepWaiting, Number: "BC-1", Client: client, Proof: "old_phone", Proofs: []string{"old_phone", "papers", "branch"}, Shown: 47, Until: &at, Visit: true, TestCode: "123456"}
	user := inside.PhoneUser{Token: "session-1", Client: client, Registration: other, Name: "Marta Abebe", Number: "BC-1", IdleSeconds: 300, LowerMost: "5000.00", LowerUntil: "2027-01-04", Currency: "ETB"}
	done := inside.PhoneDone{Done: true}
	plays[struct{}](s, d, "/start", inside.PhoneStart{Name: "Sample MFI", Color: "#1f5fbf", Logo: "data:image/png;base64,AA==", MainLanguage: "am", OldestApp: "1", Test: true,
		Languages: []inside.PhoneLanguage{{Code: "am", Name: "አማርኛ"}, {Code: "en", Name: "English"}}})
	plays[struct{}](s, d, "/challenge", inside.PhoneChallenge{Nonce: "n-1", EndsAt: at})
	plays[inside.PhoneJoin](s, d, "/join", try)
	plays[inside.PhoneNew](s, d, "/new", try)
	plays[inside.PhoneForgot](s, d, "/forgot", try)
	for _, step := range []string{"look", "code", "code-again", "pin", "password", "proof"} {
		plays[inside.PhoneStep](s, d, "/tries/"+step, try)
	}
	plays[inside.PhoneLook](s, d, "/questions", inside.PhoneQuestions{Items: []inside.PhoneQuestion{{ID: other, Client: client, Shown: 47, Model: "Galaxy", AskedAt: at, YesUntil: at, MayYes: true}}})
	plays[inside.PhoneAnswer](s, d, "/questions/answer", done)
	plays[inside.PhoneSignIn](s, d, "/sign-in", user)
	plays[inside.PhoneToken](s, d, "/session", user)
	plays[inside.PhoneToken](s, d, "/sign-out", done)
	plays[inside.PhoneSpeaks](s, d, "/language", done)
	plays[inside.PhoneToken](s, d, "/mine", inside.PhoneList{Items: []inside.PhoneOfClient{{Registration: other, This: true, Model: "Galaxy", Number: "BC-1", State: "active", Since: &at, Until: &at}}})
	plays[inside.PhoneStop](s, d, "/mine/stop", done)
	plays[inside.PhoneSecret](s, d, "/mine/secret", done)
	onWeb := try
	onWeb.Kind, onWeb.Step, onWeb.By, onWeb.End = "web_in", inside.StepCode, "sms", "…44"
	plays[inside.WebJoin](s, d, "/web/join", onWeb)
	plays[inside.WebSignIn](s, d, "/web/sign-in", onWeb)
	plays[inside.WebForgot](s, d, "/web/forgot", onWeb)
	plays[inside.PhoneStep](s, d, "/web/in", user)
	playsPages(s, d)
	return s
}

// ask is a question of the app, with the answer as it is written.
func (s *scene) ask(method, path, token, body string) (int, string) {
	s.Helper()
	r := httptest.NewRequest(method, "http://app.test/app/v1"+path, strings.NewReader(body))
	r.Header.Set("X-Forwarded-For", "10.9.8.7, 196.188.1.2")
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func (s *scene) problem(method, path, token, body string) string {
	s.Helper()
	status, text := s.ask(method, path, token, body)
	var p struct{ Code string }
	_ = json.Unmarshal([]byte(text), &p)
	return strconv.Itoa(status) + " " + p.Code
}

func (s *scene) expect(what, got, want string) {
	s.Helper()
	if got != want {
		s.Errorf("%s: %s, want %s", what, got, want)
	}
}

func same(a, b string) bool {
	var x, y any
	return json.Unmarshal([]byte(a), &x) == nil && json.Unmarshal([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}

const (
	proofText = `"proof":{"nonce":"n-1","signature":"AAEC"}`
	phoneText = `"phone":{"model":"Galaxy","system":"android","system_version":"15","app_version":"1.0","hint":"h","changed_system":true,"changed_app":true}`
	tryText   = `{"token":"try-1","kind":"new_phone","step":"waiting","number":"BC-1","client":"0190a000-0000-7000-8000-000000000001","proof":"old_phone","proofs":["old_phone","papers","branch"],"shown":47,"until":"2027-01-04T08:00:00Z","visit":true,"test_code":"123456"}`
	doneText  = `{"done":true}`
)

var keyText = `"key":"` + strings.Repeat("AAAA", 30) + `"`

// Each address carries everything to the core and back. What the core got is
// written again with its own type: a field that it does not know is missing.
func TestEverythingIsCarried(t *testing.T) {
	s := newScene(t)
	user := `"client":"0190a000-0000-7000-8000-000000000001","registration":"0190a000-0000-7000-8000-000000000002","name":"Marta Abebe","number":"BC-1","idle_seconds":300,"lower_most":"5000.00","lower_until":"2027-01-04","currency":"ETB","settings":{}`
	cases := []struct{ method, path, token, body, core, got, answer string }{
		{"POST", "/challenge", "", "", "/challenge", `{}`, `{"nonce":"n-1","ends_at":"2027-01-04T08:00:00Z"}`},
		{"POST", "/join", "", `{` + keyText + `,` + phoneText + `,` + proofText + `,"language":"am","account":"1","first_name":"M","last_name":"A","mobile":"0911","email":"m@example.org","username":"marta","password":"secret"}`, "/join", "origin", tryText},
		{"POST", "/new-phone", "", `{` + keyText + `,` + phoneText + `,` + proofText + `,"language":"am","username":"marta","password":"secret"}`, "/new", "origin", tryText},
		{"POST", "/forgot", "", `{"number":"BC-1","client":"0190a000-0000-7000-8000-000000000001",` + proofText + `,"what":"pin","other":"secret"}`, "/forgot", "origin", tryText},
		{"GET", "/try", "try-1", "", "/tries/look", "token", tryText},
		{"POST", "/try/code", "try-1", `{"code":"123456"}`, "/tries/code", "token", tryText},
		{"POST", "/try/code-again", "try-1", "", "/tries/code-again", "token", tryText},
		{"POST", "/try/pin", "try-1", `{"pin":"738204"}`, "/tries/pin", "token", tryText},
		{"POST", "/try/password", "try-1", `{"password":"secret"}`, "/tries/password", "token", tryText},
		{"POST", "/try/proof", "try-1", `{"proof":"papers","papers":[{"name":"front.png","content":"AAEC"}]}`, "/tries/proof", "token", tryText},
		{"POST", "/sign-in", "", `{"number":"BC-1","client":"0190a000-0000-7000-8000-000000000001",` + phoneText + `,` + proofText + `,"pin":"738204"}`, "/sign-in", "origin", `{"token":"session-1",` + user + `}`},
		{"GET", "/me", "session-1", "", "/session", "token", `{"token":"session-1",` + user + `}`},
		{"POST", "/questions", "", `{"number":"BC-1",` + proofText + `}`, "/questions", "", `{"items":[{"id":"0190a000-0000-7000-8000-000000000002","client":"0190a000-0000-7000-8000-000000000001","shown":47,"model":"Galaxy","asked_at":"2027-01-04T08:00:00Z","yes_until":"2027-01-04T08:00:00Z","may_yes":true}]}`},
		{"POST", "/questions/0190a000-0000-7000-8000-000000000002/answer", "", `{"number":"BC-1",` + proofText + `,"yes":true}`, "/questions/answer", "question", doneText},
		{"GET", "/me/phones", "session-1", "", "/mine", "token", `{"items":[{"registration":"0190a000-0000-7000-8000-000000000002","this":true,"model":"Galaxy","number":"BC-1","state":"active","since":"2027-01-04T08:00:00Z","until":"2027-01-04T08:00:00Z"}]}`},
		{"POST", "/me/phones/0190a000-0000-7000-8000-000000000002/stop", "session-1", `{"reason":"lost","pin":"738204"}`, "/mine/stop", "token registration", doneText},
		{"PUT", "/me/secret", "session-1", `{"what":"pin","old":"738204","new":"927315"}`, "/mine/secret", "token", doneText},
		{"POST", "/sign-out", "session-1", "", "/sign-out", "token", doneText},
	}
	added := map[string]any{"origin": "196.188.1.2", "question": other.String(), "registration": other.String()}
	for _, c := range cases {
		status, text := s.ask(c.method, c.path, c.token, c.body)
		if status != 200 || !same(text, c.answer) {
			t.Errorf("%s: %d %s", c.path, status, text)
		}
		if c.got == `{}` {
			continue
		}
		want := map[string]any{}
		if c.body != "" {
			if err := json.Unmarshal([]byte(c.body), &want); err != nil {
				t.Fatal(c.path, err)
			}
		}
		for _, name := range strings.Fields(c.got) {
			if want[name] = added[name]; name == "token" {
				want[name] = c.token
			}
		}
		expected, _ := json.Marshal(want)
		got, _ := json.Marshal(s.got(c.core))
		if !same(string(got), string(expected)) {
			t.Errorf("the core got for %s: %s, want %s", c.path, got, expected)
		}
	}
}

func TestStartAndSettings(t *testing.T) {
	s := newScene(t)
	want := `{"institution":"` + s.in.Code + `","name":"Sample MFI","color":"#1f5fbf","logo":"data:image/png;base64,AA==","main_language":"am","languages":[{"code":"am","name":"አማርኛ"},{"code":"en","name":"English"}],"oldest_app":"1","test":true}`
	if status, text := s.ask("GET", "/start", "", ""); status != 200 || !same(text, want) {
		t.Errorf("start: %d %s", status, text)
	}
	// Another server of the program has nothing in its memory. It still
	// answers while the core is away.
	s.down.Store(true)
	again, err := New(t.Context(), s.app.cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	w := httptest.NewRecorder()
	again.Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://app.test/app/v1/start", nil))
	if w.Code != 200 || !same(w.Body.String(), want) {
		t.Errorf("start without the core: %d %s", w.Code, w.Body)
	}
	s.expect("the core is away", s.problem("GET", "/me", "session-1", ""), "503 later")
	s.down.Store(false)

	s.expect("language", s.problem("PUT", "/me/settings", "session-1", `{"language":"om"}`), "200 ")
	if got := s.got("/language"); got != (inside.PhoneSpeaks{Token: "session-1", Language: "om"}) {
		t.Errorf("the core speaks %v", got)
	}
	s.expect("look", s.problem("PUT", "/me/settings", "session-1", `{"look":"light","hide_amounts":true}`), "200 ")
	_, text := s.ask("GET", "/me", "session-1", "")
	if !strings.Contains(text, `"settings":{"hide_amounts":true,"language":"om","look":"light"}`) {
		t.Errorf("settings: %s", text)
	}
	s.expect("no such look", s.problem("PUT", "/me/settings", "session-1", `{"look":"dark"}`), "422 field_wrong")
}

func TestWhoIsRefused(t *testing.T) {
	s := newScene(t)
	s.expect("without a token", s.problem("GET", "/me", "", ""), "401 not_signed_in")
	s.expect("no such address", s.problem("GET", "/books", "session-1", ""), "404 not_found")
	s.expect("a PIN with letters", s.problem("POST", "/try/pin", "try-1", `{"pin":"abc"}`), "422 field_wrong")
	r := httptest.NewRequest("GET", "http://elsewhere.test/app/v1/start", nil)
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	if w.Code != http.StatusMisdirectedRequest {
		t.Errorf("another host: %d", w.Code)
	}

	// The reason of the core comes through as it is, and 1000 of them from one
	// address in ten minutes are enough. Who is signed in goes on.
	join := `{` + keyText + `,` + phoneText + `,` + proofText + `,"username":"marta","password":"secret"}`
	s.refuse.Store(&inside.Refusal{Status: 403, Code: "wrong_password", Message: "no"})
	s.expect("the core says no", s.problem("POST", "/new-phone", "", join), "403 wrong_password")
	if _, err := s.in.Pool.Exec(t.Context(), `UPDATE guard.asked SET refused = 999`); err != nil {
		t.Fatal(err)
	}
	s.expect("the last one", s.problem("POST", "/new-phone", "", join), "403 wrong_password")
	s.expect("too many", s.problem("POST", "/new-phone", "", join), "429 too_many_asked")
	s.refuse.Store(nil)
	s.expect("also with the right answer", s.problem("POST", "/new-phone", "", join), "429 too_many_asked")
	s.expect("the start is open", s.problem("GET", "/start", "", ""), "200 ")
	s.expect("who is signed in goes on", s.problem("GET", "/me", "session-1", ""), "200 ")
}

// The work in the background only tidies up, hours apart. Nobody waits because
// it is long ago, and the entry sends people here all day.
func TestReadyBetweenTheWorkInTheBackground(t *testing.T) {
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
