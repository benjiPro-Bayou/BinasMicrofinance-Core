package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/platform/config"
)

// browser is another browser at the same system: nobody signed in there.
func (s tester) browser() tester {
	s.cookies, s.appKey, s.codes, s.user = map[string]string{}, "", nil, uuid.Nil
	return s
}

var phones atomic.Int64

// nextPhone: two users with one phone count as one person. The test sender
// takes no messages for numbers that end with 0000 or 0001.
func nextPhone() string { return fmt.Sprintf("0933%06d", 1+phones.Add(1)) }

// newUser adds a user in the portal and gives the code from the test copy.
func (s tester) newUser(name string, change object) (id, code string) {
	s.t.Helper()
	first, last, _ := strings.Cut(name, ".")
	id = newID()
	form := with(object{"version": 0, "username": name, "first_name": first, "last_name": last, "email": name + "@binas.test", "phone": nextPhone(),
		"office_id": s.top(), "needs_app": false, "starts_on": "2020-01-01", "status": "active"}, change)
	roles, _ := form["roles"].([]any)
	delete(form, "roles")
	status, a := s.send("PUT", "/users/"+id, form, uuid.Must(uuid.NewV7()))
	if status != 200 {
		s.t.Fatalf("new user: %d %v", status, a)
	}
	code, _ = a["test_code"].(string)
	if roles != nil {
		s.put("/users/"+id+"/roles", object{"version": 1, "roles": roles}, "")
	}
	return id, code
}

// signIn goes the whole way with codes by SMS.
func (s tester) signIn(name, password string) tester {
	s.t.Helper()
	b := s.browser()
	step := b.ask("POST", "/sign-in", object{"username": name, "password": password}, "")
	b.ask("POST", "/sign-in/code", object{"code": step["test_code"]}, "")
	return b
}

func (s tester) begin(name, code string) tester {
	s.t.Helper()
	b := s.browser()
	b.ask("POST", "/password/new", object{"username": name, "code": code, "password": goodPassword}, "")
	b = s.signIn(name, goodPassword)
	for _, c := range b.ask("POST", "/me/recovery-codes", object{}, "")["codes"].([]any) {
		b.codes = append(b.codes, c.(string))
	}
	b.user = uuid.MustParse(b.read("/me")["id"].(string))
	return b
}

// third is one more administrator, whose changes the first one checks.
func (s tester) third(name string) tester {
	s.t.Helper()
	_, code := s.newUser(name, object{"roles": []any{s.as("Administrator")}})
	b := s.begin(name, code)
	first := s.alone()
	b.second = &first
	return b
}

func (s tester) notices() string {
	s.t.Helper()
	var titles []string
	for _, n := range s.items("/me/notices") {
		if title := n.(object)["title"].(string); title != "Your request was answered" { // it comes with every change
			titles = append(titles, title)
		}
	}
	return strings.Join(titles, ", ")
}

