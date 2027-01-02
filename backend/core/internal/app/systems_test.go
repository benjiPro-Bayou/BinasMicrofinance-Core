package app

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"
)

// newKey is what a page of the portal does to make a key.
func newKey() (id, key, print string) {
	n := uuid.Must(uuid.NewV7())
	raw := sha256.Sum256(n[:])
	secret := base64.RawURLEncoding.EncodeToString(raw[:])
	sum := sha256.Sum256([]byte(secret))
	return n.String(), "binas_" + hex.EncodeToString(n[:]) + "_" + secret, hex.EncodeToString(sum[:])
}

func inDays(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format(time.DateOnly) }

func (s tester) systemForm(name string, change object) object {
	s.t.Helper()
	return with(object{"version": 0, "username": name, "name": "Payroll", "purpose": "Sends the salaries every month", "office_id": s.top(), "responsible_id": s.user.String(),
		"networks": []string{"10.0.0.0/8"}, "requests_a_minute": 6000, "starts_on": "2020-01-01", "status": "active"}, change)
}

// otherSystem adds a system with roles and a key, and gives it as a tester.
func (s tester) otherSystem(name string, change object, roles ...any) (id string, asks tester) {
	s.t.Helper()
	id = newID()
	s.put("/systems/"+id, s.systemForm(name, change), "")
	s.put("/users/"+id+"/roles", object{"version": 1, "roles": roles}, "")
	number, key, print := newKey()
	s.put("/systems/"+id+"/keys/"+number, object{"fingerprint": print, "ends_on": inDays(300)}, "")
	return id, s.withKey(id, key)
}

func (s tester) withKey(id, key string) tester {
	b := s.browser().alone().with("Authorization", "Bearer "+key)
	b.user = uuid.MustParse(id)
	return b
}

func TestOtherSystems(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	third := s.third("sara.alemu")
	s.put("/roles/"+newID(), with(roleForm, object{"name": "Fund keeper", "offices": "all"}), "")
	s.cells("", [3]string{"Fund keeper", "organisation.fund.save", "both"}, [3]string{"Fund keeper", "access.user.save", "both"},
		[3]string{"Fund keeper", "secrets.secret.save", "both"})

	id, payroll := s.otherSystem("payroll", nil, s.as("Fund keeper"))

	// Only the services of its roles, and nothing of a person.
	payroll.read("/funds")
	payroll.refused("/offices", "not_allowed")
	payroll.refused("/users", "not_allowed") // the role has it, but never for a system
	payroll.refused("/secrets", "not_allowed")
	payroll.refused("/me", "not_allowed")
	payroll.refused("/me/notices", "not_allowed")
	if code, a := payroll.sendOnly("POST", "/me/sign-out", nil, uuid.Nil); code != 403 {
		t.Errorf("sign out: %d %v", code, a)
	}

	// What it asks to change waits, and it hears what became of it.
	path, form := payroll.fund("Water fund")
	request := payroll.waits("PUT", path, form)
	if r := payroll.read("/requests/" + request)["request"].(object); r["state"] != "waiting" || r["maker"] != "Payroll (system)" {
		t.Errorf("its request: %v", r)
	}
	if code, a := payroll.answer(request, "approve", ""); code != 403 || a["code"] != "not_allowed" {
		t.Errorf("a system says yes: %d %v", code, a)
	}
	// Who answers for it and who made the key could be the maker.
	s.says(request, "approve", "", 409, "own_request")
	third.says(request, "approve", "", 200, "approved")
	if r := payroll.read("/requests/" + request)["request"].(object); r["state"] != "approved" {
		t.Errorf("after the yes: %v", r)
	}
	if !slices.ContainsFunc(payroll.items("/funds"), func(f any) bool { return f.(object)["name"] == "Water fund" }) {
		t.Error("the fund is not there")
	}
	var actor uuid.UUID
	if err := s.copy.db.App.QueryRow(ctx, `SELECT actor_id FROM platform.audit_line WHERE record_type = 'organisation.fund' ORDER BY id DESC LIMIT 1`).Scan(&actor); err != nil || actor != payroll.user {
		t.Errorf("the audit trail names %s: %v", actor, err)
	}

	// A system is not among the users, and nobody treats it like one.
	if text := fmt.Sprint(s.items("/users")); strings.Contains(text, "payroll") {
		t.Error("the system is in the list of users")
	}
	if code, a := s.sendOnly("GET", "/users/"+id, nil, uuid.Nil); code != 409 || a["code"] != "another_system" {
		t.Errorf("as a user: %d %v", code, a)
	}
	if code, a := s.sendOnly("POST", "/users/"+id+"/reset", object{"checked": "call"}, uuid.Must(uuid.NewV7())); a["code"] != "another_system" {
		t.Errorf("a password for a system: %d %v", code, a)
	}
	if code, a := s.sendOnly("PUT", "/emergency-access/"+newID(), object{"user_id": id, "action": "organisation.office.save", "hours": 2, "why": "A test of this"}, uuid.Must(uuid.NewV7())); a["code"] != "user_not_active" {
		t.Errorf("emergency access: %d %v", code, a)
	}
	b := s.browser()
	b.ask("POST", "/sign-in", object{"username": "payroll", "password": goodPassword}, "sign_in_wrong")
	if a := b.ask("POST", "/password/forgotten", object{"username": "payroll"}, ""); a["test_code"] != nil {
		t.Error("a system gets a code for a password")
	}

	// The list and the page.
	list := s.items("/systems")
	if len(list) != 1 || list[0].(object)["state"] != "active" || list[0].(object)["last_used"] == nil || fmt.Sprint(list[0].(object)["roles"]) != "[Fund keeper]" {
		t.Errorf("list: %v", list)
	}
	one := s.read("/systems/" + id)
	key := one["keys"].([]any)[0].(object)
	if key["state"] != "works" || key["last_at"] == nil || len(key["fingerprint"].(string)) != 8 {
		t.Errorf("key: %v", key)
	}
	if fmt.Sprint(one["version"]) != "2" {
		t.Errorf("version: %v", one["version"])
	}

	// A waiting request ends with the last key: perhaps a thief asked.
	path, form = payroll.fund("Stolen fund")
	request = payroll.waits("PUT", path, form)
	if code, a := s.sendOnly("POST", "/systems/"+id+"/keys/"+key["id"].(string)+"/stop", nil, uuid.Must(uuid.NewV7())); code != 200 {
		t.Fatalf("stop: %d %v", code, a)
	}
	payroll.ask("GET", "/funds", nil, "key_wrong")
	third.says(request, "approve", "", 409, "maker_lost_right")
	if a := s.read("/systems/" + id); a["state"] != "new" || a["keys"].([]any)[0].(object)["state"] != "stopped" {
		t.Errorf("after the stop: %v", a)
	}
	if n := third.numbers("to_check"); n == "0" {
		t.Error("nobody looks at the stop")
	}
}