func TestSignInWithCodesBySMS(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	id, first := s.newUser("sara.bekele", object{})
	if len(first) != 8 {
		t.Fatalf("the first code: %q", first)
	}
	sara := s.browser()
	new := func(password string) object {
		return object{"username": " Sara.Bekele ", "code": first, "password": password}
	}
	for password, code := range map[string]string{
		"Short-7":                "password_short",
		"no-number-in-this":      "password_number",
		"NoSymbolButANumber7":    "password_symbol",
		"Password-2026!!":        "password_common",
		"My-sara-is-number-1":    "password_name",
		"I-love-microfinance-77": "password_name",
	} {
		sara.ask("POST", "/password/new", new(password), code)
	}
	sara.ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "sign_in_wrong")
	sara.ask("POST", "/password/new", with(new(goodPassword), object{"code": "00000000"}), "code_wrong")
	sara.ask("POST", "/password/new", new(goodPassword), "")
	sara.ask("POST", "/password/new", new(goodPassword+"x"), "code_wrong") // once only

	// The password alone opens nothing, not even with the cookie it gave.
	step := sara.ask("POST", "/sign-in", object{"username": "SARA.bekele", "password": goodPassword}, "")
	code, _ := step["test_code"].(string)
	if step["step"] != "code" || step["by"] != "sms" || len(code) != 6 || !strings.HasPrefix(step["phone"].(string), "+••••••••") {
		t.Fatalf("after the password: %v", step)
	}
	sara.ask("GET", "/me", nil, "not_signed_in")
	before := sara.cookies[sessionCookie]
	sara.ask("POST", "/sign-in/code", object{"code": "12345"}, "code_wrong")
	again := sara.ask("POST", "/sign-in/again", nil, "")
	if code != again["test_code"] {
		sara.ask("POST", "/sign-in/code", object{"code": code}, "code_wrong")
	}
	if step := sara.ask("POST", "/sign-in/code", object{"code": again["test_code"]}, ""); step["step"] != "setup" {
		t.Fatalf("after the code: %v", step)
	}
	if sara.cookies[sessionCookie] == before {
		t.Error("the secret of the session stays the same after the code")
	}

	// Until the recovery codes are made, only the own account is open.
	sara.ask("GET", "/offices", nil, "setup_first")
	if me := sara.read("/me"); me["step"] != "setup" || len(me["needs"].([]any)) != 1 || me["needs"].([]any)[0] != "recovery_codes" {
		t.Errorf("me: %v", me)
	}
	codes := sara.ask("POST", "/me/recovery-codes", object{}, "")["codes"].([]any)
	if me := sara.read("/me"); len(codes) != 10 || me["step"] != "open" || me["recovery_left"] != number(10) || !strings.HasPrefix(me["phone"].(string), "+••••") {
		t.Errorf("me: %v", me)
	}
	// She is no administrator, and the try is noted.
	sara.ask("GET", "/users", nil, "not_allowed")
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line WHERE kind = 'refused' AND action = 'access.user.view' AND actor_id = $1`, uuid.MustParse(id)); n != 1 {
		t.Errorf("%d refusals on the trail", n)
	}

	// A recovery code instead of the lost phone, once. It is another browser,
	// so she is told.
	other := s.browser()
	for _, wanted := range []string{"", "code_wrong"} {
		other.ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "")
		other.ask("POST", "/sign-in/code", object{"code": strings.ToUpper(codes[0].(string))}, wanted)
		if wanted == "" {
			if n := other.notices(); n != "New sign in" || other.read("/me")["recovery_left"] != number(9) {
				t.Errorf("notices: %q", n)
			}
			other.ask("POST", "/me/sign-out", nil, "")
			if len(other.cookies) != 1 {
				t.Errorf("cookies after the sign out: %v", other.cookies)
			}
			other.ask("GET", "/me", nil, "not_signed_in")
		}
	}

	// A new password: the old one is asked, and a code. The other browser is
	// signed out, and the same password is no new one.
	other = s.signIn("sara.bekele", goodPassword)
	own := func() string { return sara.ask("POST", "/me/code", nil, "")["test_code"].(string) }
	change := func(old, password, code, expected string) {
		t.Helper()
		sara.ask("PUT", "/me/password", object{"old": old, "password": password, "code": code}, expected)
	}
	change("wrong", goodPassword+"2", own(), "old_password_wrong")
	change(goodPassword, goodPassword+"2", "000000", "code_wrong")
	fresh := own()
	change(goodPassword, goodPassword, fresh, "password_used")
	change(goodPassword, goodPassword+"2", fresh, "")
	other.ask("GET", "/me", nil, "not_signed_in")
	sara.read("/me")
	// The last five are refused.
	change(goodPassword+"2", goodPassword, own(), "password_used")
	if n := sara.notices(); !strings.HasPrefix(n, "Your sign in was changed") {
		t.Errorf("notices: %q", n)
	}
	if sara.read("/me")["unread"] == number(0) {
		t.Error("nothing is unread")
	}
	sara.ask("POST", "/me/notices", nil, "")
	if sara.read("/me")["unread"] != number(0) {
		t.Error("all were read")
	}

	// Forgotten: the same answer for everybody; who may, gets a code.
	b := s.browser()
	if a := b.ask("POST", "/password/forgotten", object{"username": "nobody.here"}, ""); a["test_code"] != nil || a["phone"] != nil {
		t.Errorf("somebody who does not exist: %v", a)
	}
	if a := b.ask("POST", "/password/forgotten", object{"username": "abel.desta"}, ""); a["test_code"] != nil {
		t.Errorf("an administrator resets alone: %v", a)
	}
	a := b.ask("POST", "/password/forgotten", object{"username": "sara.bekele"}, "")
	if a["phone"] != nil {
		t.Errorf("the answer says that the user exists: %v", a)
	}
	b.ask("POST", "/sign-in/code", object{"code": "123456"}, "not_signed_in")
	b.ask("POST", "/password/new", object{"username": "sara.bekele", "code": a["test_code"], "password": goodPassword + "3"}, "")
	sara.ask("GET", "/me", nil, "not_signed_in")
	s.signIn("sara.bekele", goodPassword+"3")

	// No secret is readable in the database, and none is in the audit trail.
	for _, table := range []string{"access.user_account", "access.proof", "access.old_password", "access.recovery_code", "access.session", "access.known_device",
		"access.sign_in_try", "access.code", "platform.audit_line", "platform.request", "messages.notice"} {
		if n := s.copy.db.Count(t, `SELECT count(*) FROM `+table+` x WHERE x::text LIKE '%Correct-horse%' OR x::text LIKE '%911234567%' OR x::text LIKE $1`,
			"%"+codes[1].(string)+"%"); n != 0 {
			t.Errorf("%s holds a secret", table)
		}
	}
}

func TestWrongTriesLockTheUser(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	second, third := *s.second, s.third("meron.kassa")
	s.second = &third // nobody says yes to what is about the own account
	sign := func(name, password, expected string) {
		t.Helper()
		s.browser().ask("POST", "/sign-in", object{"username": name, "password": password}, expected)
	}
	// Somebody who exists and somebody who does not get the same answers.
	for _, name := range []string{"hana.tesfaye", "nobody.here"} {
		for range 5 {
			sign(name, "Wrong-password-1", "sign_in_wrong")
		}
		sign(name, goodPassword, "user_locked")
	}
	if n := s.notices(); n != "A user is locked, New administrator, New administrator" {
		t.Errorf("notices of the other administrator: %q", n)
	}
	if u := s.read("/users/" + second.user.String()); u["state"] != "locked" || u["tries"].([]any)[0].(object)["result"] != "locked" {
		t.Errorf("the locked user: %v", u)
	}
	act := func(who tester, path, expected string) {
		t.Helper()
		if code, a := who.send("POST", path, nil, uuid.Must(uuid.NewV7())); (expected == "") != (code == 200) || expected != "" && a["code"] != expected {
			t.Errorf("%s: %d %v", path, code, a)
		}
	}
	act(s, "/users/"+second.user.String()+"/unlock", "")
	act(s, "/users/"+second.user.String()+"/unlock", "not_locked")
	sign("hana.tesfaye", goodPassword, "")

	// Many tries at the same moment get no more chances than five.
	var wait sync.WaitGroup
	var mu sync.Mutex
	got := map[string]int{}
	for range 20 {
		wait.Go(func() {
			_, a := s.browser().send("POST", "/sign-in", object{"username": "hana.tesfaye", "password": "Wrong-password-1"}, uuid.Nil)
			mu.Lock()
			defer mu.Unlock()
			got[a["code"].(string)]++
		})
	}
	wait.Wait()
	if got["sign_in_wrong"] != 5 || got["user_locked"] != 15 {
		t.Errorf("20 tries at once: %v", got)
	}
	// The lock ends by itself, and then the count starts again.
	s.copy.db.Exec(t, `UPDATE access.proof SET locked_until = clock_timestamp() - interval '1 second' WHERE user_id = $1`, second.user)
	sign("hana.tesfaye", "Wrong-password-1", "sign_in_wrong")
	sign("hana.tesfaye", goodPassword, "")

	// Too many wrong tries from one address, whoever they are about.
	rules := s.read("/security-settings")
	s.put("/security-settings", object{"version": rules["version"], "rules": with(rules["rules"].(object), object{"wrong_a_minute": 10})}, "")
	sign("hana.tesfaye", goodPassword, "too_many_tries")
	s.read("/offices") // who is signed in goes on
}

func TestAuthenticatorApp(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	id, code := s.newUser("sara.bekele", object{})
	sara := s.begin("sara.bekele", code)
	other := s.signIn("sara.bekele", goodPassword)

	key := sara.ask("POST", "/me/app", nil, "")
	if !strings.HasPrefix(key["address"].(string), "otpauth://totp/Sample%20Microfinance:sara.bekele?") {
		t.Errorf("address: %v", key["address"])
	}
	app := key["key"].(string)
	link := func(appCode string, expected string) {
		t.Helper()
		sara.ask("PUT", "/me/app", object{"app_code": appCode, "code": sara.ask("POST", "/me/code", nil, "")["test_code"]}, expected)
	}
	link("000000", "app_code_wrong")
	sara.ask("PUT", "/me/app", object{"app_code": appCode(t, app, 0)}, "code_wrong") // no proof from the way before
	linked := appCode(t, app, -1)
	link(linked, "")
	other.ask("GET", "/me", nil, "not_signed_in")
	sara.ask("POST", "/me/app", nil, "app_linked")

	b := s.browser()
	step := b.ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "")
	if step["by"] != "app" || step["test_code"] != nil {
		t.Errorf("a code by SMS although the app is linked: %v", step)
	}
	b.ask("POST", "/sign-in/code", object{"code": linked}, "code_wrong") // the clock may have gone on since
	b.ask("POST", "/sign-in/code", object{"code": appCode(t, app, -4)}, "code_wrong")
	now := appCode(t, app, 0)
	b.ask("POST", "/sign-in/code", object{"code": now[:3] + " " + now[3:]}, "")
	c := s.browser()
	c.ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "")
	c.ask("POST", "/sign-in/code", object{"code": now}, "code_wrong") // used once

	// A rule of the institution can ask for the app. Who has none links one
	// first; who has one cannot go back.
	rules := s.read("/security-settings")
	s.put("/security-settings", object{"version": 1, "rules": with(rules["rules"].(object), object{"app_needed_for": "everybody"})}, "")
	_, code = s.newUser("dawit.alemu", object{"phone": "0922000111"})
	d := s.browser()
	d.ask("POST", "/password/new", object{"username": "dawit.alemu", "code": code, "password": goodPassword}, "")
	d = s.signIn("dawit.alemu", goodPassword)
	d.ask("POST", "/me/recovery-codes", object{}, "")
	d.ask("GET", "/offices", nil, "setup_first")
	key = d.ask("POST", "/me/app", nil, "")
	d.ask("PUT", "/me/app", object{"app_code": appCode(t, key["key"].(string), 0)}, "")
	if me := d.read("/me"); me["step"] != "open" || me["app_linked_at"] == nil {
		t.Errorf("after the app: %v", me)
	}
	if code, a := sara.with("Proof-Code", sara.codes[0]).send("DELETE", "/me/app", nil, uuid.Nil); code != 409 || a["code"] != "app_needed" {
		t.Errorf("unlinked against the rule: %d %v", code, a)
	}
	rules = s.read("/security-settings")
	s.put("/security-settings", object{"version": 2, "rules": with(rules["rules"].(object), object{"app_needed_for": "nobody"})}, "")
	// The refused try did not use the recovery code up.
	if code, a := sara.with("Proof-Code", sara.codes[0]).send("DELETE", "/me/app", nil, uuid.Nil); code != 200 {
		t.Errorf("unlink: %d %v", code, a)
	}
	if u := s.read("/users/" + id); u["app_linked_at"] != nil || u["recovery_left"] != number(9) {
		t.Errorf("after unlinking: %v", u)
	}

	// Lost phone: an administrator unlinks the app.
	if code, a := s.post("/users/"+d.user.String()+"/unlink-app", object{"reason": "lost_phone"}); code != 404 {
		t.Errorf("nobody: %d %v", code, a)
	}
	who := d.read("/me")["id"].(string)
	if code, a := s.post("/users/"+who+"/unlink-app", object{"reason": "lost_phone"}); code != 200 {
		t.Errorf("unlink by an administrator: %d %v", code, a)
	}
	d.ask("GET", "/me", nil, "not_signed_in")
	if step := d.ask("POST", "/sign-in", object{"username": "dawit.alemu", "password": goodPassword}, ""); step["by"] != "sms" {
		t.Errorf("after the lost phone: %v", step)
	}
}

func TestSessions(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	id, code := s.newUser("sara.bekele", object{})
	one := s.begin("sara.bekele", code)
	two := s.signIn("sara.bekele", goodPassword)
	list := s.read("/sessions?search=sara")
	if list["count"] != number(2) || list["items"].([]any)[0].(object)["device"] != "Chrome on Windows" ||
		list["items"].([]any)[0].(object)["origin"] != "10.0.0.7" {
		t.Errorf("sessions: %v", list)
	}
	// Two at a time: the third ends the oldest.
	three := s.signIn("sara.bekele", goodPassword)
	one.ask("GET", "/me", nil, "not_signed_in")
	two.read("/me")
	// Ended by an administrator, one or all.
	session := s.items("/sessions?search=sara")[0].(object)["id"].(string)
	if code, a := s.post("/sessions/"+session+"/end", nil); code != 200 {
		t.Errorf("end: %d %v", code, a)
	}
	two.ask("GET", "/me", nil, "not_signed_in")
	if code, a := s.post("/sessions/"+session+"/end", nil); code != 409 {
		t.Errorf("end twice: %d %v", code, a)
	}
	if code, a := s.post("/users/"+id+"/sign-out", nil); code != 200 {
		t.Errorf("sign out: %d %v", code, a)
	}
	three.ask("GET", "/me", nil, "not_signed_in")

	// Fifteen minutes without use; asking who is signed in is no use.
	b := s.signIn("sara.bekele", goodPassword)
	quietFor := func(minutes string) {
		s.copy.db.Exec(t, `UPDATE access.session SET last_at = clock_timestamp() - $1::interval WHERE user_id = $2 AND ended_at IS NULL`, minutes, uuid.MustParse(id))
	}
	quietFor("14 minutes")
	b.read("/me")
	if n := s.copy.db.Count(t, `SELECT count(*) FROM access.session WHERE user_id = $1 AND ended_at IS NULL AND last_at < clock_timestamp() - interval '10 minutes'`, uuid.MustParse(id)); n != 1 {
		t.Error("asking who is signed in counts as use")
	}
	b.read("/me/notices")
	quietFor("16 minutes")
	b.ask("GET", "/me", nil, "not_signed_in")
	// Ten hours at most.
	b = s.signIn("sara.bekele", goodPassword)
	s.copy.db.Exec(t, `UPDATE access.session SET created_at = clock_timestamp() - interval '10 hours' WHERE user_id = $1 AND ended_at IS NULL`, uuid.MustParse(id))
	b.ask("GET", "/me", nil, "not_signed_in")

	// A made up cookie, and the right number with another secret.
	b = s.signIn("sara.bekele", goodPassword)
	right := b.cookies[sessionCookie]
	for _, token := range []string{"x", uuid.NewString() + ".x", right + "x", right[:37]} {
		b.cookies[sessionCookie] = token
		b.ask("GET", "/me", nil, "not_signed_in")
	}
	b.cookies[sessionCookie] = right
	b.read("/me")

	// Switched off, and a last day that is over: at once.
	user := s.read("/users/" + id)
	form := object{"version": user["version"], "username": "sara.bekele", "first_name": "Sara", "last_name": "Bekele", "office_id": s.top(),
		"needs_app": false, "starts_on": "2020-01-01", "status": "disabled"}
	s.put("/users/"+id, form, "")
	b.ask("GET", "/me", nil, "not_signed_in")
	s.browser().ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "access_ended")
	s.browser().ask("POST", "/sign-in", object{"username": "sara.bekele", "password": "Wrong-password-1"}, "sign_in_wrong")
	s.put("/users/"+id, with(form, object{"version": 2, "status": "active", "ends_on": "2026-01-01"}), "")
	s.browser().ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "access_ended")

	// Only from the network of the institution.
	rules := s.read("/security-settings")
	only := func(network string) object {
		return object{"version": rules["version"], "rules": with(rules["rules"].(object), object{"networks": []object{{"name": "Head office", "range": network}}})}
	}
	s.put("/security-settings", only("10.1.0.0/16"), "network_locks_out")
	s.put("/security-settings", only("10.1.0/16"), "network_wrong")
	s.put("/security-settings", only("10.0.0.0/24"), "")
	s.copy.db.Exec(t, `UPDATE access.security_setting SET rules = jsonb_set(rules, '{networks,0,range}', '"192.168.0.0/16"')`)
	time.Sleep(5100 * time.Millisecond) // a server keeps the rules for five seconds
	s.ask("GET", "/me", nil, "network_not_allowed")
	s.browser().ask("POST", "/sign-in", object{"username": "abel.desta", "password": goodPassword}, "network_not_allowed")
}

func TestUsers(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	district := s.office("District East", "DE", "District", s.top())
	form := object{"version": 0, "username": "sara.bekele", "first_name": "Sara", "last_name": "Bekele", "phone": "0911234567", "email": "sara@binas.test",
		"office_id": district, "needs_app": false, "starts_on": "2020-01-01", "status": "active"}
	id := newID()
	for name, c := range map[string]struct {
		change object
		code   string
	}{
		"a wrong name":        {object{"username": "sara bekele"}, "username_form"},
		"no phone":            {object{"phone": ""}, "field_missing"},
		"a wrong phone":       {object{"phone": "12"}, "phone_form"},
		"a wrong address":     {object{"email": "sara"}, "email_wrong"},
		"no such language":    {object{"language": "de"}, "language_unknown"},
		"the end first":       {object{"ends_on": "2019-01-01"}, "date_order"},
		"no such office":      {object{"office_id": newID()}, "office_not_open"},
		"nobody of the staff": {object{"employee_id": newID()}, "employee_unknown"},
		"a taken name":        {object{"username": "Abel.Desta"}, "username_taken"},
	} {
		if code, a := s.send("PUT", "/users/"+id, with(form, c.change), uuid.Must(uuid.NewV7())); code != 422 || a["code"] != c.code {
			t.Errorf("%s: %d %v, expected %s", name, code, a, c.code)
		}
	}
	s.put("/users/"+id, form, "")
	delete(form, "phone")
	s.put("/users/"+id, with(form, object{"version": 1, "username": "sara"}), "username_stays")
	s.put("/users/"+id, with(form, object{"version": 1, "phone": "0911234568"}), "phone_apart")
	if l := s.items("/users?below=" + district); len(l) != 1 || l[0].(object)["state"] != "new" || l[0].(object)["office"].(object)["name"] != "District East" {
		t.Errorf("users of the district: %v", l)
	}
	for query, want := range map[string]string{"?state=new": "Sara Bekele", "?state=active": "abel desta, hana tesfaye", "?search=bek+sar": "Sara Bekele", "?search=x": "", "?limit=1": "abel desta"} {
		if got := names(s.items("/users" + query)); got != want {
			t.Errorf("%s: %q", query, got)
		}
	}
	page := s.read("/users?limit=1")
	if got := names(s.items("/users?limit=1&cursor=" + page["next"].(string))); got != "hana tesfaye" || page["count"] != number(3) {
		t.Errorf("second page: %q", got)
	}

	// Sent again: a new first code, and the old one is over.
	_, a := s.post("/users/"+id+"/reset", object{"checked": "call"})
	if a["sent"] != true || len(a["test_code"].(string)) != 8 {
		t.Fatalf("reset: %v", a)
	}
	sara := s.begin("sara.bekele", a["test_code"].(string))

	// A new phone: the old number is told, all sessions end, and for a day the
	// new number alone does not open the account.
	s.put("/users/"+id+"/phone", object{"version": 1, "phone": "0922334455"}, "")
	sara.ask("GET", "/me", nil, "not_signed_in")
	if a := s.browser().ask("POST", "/password/forgotten", object{"username": "sara.bekele"}, ""); a["test_code"] != nil {
		t.Error("a new phone opens the account at once")
	}
	s.until("a message to the old number", func() bool {
		for _, d := range s.items("/deliveries?kind=access.phone_changed") {
			return strings.HasSuffix(d.(object)["to"].(string), "567")
		}
		return false
	})
	// A reset by an administrator ends the old password at once.
	_, a = s.post("/users/"+id+"/reset", object{"checked": "face_to_face"})
	s.browser().ask("POST", "/sign-in", object{"username": "sara.bekele", "password": goodPassword}, "sign_in_wrong")
	s.browser().ask("POST", "/password/new", object{"username": "sara.bekele", "code": a["test_code"], "password": goodPassword}, "password_used")
	s.browser().ask("POST", "/password/new", object{"username": "sara.bekele", "code": a["test_code"], "password": goodPassword + "2"}, "")

	// Nobody changes the own access, and two administrators stay.
	me := s.user.String()
	for path, body := range map[string]object{"/reset": {"checked": "call"}, "/unlink-app": {"reason": "lost_phone"}, "/unlock": nil} {
		if code, a := s.post("/users/"+me+path, body); code != 409 || a["code"] != "own_access" {
			t.Errorf("own %s: %d %v", path, code, a)
		}
	}
	s.put("/users/"+me+"/phone", object{"version": 1, "phone": "0922334455"}, "own_access")
	s.put("/users/"+me, with(form, object{"version": 1, "username": "abel.desta"}), "own_access")
	hana := *s.second
	own := object{"username": "abel.desta", "first_name": "Abel", "last_name": "Desta", "office_id": s.top()}
	hana.put("/users/"+me, with(with(form, own), object{"version": 2, "status": "disabled"}), "last_administrators")
	third := s.third("meron.kassa")
	hana.second = &third // nobody says yes to what is about the own account
	hana.put("/users/"+me, with(with(form, own), object{"version": 2}), "")
	if _, err := s.app.AddFirstAdministrator(ctx, s.copy.config.Code, access.First{Username: "third.one", FirstName: "a", LastName: "b", Phone: "0911234567"}); err == nil ||
		!strings.Contains(err.Error(), "two administrators") {
		t.Errorf("a third one from the server: %v", err)
	}
	// The form never holds the whole phone number.
	if u := s.read("/users/" + id); strings.Contains(string(jsonOf(t, u)), "922334455") {
		t.Errorf("the phone number is shown: %v", u)
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE access.user_account SET username = 'x.y'`); err == nil {
		t.Error("a user name was changed")
	}
	if _, err := s.copy.db.App.Exec(ctx, `DELETE FROM access.sign_in_try`); err == nil {
		t.Error("the history was removed")
	}
}