func TestKeysOfOtherSystems(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	id := newID()
	path := "/systems/" + id
	s.put(path, s.systemForm("credit-bureau", object{"networks": []string{"nonsense"}}), "network_wrong")
	s.put(path, s.systemForm("credit-bureau", object{"networks": []string{"0.0.0.0/0"}}), "network_all")
	s.put(path, s.systemForm("abel.desta", nil), "username_taken")
	s.put(path, s.systemForm("credit-bureau", object{"responsible_id": newID()}), "user_not_active")
	s.put(path, s.systemForm("credit-bureau", object{"requests_a_minute": 3, "networks": []string{" 10.0.0.7 ", "10.0.0.7/32", "192.168.4.0/24"}}), "")
	if a := s.read(path); fmt.Sprint(a["networks"]) != "[10.0.0.7 192.168.4.0/24]" || a["state"] != "new" {
		t.Errorf("saved: %v", a)
	}
	// Another system does not answer for a system, and a person never becomes one.
	s.put("/systems/"+newID(), s.systemForm("second", object{"responsible_id": id}), "user_not_active")
	if code, a := s.sendOnly("PUT", "/systems/"+s.user.String(), s.systemForm("abel.desta", object{"version": 1}), uuid.Must(uuid.NewV7())); code != 404 {
		t.Errorf("a person as a system: %d %v", code, a)
	}
	s.put("/users/"+id+"/roles", object{"version": 1, "roles": []any{s.as("Auditor")}}, "")

	number, key, print := newKey()
	address := path + "/keys/" + number
	s.put(address, object{"fingerprint": print, "ends_on": inDays(-1)}, "date_past")
	s.put(address, object{"fingerprint": print, "ends_on": inDays(500)}, "key_long")
	s.put(address, object{"fingerprint": "abc", "ends_on": inDays(5)}, "field_wrong")

	// The key works only after the second person agreed.
	bureau := s.withKey(id, key)
	request := s.waits("PUT", address, object{"fingerprint": print, "ends_on": inDays(5)})
	bureau.ask("GET", "/funds", nil, "key_wrong")
	s.second.says(request, "approve", "", 200, "approved")
	bureau.read("/funds")
	if text := fmt.Sprint(s.read("/requests/" + request)); strings.Contains(text, key[40:]) || strings.Contains(text, print) {
		t.Error("the request shows the key")
	}

	// Wrong in one sign, half, or of somebody else.
	for _, wrong := range []string{key[:len(key)-1] + "x", key[:50], "binas_", "", number} {
		s.withKey(id, wrong).ask("GET", "/funds", nil, map[bool]string{true: "not_signed_in", false: "key_wrong"}[wrong == ""])
	}
	// The key counts and not the session next to it.
	s.with("Authorization", "Bearer "+key+"x").ask("GET", "/funds", nil, "key_wrong")

	// From another network it is refused, and that is in the audit trail.
	far := bureau
	far.origin = "10.0.0.8"
	far.refused("/funds", "network_not_allowed")
	if n := len(s.items("/audit-trail?kind=refused&record_id=" + id)); n != 1 {
		t.Errorf("%d refusals in the audit trail", n)
	}

	// Three requests in a minute, of which two are used.
	bureau.send("GET", "/funds", nil, uuid.Nil)
	if code, a := bureau.send("GET", "/funds", nil, uuid.Nil); code != http.StatusTooManyRequests && time.Now().Second() > 5 {
		t.Errorf("the fourth request: %d %v", code, a)
	}

	// Two keys for the change to a new one, and no third.
	second, _, print := newKey()
	s.put(path+"/keys/"+second, object{"fingerprint": print, "ends_on": inDays(300)}, "")
	last, _, print := newKey()
	s.put(path+"/keys/"+last, object{"fingerprint": print, "ends_on": inDays(300)}, "keys_enough")
	s.ask("POST", address+"/stop", nil, "request_number_missing")
	if code, a := s.sendOnly("POST", address+"/stop", nil, uuid.Must(uuid.NewV7())); code != 200 {
		t.Errorf("stop: %d %v", code, a)
	}
	if code, a := s.sendOnly("POST", address+"/stop", nil, uuid.Must(uuid.NewV7())); a["code"] != "key_stopped" {
		t.Errorf("stop twice: %d %v", code, a)
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE access.system_key SET ended_at = NULL, ended_by = NULL WHERE id = $1`, number); err == nil {
		t.Error("a stopped key works again")
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE access.user_account SET kind = 'person' WHERE id = $1`, id); err == nil {
		t.Error("a system became a person")
	}

	// Switched off, nothing works any more.
	third, key, print := newKey()
	s.put(path+"/keys/"+third, object{"fingerprint": print, "ends_on": inDays(300)}, "")
	s.put(path, s.systemForm("credit-bureau", object{"version": 2, "status": "disabled"}), "")
	s.withKey(id, key).ask("GET", "/funds", nil, "key_wrong")
}