// with adds a header to the requests of this browser.
func (s tester) with(name, value string) tester {
	s.header = with(s.header, map[string]string{name: value})
	return s
}

func TestTooManyRequests(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	rules := s.read("/security-settings")
	s.put("/security-settings", object{"version": 1, "rules": with(rules["rules"].(object), object{"requests_a_minute": 60})}, "")
	refused := 0
	for range 130 { // the minute may change once meanwhile
		if code, _ := s.send("GET", "/me", nil, uuid.Nil); code == http.StatusTooManyRequests {
			refused++
		}
	}
	if refused == 0 {
		t.Error("130 requests in a moment were all answered")
	}
	// Another site cannot use the session.
	if code, a := s.with("Sec-Fetch-Site", "cross-site").send("POST", "/me/sign-out", nil, uuid.Nil); code != 403 || a["code"] != "other_site" {
		t.Errorf("from another site: %d %v", code, a)
	}
}

func TestLiveUpdates(t *testing.T) {
	t.Parallel()
	s := signedInWith(t, "2026-12-24", func(c *config.Config) { c.Institutions[0].Hosts = append(c.Institutions[0].Hosts, "second.test") })
	watch, stop := context.WithCancel(ctx)
	defer stop()
	for _, h := range s.app.hubs {
		go h.Listen(watch, s.in().Pool)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = s.copy.config.Hosts[0]
		s.app.Handler().ServeHTTP(w, r)
	}))
	defer server.Close()
	open := func(b tester, site string) (*websocket.Conn, int) {
		h := http.Header{"Origin": {site}, "X-Forwarded-For": {"10.0.0.7"}, "User-Agent": {"x"}}
		for name, value := range b.cookies {
			h.Add("Cookie", name+"="+value)
		}
		c, answer, err := websocket.Dial(ctx, server.URL+"/v1/live", &websocket.DialOptions{HTTPHeader: h})
		if err != nil {
			return nil, answer.StatusCode
		}
		return c, answer.StatusCode
	}
	site := "http://" + s.copy.config.Hosts[0]
	if _, code := open(s.browser(), site); code != 401 {
		t.Errorf("without a session: %d", code)
	}
	if _, code := open(s, "http://other.test"); code != 403 {
		t.Errorf("from another site: %d", code)
	}
	// Our other address counts too, when something in front wrote the first one.
	if c, code := open(s, "https://second.test"); c == nil {
		t.Errorf("from our second address: %d", code)
	} else {
		c.CloseNow()
	}
	c, _ := open(s, site)
	if c == nil {
		t.Fatal("no connection")
	}
	defer c.CloseNow()
	next := func() string {
		t.Helper()
		short, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		_, b, err := c.Read(short)
		if err != nil {
			t.Fatal(err)
		}
		var m object
		_ = json.Unmarshal(b, &m)
		return m["what"].(string)
	}
	// The first message can also be the one after the listener starts.
	time.Sleep(300 * time.Millisecond)
	hana := *s.second
	waiting := hana.alone()
	if code, a := waiting.send("PUT", "/funds/"+newID(), object{"version": 0, "name": "Donor", "status": "active"}, uuid.Must(uuid.NewV7())); code != 202 {
		t.Fatalf("a change without a second person: %d %v", code, a)
	}
	what := next()
	for what == "all" {
		what = next()
	}
	if what != "requests" { // the list to check, at once
		t.Errorf("got %q", what)
	}
	if code, a := hana.send("POST", "/users/"+s.user.String()+"/sign-out", nil, uuid.Must(uuid.NewV7())); code != 200 {
		t.Fatalf("%d %v", code, a)
	}
	what = next()
	for what == "notices" || what == "all" || what == "requests" {
		what = next()
	}
	if what != "session" {
		t.Errorf("got %q", what)
	}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, _, err := c.Read(short); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Errorf("the page stays connected: %v", err)
	}
}

func TestAlertsAboutTheSystem(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	watch := func() {
		t.Helper()
		if err := s.app.access.Watch(ctx, s.in()); err != nil {
			t.Fatal(err)
		}
	}
	watch()
	if n := s.notices(); n != "New administrator" {
		t.Errorf("without a reason: %q", n)
	}
	s.copy.db.Exec(t, `INSERT INTO platform.audit_check (last_batch, lines, problems, tries) VALUES (1, 1, '[{"batch": 1, "text": "was changed"}]', '[]')`)
	watch()
	watch()
	if n := s.notices(); n != "The audit trail was changed, New administrator" {
		t.Errorf("once: %q", n)
	}
}