func TestAKeyThatEnds(t *testing.T) {
	t.Parallel()
	s := withMessages(t, "2026-12-24", true)
	testSenders(s)
	id := newID()
	s.put("/systems/"+id, s.systemForm("payroll", nil), "")
	number, _, print := newKey()
	s.put("/systems/"+id+"/keys/"+number, object{"fingerprint": print, "ends_on": inDays(10)}, "")
	for range 2 { // told once
		if err := s.app.access.Watch(ctx, s.in()); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Count(s.notices(), "A key ends soon"); got != 1 {
		t.Errorf("told %d times: %s", got, s.notices())
	}
}

// sample is a value that the agreement allows.
func sample(s *openapi3.Schema) string {
	switch {
	case len(s.Enum) > 0:
		return fmt.Sprint(s.Enum[0])
	case s.Type.Is("integer"):
		return "1"
	case s.Type.Is("boolean"):
		return "true"
	case s.Format == "date":
		return "2026-12-01"
	case s.Pattern == "^[A-Z]{2}$":
		return "ET"
	case s.Pattern == "^[A-Z]{3}$":
		return "ETB"
	case s.Format == "uuid":
		return newID()
	}
	return "nothing"
}

// What the documentation of a system says is what it can do: every operation
// in it answers, every other one is refused (A11.6).
func TestAgreementOfASystem(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-24")
	id, bureau := s.otherSystem("credit-bureau", nil, s.as("Back office"))
	mine := s.read("/systems/" + id + "/agreement")
	text, err := json.Marshal(mine)
	if err != nil {
		t.Fatal(err)
	}
	d, err := openapi3.NewLoader().LoadFromData(text)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Validate(ctx); err != nil {
		t.Error(err)
	}
	if d.Servers[0].URL != "https://"+s.copy.config.Hosts[0]+"/v1" {
		t.Errorf("address: %s", d.Servers[0].URL)
	}
	whole, err := agreed()
	if err != nil {
		t.Fatal(err)
	}
	in, out := 0, 0
	for path, p := range whole.Paths.Map() {
		for method, o := range p.Operations() {
			if o.Security != nil && len(*o.Security) == 0 {
				continue
			}
			inside := d.Paths.Value(path) != nil && d.Paths.Value(path).GetOperation(method) != nil
			address := path
			for _, x := range append(slices.Clone(p.Parameters), o.Parameters...) {
				switch {
				case x.Value.In == "path":
					address = strings.ReplaceAll(address, "{"+x.Value.Name+"}", sample(x.Value.Schema.Value))
				case x.Value.In == "query" && x.Value.Required:
					sign := "?"
					if strings.Contains(address, "?") {
						sign = "&"
					}
					address += sign + x.Value.Name + "=" + sample(x.Value.Schema.Value)
				}
			}
			var body any
			if o.RequestBody != nil {
				body = object{}
			}
			code, a := bureau.with("Proof-Code", "123456").sendOnly(method, address, body, uuid.Must(uuid.NewV7()))
			refused := code == 403 && a["code"] == "not_allowed"
			// The doors of people who did not sign in yet.
			guest := strings.HasPrefix(path, "/sign-in") || strings.HasPrefix(path, "/password") || path == "/field-challenge" || path == "/field-enter"
			if guest {
				refused = true
			}
			if code == 401 && !guest {
				t.Errorf("%s %s: %v", method, address, a)
			}
			if inside == refused {
				t.Errorf("%s %s: in the agreement %v, but %d %v", method, path, inside, code, a)
			}
			if inside {
				in++
			} else {
				out++
			}
		}
	}
	if in < 40 || out < 100 {
		t.Errorf("%d operations inside, %d outside", in, out)
	}
	if strings.Contains(string(text), "/users") || strings.Contains(string(text), "UserFull") {
		t.Error("the agreement tells about services that are not allowed")
	}
}
