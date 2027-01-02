package app

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/day"
)

// tester is one browser of somebody who signed in the way everybody does.
type tester struct {
	t       testing.TB
	app     *App
	copy    copyOf
	user    uuid.UUID
	cookies map[string]string
	appKey  string
	codes   []string // recovery codes
	header  map[string]string
	door    string // what stands before /v1: the entry of the field app
	origin  string // network address, 10.0.0.7 when empty
	// second says yes to what this one asks. Without it, a change waits.
	second *tester
}

// alone is the same person, whose changes wait for somebody.
func (s tester) alone() tester { s.second = nil; return s }

func signedIn(t testing.TB, date string) tester {
	t.Helper()
	return signedInWith(t, date, func(*config.Config) {})
}

// signedInWith has the first administrator, with an authenticator app, because
// most tests run without the message program.
func signedInWith(t testing.TB, date string, adapt func(*config.Config)) tester {
	t.Helper()
	c := installed(t, "test", date)
	cfg := settings(t, "test", c)
	adapt(&cfg)
	a, err := New(ctx, cfg, slog.New(slog.NewTextHandler(t.Output(), &slog.HandlerOptions{Level: slog.LevelError})))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	s, hana := administrator(t, a, c, "abel.desta", "0911234567"), administrator(t, a, c, "hana.tesfaye", "0911765432")
	s.second = &hana
	hana.second = new(tester)
	*hana.second = s.alone()
	// Tests ask faster than people.
	rules := s.read("/security-settings")
	s.put("/security-settings", object{"version": 0, "rules": with(rules["rules"].(object), object{"requests_a_minute": 6000, "wrong_a_minute": 1000})}, "")
	return s
}

const goodPassword = "Correct-horse-7-battery"

// administrator goes the whole way of one of the first two administrators.
func administrator(t testing.TB, a *App, c copyOf, name, phone string) tester {
	t.Helper()
	first, last, _ := strings.Cut(name, ".")
	given, err := a.AddFirstAdministrator(ctx, c.config.Code, access.First{Username: name, FirstName: first, LastName: last,
		Email: name + "@binas.test", Phone: phone, App: true})
	if err != nil {
		t.Fatal(err)
	}
	s := tester{t: t, app: a, copy: c, cookies: map[string]string{}, appKey: given.AppKey}
	s.ask("POST", "/password/new", object{"username": name, "code": given.Code, "password": goodPassword}, "")
	if step := s.ask("POST", "/sign-in", object{"username": name, "password": goodPassword}, ""); step["step"] != "code" || step["by"] != "app" {
		t.Fatalf("after the password: %v", step)
	}
	if step := s.ask("POST", "/sign-in/code", object{"code": appCode(t, given.AppKey, 0)}, ""); step["step"] != "setup" {
		t.Fatalf("after the first code: %v", step)
	}
	for _, code := range s.ask("POST", "/me/recovery-codes", object{}, "")["codes"].([]any) {
		s.codes = append(s.codes, code.(string))
	}
	me := s.read("/me")
	if me["step"] != "open" || me["username"] != name {
		t.Fatalf("after the setup: %v", me)
	}
	s.user = uuid.MustParse(me["id"].(string))
	return s
}

// ask sends without a request number and expects a code: "" for success.
func (s tester) ask(method, path string, body any, expected string) object {
	s.t.Helper()
	code, a := s.send(method, path, body, uuid.Nil)
	got, _ := a["code"].(string)
	if got != expected || (expected == "") != (code == 200) {
		s.t.Fatalf("%s %s: %d %v, expected %q", method, path, code, a, expected)
	}
	return a
}

// appCode is an authenticator app, written after RFC 6238.
func appCode(t testing.TB, key string, step int64) string {
	t.Helper()
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(key)
	if err != nil {
		t.Fatal(err)
	}
	h := hmac.New(sha1.New, secret)
	var at [8]byte
	binary.BigEndian.PutUint64(at[:], uint64(time.Now().Unix()/30+step))
	h.Write(at[:])
	sum := h.Sum(nil)
	from := sum[19] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[from:])&0x7fffffff)%1_000_000)
}

type object = map[string]any

// send also gets the yes of the second person, if one is needed.
func (s tester) send(method, path string, body any, number uuid.UUID) (int, object) {
	s.t.Helper()
	code, a := s.sendOnly(method, path, body, number)
	if code != http.StatusAccepted || s.second == nil {
		return code, a
	}
	id := a["request_id"].(string)
	code, a = s.second.answer(id, "approve", "")
	a["sent"] = a["code_sent"]
	if code != http.StatusOK {
		return code, a
	}
	var text string
	if err := s.copy.db.App.QueryRow(ctx, `SELECT q.answer_body FROM platform.request q JOIN platform.change c ON c.id = q.change_id WHERE c.approval_id = $1`, id).Scan(&text); err != nil {
		s.t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(text), &a); err != nil {
		s.t.Fatal(err)
	}
	return code, a
}

func (s tester) answer(request, answer, reason string) (int, object) {
	s.t.Helper()
	body := object{"answer": answer}
	if reason != "" {
		body["reason"] = reason
	}
	return s.sendOnly("POST", "/requests/"+request+"/answer", body, uuid.Must(uuid.NewV7()))
}

func (s tester) sendOnly(method, path string, body any, number uuid.UUID) (int, object) {
	s.t.Helper()
	content := ""
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		content = string(b)
	}
	r := httptest.NewRequest(method, "http://"+s.copy.config.Hosts[0]+s.door+"/v1"+path, strings.NewReader(content))
	if number != uuid.Nil {
		r.Header.Set("Request-Number", number.String())
	}
	r.Header.Set("X-Forwarded-For", cmp.Or(s.origin, "10.0.0.7"))
	r.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0) Chrome/150.0 Safari/537.36")
	for name, value := range s.header {
		r.Header.Set(name, value)
	}
	for name, value := range s.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	s.app.Handler().ServeHTTP(w, r)
	if t := w.Header().Get(fieldToken); t != "" {
		s.header[fieldToken] = t
	}
	for _, c := range w.Result().Cookies() {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" {
			s.t.Errorf("the cookie %s is not protected: %v", c.Name, c)
		}
		if s.cookies[c.Name] = c.Value; c.MaxAge < 0 {
			delete(s.cookies, c.Name)
		}
	}
	if err := fitsAgreement(method, path, w.Code, w.Header(), w.Body.Bytes()); err != nil {
		s.t.Errorf("%s %s: %d does not fit the agreement: %v", method, path, w.Code, err)
	}
	var answer object
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
		s.t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	return w.Code, answer
}

func (s tester) read(path string) object {
	s.t.Helper()
	code, a := s.send("GET", path, nil, uuid.Nil)
	if code != 200 {
		s.t.Fatalf("GET %s: %d %v", path, code, a)
	}
	return a
}

func (s tester) items(path string) []any { s.t.Helper(); return s.read(path)["items"].([]any) }

// put saves and expects a code: "" for success.
func (s tester) put(path string, body object, expected string) object {
	s.t.Helper()
	code, a := s.send("PUT", path, body, uuid.Must(uuid.NewV7()))
	got, _ := a["code"].(string)
	if got != expected || (expected == "") != (code == 200) {
		s.t.Errorf("PUT %s: %d %v, expected %q", path, code, a, expected)
	}
	return a
}

func (s tester) level(name string) string {
	s.t.Helper()
	for _, l := range s.items("/levels") {
		if l := l.(object); l["name"] == name {
			return l["id"].(string)
		}
	}
	s.t.Fatalf("no level %s", name)
	return ""
}

func (s tester) top() string {
	s.t.Helper()
	return s.items("/offices?search=head")[0].(object)["id"].(string)
}

func jsonOf(t testing.TB, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func (s tester) office(name, code, level, parent string) string {
	s.t.Helper()
	id := newID()
	s.put("/offices/"+id, object{"version": 0, "name": name, "external_id": code, "level_id": s.level(level),
		"parent_id": parent, "country_code": "ET", "opened_on": "2020-01-01", "details": object{}}, "")
	return id
}

func with[V any](o, change map[string]V) map[string]V {
	n := map[string]V{}
	for k, v := range o {
		n[k] = v
	}
	for k, v := range change {
		n[k] = v
	}
	return n
}

// moveBusinessDate jumps, which the database refuses outside of tests.
func (s tester) moveBusinessDate(date string) {
	s.t.Helper()
	s.copy.db.Exec(s.t, `ALTER TABLE organisation.business_date DISABLE TRIGGER next_day_only`)
	s.copy.db.Exec(s.t, `UPDATE organisation.business_date SET date = $1`, date)
	s.copy.db.Exec(s.t, `ALTER TABLE organisation.business_date ENABLE TRIGGER next_day_only`)
}

func names(list []any) string {
	var n []string
	for _, i := range list {
		n = append(n, i.(object)["name"].(string))
	}
	return strings.Join(n, ", ")
}

func TestNobodyWithoutSignIn(t *testing.T) {
	c := installed(t, "test", "2026-12-24")
	a, err := start(t, "test", c)
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"/v1/offices", "/v1/employees", "/v1/currencies", "/v1/countries", "/v1/institution"} {
		if code, answer := get(t, a, "http://"+c.config.Hosts[0]+address); code != 401 {
			t.Errorf("%s without a user: %d %v", address, code, answer)
		}
	}
}

func TestDistrictsAndBranches(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	top := s.top()
	east, south := s.office("East district", "D-EA", "District", top), s.office("South district", "D-SO", "District", top)
	adama := s.office("Adama", "ADM", "Branch", east)
	s.office("Hawassa", "HWS", "Branch", south)

	if got := names(s.items("/offices?below=" + east)); got != "Adama, East district" {
		t.Errorf("the East district has %q", got)
	}
	if got := names(s.items("/offices?search=district+ea")); got != "East district" {
		t.Errorf("searching found %q", got)
	}
	if o := s.read("/offices/" + east); fmt.Sprint(o["offices_below"]) != "1" || o["belongs_to"].(object)["name"] != "Head office" {
		t.Errorf("East district: %v", o)
	}

	form := object{"version": 0, "name": "X", "external_id": "X", "level_id": s.level("Branch"), "parent_id": east,
		"country_code": "ET", "opened_on": "2020-01-01", "details": object{}}
	for expected, change := range map[string]object{
		"code_used":          {"external_id": "adm"},
		"parent_level":       {"parent_id": adama},
		"one_at_the_top":     {"level_id": s.level("Head office")},
		"country_not_active": {"country_code": "KE"},
		"date_too_late":      {"opened_on": "2026-12-25"},
		"field_missing":      {"name": "   "},
		"field_wrong":        {"name": strings.Repeat("x", 81)},
		"hours_wrong":        {"details": object{"services": []object{{"name": "Teller", "open": true, "opens": "16:00", "closes": "08:00"}}}},
		"map_form":           {"details": object{"latitude": "91"}},
	} {
		s.put("/offices/"+newID(), with(form, change), expected)
	}
	s.put("/offices/"+uuid.NewString(), form, "id_form")

	// The move starts on its date, and yesterday keeps the old district.
	s.put("/offices/"+adama+"/move", object{"version": 1, "parent_id": south, "from": "2026-12-24"}, "date_too_early")
	s.put("/offices/"+adama+"/move", object{"version": 1, "parent_id": south, "from": "2027-01-01"}, "")
	s.put("/offices/"+adama+"/move", object{"version": 1, "parent_id": south, "from": "2027-01-02"}, "changed_meanwhile")
	if got := names(s.items("/offices?below=" + south)); got != "Hawassa, South district" {
		t.Errorf("before the date the South district has %q", got)
	}
	s.moveBusinessDate("2027-01-01")
	if got := names(s.items("/offices?below=" + south)); got != "Adama, Hawassa, South district" {
		t.Errorf("on the date the South district has %q", got)
	}
	if n := s.copy.db.Count(t, `SELECT count(*) FROM organisation.office_and_below($1, '2026-12-31') WHERE office_id = $2`, east, adama); n != 1 {
		t.Error("a report of the day before must show the old district")
	}
	if places := s.read("/offices/" + adama)["places"].([]any); len(places) != 2 {
		t.Errorf("places: %v", places)
	}

	// Not even the program can change a place that has started.
	if _, err := s.copy.db.App.Exec(ctx, `DELETE FROM organisation.office_place WHERE office_id = $1`, adama); err == nil {
		t.Error("a place of the past was removed")
	}
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE organisation.office_place SET parent_id = $1`, top); err == nil {
		t.Error("a place was rewritten")
	}

	s.put("/offices/"+south+"/closing", object{"version": 1}, "offices_below")
	s.put("/offices/"+east+"/closing", object{"version": 1}, "")
	s.put("/offices/"+newID(), with(form, object{"parent_id": east}), "parent_level")
	s.put("/offices/"+newID(), with(form, object{"parent_id": south, "external_id": "D-EA"}), "code_used")
	s.put("/offices/"+top+"/closing", object{"version": 1}, "top_stays")
}

func TestAPlannedMoveCanBeTakenBack(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	east, south := s.office("East", "EA", "District", s.top()), s.office("South", "SO", "District", s.top())
	adama := s.office("Adama", "ADM", "Branch", east)
	s.put("/offices/"+adama+"/move", object{"version": 1, "parent_id": south, "from": "2027-01-01"}, "")
	// An office that will come later also counts.
	s.put("/offices/"+south+"/closing", object{"version": 1}, "offices_below")
	s.put("/offices/"+adama+"/move", object{"version": 2, "parent_id": east, "from": "2027-01-01"}, "")
	if places := s.read("/offices/" + adama)["places"].([]any); len(places) != 1 {
		t.Errorf("places: %v", places)
	}
	s.put("/offices/"+south+"/closing", object{"version": 1}, "")
}

func TestLevelsCanBeRenamedAndAdded(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	east := s.office("East", "EA", "District", s.top())
	branch := s.office("Adama", "ADM", "Branch", east)
	s.put("/levels/"+s.level("District"), object{"version": 1, "name": "Area", "position": 2, "holds_clients": false}, "")
	s.put("/levels/"+newID(), object{"version": 0, "name": "Sub branch", "position": 4, "holds_clients": true}, "")
	s.put("/levels/"+newID(), object{"version": 0, "name": "Region", "position": 2, "holds_clients": false}, "")
	if got := names(s.items("/levels")); got != "Head office, Region, Area, Branch, Sub branch" {
		t.Errorf("levels: %s", got)
	}
	s.office("Adama market", "ADM-1", "Sub branch", branch)
	region := s.office("Oromia", "R-OR", "Region", s.top())
	s.put("/offices/"+east+"/move", object{"version": 1, "parent_id": region, "from": "2026-12-25"}, "")
	s.moveBusinessDate("2026-12-25")
	if got := names(s.items("/offices?below=" + region)); got != "Adama, Adama market, East, Oromia" {
		t.Errorf("below the region: %s", got)
	}
	s.put("/levels/"+newID(), object{"version": 0, "name": "Branch", "position": 2, "holds_clients": false}, "name_used")
	s.put("/levels/"+newID(), object{"version": 0, "name": "Above", "position": 1, "holds_clients": false}, "position_wrong")
	s.put("/levels/"+s.level("Area"), object{"version": 2, "name": "Area", "position": 4, "holds_clients": false}, "position_stays")
	if _, err := s.copy.db.App.Exec(ctx, `UPDATE organisation.level SET position = 21 - position`); err == nil {
		t.Error("the database let the order of the levels turn around")
	}
}

// Criterion A5.2: a new country and currency without a new version of the
// software, and an office takes the rules of its country.
func TestANewCountryAndCurrency(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	et := s.items("/countries")[0].(object)
	rules := with(et["rules"].(object), object{"time_zone": "Africa/Nairobi", "calendar": "gregorian", "year_start": "01-01",
		"phone_code": "254", "working_days": []bool{true, true, true, true, true, false, false}, "day_off": "previous_working_day"})
	kenya := object{"version": 0, "name": "Kenya", "base_currency": "KES", "status": "active", "rules": rules}
	shilling := object{"version": 0, "name": "Kenya shilling", "symbol": "KSh", "decimals": 2, "rounding": "half_even",
		"cash_step": "1", "uses": []string{"savings", "loans"}, "notes": []string{"1000", "500", "0.50"}, "status": "draft"}

	s.put("/countries/KE", kenya, "currency_not_active")
	s.put("/currencies/KES", shilling, "")
	s.put("/countries/KE", kenya, "currency_not_active")
	s.put("/currencies/KES", with(shilling, object{"version": 1, "status": "active", "decimals": 0, "notes": []string{"1000"}}), "")
	s.put("/currencies/KES", with(shilling, object{"version": 2, "status": "active"}), "currency_in_use")
	s.put("/countries/KE", kenya, "")
	s.put("/currencies/KES", with(shilling, object{"version": 2, "status": "inactive", "decimals": 0, "notes": []string{}}), "currency_is_base")
	for expected, change := range map[string]object{
		"time_zone_unknown": {"time_zone": "Africa/Nowhere"},
		"no_working_day":    {"working_days": []bool{false, false, false, false, false, false, false}},
		"day_wrong":         {"year_start": "02-30"},
		"one_default":       {"languages": []object{}},
		"field_wrong":       {"calendar": "lunar"},
	} {
		s.put("/countries/KE", with(kenya, object{"version": 1, "rules": with(rules, change)}), expected)
	}

	nairobi := newID()
	s.put("/offices/"+nairobi, object{"version": 0, "name": "Nairobi", "external_id": "NBO", "level_id": s.level("District"),
		"parent_id": s.top(), "country_code": "KE", "opened_on": "2026-12-24", "details": object{}}, "")
	s.put("/countries/KE", with(kenya, object{"version": 1, "base_currency": "ETB"}), "base_currency_stays")
	s.put("/countries/KE", with(kenya, object{"version": 1, "status": "draft"}), "country_in_use")

	addis := s.office("Addis Ababa", "D-AA", "District", s.top())
	from, _ := day.Parse("2026-12-24")
	saturday, _ := day.Parse("2026-12-26")
	for office, expected := range map[string]string{addis: "2026-12-26", nairobi: "2026-12-25"} {
		c, err := organisation.ReadCalendar(ctx, s.copy.db.App, uuid.MustParse(office), from)
		if err != nil {
			t.Fatal(err)
		}
		if due, _, err := c.Due(saturday); err != nil || due.String() != expected {
			t.Errorf("a payment of Saturday is due on %s (%v), expected %s", due, err, expected)
		}
	}
	// A phone number is read in the form of the country of the office.
	id := newID()
	s.put("/employees/"+id, object{"version": 0, "first_name": "Sample", "last_name": "Person", "office_id": nairobi, "loan_officer": false,
		"mobile": "0712 345 678", "joined_on": "2026-12-01", "status": "active"}, "")
	if got := names2(s.items("/employees?search=%2B254712345678")); got != "Sample Person" {
		t.Errorf("found by phone: %q", got)
	}
}

func names2(list []any) string {
	var n []string
	for _, i := range list {
		n = append(n, i.(object)["first_name"].(string)+" "+i.(object)["last_name"].(string))
	}
	return strings.Join(n, ", ")
}

func TestHolidays(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	east, south := s.office("East", "EA", "District", s.top()), s.office("South", "SO", "District", s.top())
	adama := s.office("Adama", "ADM", "Branch", east)
	holiday := object{"version": 0, "name": "Holiday for all", "description": "", "first_day": "2027-01-07", "last_day": "2027-01-09",
		"moves_to": "next_working_day", "office_id": s.top(), "status": "active"}
	s.put("/holidays/"+newID(), holiday, "")
	s.put("/holidays/"+newID(), with(holiday, object{"name": "Market day", "first_day": "2027-01-18", "last_day": "2027-01-18",
		"moves_to": "next_installment", "office_id": east}), "")
	s.put("/holidays/"+newID(), with(holiday, object{"name": "Move", "first_day": "2027-02-02", "last_day": "2027-02-02",
		"moves_to": "chosen_date", "chosen_date": "2027-02-07", "office_id": adama}), "")
	s.put("/holidays/"+newID(), with(holiday, object{"moves_to": "chosen_date"}), "chosen_date_wrong")
	s.put("/holidays/"+newID(), with(holiday, object{"last_day": "2027-01-06"}), "days_wrong")

	from, _ := day.Parse("2026-12-24")
	for _, c := range []struct {
		office, day, due string
		withNext         bool
	}{
		{adama, "2027-01-06", "2027-01-06", false},
		{adama, "2027-01-07", "2027-01-11", false}, // Thursday to Saturday off, then a Sunday
		{south, "2027-01-08", "2027-01-11", false},
		{adama, "2027-01-18", "2027-01-18", true},
		{south, "2027-01-18", "2027-01-18", false},
		{adama, "2027-02-02", "2027-02-08", false}, // the chosen date is a Sunday
		{south, "2027-02-02", "2027-02-02", false},
	} {
		calendar, err := organisation.ReadCalendar(ctx, s.copy.db.App, uuid.MustParse(c.office), from)
		if err != nil {
			t.Fatal(err)
		}
		d, _ := day.Parse(c.day)
		if due, next, err := calendar.Due(d); err != nil || due.String() != c.due || next != c.withNext {
			t.Errorf("%s falls due on %s (%v, %v), expected %s", c.day, due, next, err, c.due)
		}
	}
	first := s.read("/holidays?limit=2")
	second := s.read("/holidays?limit=2&cursor=" + first["next"].(string))
	if len(first["items"].([]any)) != 2 || names(second["items"].([]any)) != "Move" || second["next"] != nil {
		t.Errorf("pages: %v then %v", first, second)
	}
}

func TestStaff(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	bole := s.office("Bole", "BLE", "District", s.top())
	id := newID()
	form := object{"version": 0, "first_name": "Selam", "last_name": "Bekele", "office_id": bole, "loan_officer": true,
		"mobile": "0911 234 567", "joined_on": "2023-02-01", "status": "active"}
	s.put("/employees/"+id, form, "")
	s.put("/employees/"+newID(), with(form, object{"mobile": "123"}), "phone_form")

	e := s.read("/employees/" + id)
	if e["mobile"] != "+••••••••4567" {
		t.Errorf("the number shows as %v", e["mobile"])
	}
	for _, search := range []string{"bek+sel", "0911234567", "%2B251911234567"} {
		if got := names2(s.items("/employees?search=" + search)); got != "Selam Bekele" {
			t.Errorf("%s found %q", search, got)
		}
	}
	// Without the field the number stays, and it is nowhere in plain form.
	edit := with(form, object{"version": 1, "last_name": "Bekele Tola"})
	delete(edit, "mobile")
	s.put("/employees/"+id, edit, "")
	if got := names2(s.items("/employees?search=0911234567")); got != "Selam Bekele Tola" {
		t.Errorf("after an edit without the number: %q", got)
	}
	if n := s.copy.db.Count(t, `
		SELECT (SELECT count(*) FROM organisation.employee e WHERE e::text LIKE '%911234567%')
			+ (SELECT count(*) FROM platform.audit_line l WHERE l::text LIKE '%911234567%')
			+ (SELECT count(*) FROM platform.request r WHERE r::text LIKE '%911234567%')`); n != 0 {
		t.Errorf("the phone number is in plain form in %d rows", n)
	}

	s.put("/offices/"+bole+"/closing", object{"version": 1}, "staff_left")
	office := object{"version": 1, "name": "Bole", "external_id": "BLE", "level_id": s.level("District"), "country_code": "ET",
		"opened_on": "2020-01-01", "details": object{}, "manager_id": id}
	s.put("/offices/"+bole, office, "")
	s.put("/employees/"+id, with(edit, object{"version": 2, "status": "inactive"}), "is_manager")
	if m := s.read("/offices/" + bole)["manager"].(object); m["name"] != "Selam Bekele Tola" {
		t.Errorf("manager: %v", m)
	}
}

func TestTaxesKeepTheirPast(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	form := object{"version": 0, "rules": object{"interest_tax": "5", "pension_staff": "7", "pension_company": "11",
		"income_bands": []object{{"above": "0", "rate": "0"}, {"above": "2000", "rate": "15"}}}}
	s.put("/countries/ET/taxes/2026-01-01", form, "")
	s.put("/countries/ET/taxes/2026-01-01", with(form, object{"version": 1}), "date_too_early")
	s.put("/countries/ET/taxes/2026-12-24", form, "date_too_early")
	s.put("/countries/ET/taxes/2027-07-08", form, "")
	s.put("/countries/ET/taxes/2027-07-09", with(form, object{"rules": with(form["rules"].(object), object{"interest_tax": "101"})}), "percent_wrong")
	s.put("/countries/ET/taxes/2027-07-09", with(form, object{"rules": with(form["rules"].(object), object{
		"income_bands": []object{{"above": "10", "rate": "0"}}})}), "bands_wrong")
	if n := len(s.items("/countries/ET/taxes")); n != 2 {
		t.Errorf("%d tax tables", n)
	}
}

func TestOtherLists(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	fund := object{"version": 0, "name": "Own capital", "external_id": "OWN", "status": "active"}
	id := newID()
	s.put("/funds/"+id, fund, "")
	s.put("/funds/"+newID(), with(fund, object{"name": "own CAPITAL", "external_id": "O2"}), "name_used")
	s.put("/funds/"+id, with(fund, object{"version": 1, "status": "inactive"}), "")
	s.put("/funds/"+id, with(fund, object{"version": 1}), "changed_meanwhile")
	s.put("/payment-types/"+newID(), object{"version": 0, "code": "csh", "name": "Cash 2", "description": "", "is_cash": true, "position": 9, "status": "active"}, "code_used")
	s.put("/payment-types/"+newID(), object{"version": 0, "code": "CARD", "name": "Card", "description": "", "is_cash": false, "position": 9, "status": "active"}, "")
	if got := names(s.items("/payment-types")); got != "Cash, Bank transfer, Mobile money, Cheque, Card" {
		t.Errorf("payment types: %s", got)
	}
	s.put("/settings/transactions_on_holidays", object{"version": 0, "on": true}, "")
	s.put("/settings/transactions_on_holidays", object{"version": 0, "on": true}, "changed_meanwhile")
	s.put("/settings/maker_checker", object{"version": 0, "on": false}, "setting_fixed")
	s.put("/settings/something", object{"version": 0, "on": false}, "not_found")
	if on, err := organisation.SettingIsOn(ctx, s.copy.db.App, organisation.TransactionsOnHolidays); err != nil || !on {
		t.Errorf("the switch is %v (%v)", on, err)
	}
	s.put("/institution", object{"version": 1, "name": "Another name", "group_currency": "ETB"}, "")
	s.put("/institution", object{"version": 2, "name": "Another name", "group_currency": "USD"}, "currency_not_active")
}

func TestEveryChangeIsOnTheTrailOnce(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	path, number := "/offices/"+newID(), uuid.Must(uuid.NewV7())
	form := object{"version": 0, "name": "East", "external_id": "EA", "level_id": s.level("District"), "parent_id": s.top(),
		"country_code": "ET", "opened_on": "2020-01-01", "details": object{}}
	var wait sync.WaitGroup
	for range 5 {
		wait.Go(func() {
			if code, a := s.send("PUT", path, form, number); code != 200 || fmt.Sprint(a["version"]) != "1" {
				t.Errorf("%d %v", code, a)
			}
		})
	}
	wait.Wait()
	if n := s.copy.db.Count(t, `SELECT count(*) FROM platform.audit_line
		WHERE action = 'organisation.office.save' AND actor_id = $1 AND origin = '10.0.0.7' AND new_values->>'name' = 'East' AND old_values IS NULL`, s.user); n != 1 {
		t.Errorf("%d audit lines for one change", n)
	}
	if code, a := s.send("PUT", path, form, uuid.Nil); code != 400 || a["code"] != "request_number_missing" {
		t.Errorf("without a number: %d %v", code, a)
	}
}

// 800 branches and 10,000 staff, read page by page.
func TestTheWholeInstitution(t *testing.T) {
	s := signedIn(t, "2026-12-24")
	fill(t, s, 800, 10_000)
	seen, cursor, pages := map[string]bool{}, "", 0
	for {
		a := s.read("/offices?limit=200" + cursor)
		if fmt.Sprint(a["count"]) != "841" {
			t.Fatalf("count: %v", a["count"])
		}
		for _, o := range a["items"].([]any) {
			seen[o.(object)["id"].(string)] = true
		}
		pages++
		if a["next"] == nil {
			break
		}
		cursor = "&cursor=" + a["next"].(string)
	}
	if len(seen) != 841 || pages != 5 {
		t.Errorf("%d offices on %d pages", len(seen), pages)
	}
	if a := s.read("/employees?search=person"); fmt.Sprint(a["count"]) != "1001" {
		t.Errorf("staff are counted to %v", a["count"])
	}
	if a := s.read("/employees?search=person+9999"); fmt.Sprint(a["count"]) != "1" {
		t.Errorf("one of 10,000: %v", a["count"])
	}
}

// fill adds 40 districts with branches and staff, straight into the tables.
func fill(t testing.TB, s tester, branches, staff int) {
	t.Helper()
	if err := pgx.BeginFunc(ctx, s.copy.db.Owner, func(tx pgx.Tx) error {
		var c uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT change_id FROM organisation.institution`).Scan(&c); err != nil {
			return err
		}
		for _, sql := range []string{
			`INSERT INTO organisation.office (id, level_id, country_code, name, external_id, opened_on, change_id)
				SELECT uuidv7(), l.id, 'ET', 'District ' || lpad(n::text, 2, '0'), 'D-' || n, '2020-01-01', $1
				FROM generate_series(1, 40) n, organisation.level l WHERE l.position = 2`,
			`INSERT INTO organisation.office (id, level_id, country_code, name, external_id, opened_on, change_id)
				SELECT uuidv7(), l.id, 'ET', 'Branch ' || lpad(n::text, 3, '0'), 'B-' || n, '2020-01-01', $1
				FROM generate_series(1, ` + fmt.Sprint(branches) + `) n, organisation.level l WHERE l.position = 3`,
			`INSERT INTO organisation.office_place (office_id, from_date, parent_id, change_id)
				SELECT o.id, '1900-01-01', p.id, $1 FROM organisation.office o JOIN organisation.office p
				ON p.external_id = CASE WHEN o.external_id LIKE 'D-%' THEN 'HO' ELSE 'D-' || (substr(o.external_id, 3)::int % 40 + 1) END
				WHERE o.external_id <> 'HO'`,
			`INSERT INTO organisation.employee (id, office_id, first_name, last_name, loan_officer, joined_on, status, change_id)
				SELECT uuidv7(), o.id, 'Person', lpad(n::text, 5, '0'), n % 3 = 0, '2024-01-01', 'active', $1
				FROM generate_series(1, ` + fmt.Sprint(staff) + `) n JOIN organisation.office o ON o.external_id = 'B-' || (n % ` + fmt.Sprint(branches) + ` + 1)`,
		} {
			if _, err := tx.Exec(ctx, sql, c); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.copy.db.Exec(t, `ANALYZE`)
}

// TestScreens serves the core with two administrators for the browser tests of
// the portal. It is part of the tests, so no program that is released has it.
// The portal is reached through this server, as it is through the entry.
func TestScreens(t *testing.T) {
	listen := os.Getenv("SCREENS_LISTEN")
	if listen == "" {
		return // only the browser tests ask for it
	}
	s := withMessages(t, "2026-12-20", true, func(c *config.Config) { withReports(t, c); keepFiles(t, &c.Institutions[0]) })
	testSenders(s)
	fill(t, s, 800, 200)
	if err := s.app.makeFilePlaces(ctx, s.in()); err != nil {
		t.Fatal(err)
	}
	s.useNames(sanctionsList, watched())
	s.copy.db.Exec(t, `UPDATE organisation.office SET name = 'Bole', external_id = 'BLE' WHERE external_id = 'B-1'`)
	s.lateLoans(map[string]string{"Birke": "Chaltu", "Lomi": "Genet"})
	// One night, so that the screens of the jobs show something.
	if err := (books{tester: s}).engine("2026-12-23T21:31:00Z", jobs.Step{}).Work(ctx, s.in().Pool); err != nil {
		t.Fatal(err)
	}
	// Two for each kind of screen, because one of them approves what the other one asks. The tests sign in through the portal.
	for _, name := range []string{"computer.screen", "phone.screen", "computer.second", "phone.second"} {
		_, code := s.newUser(name, object{"roles": []any{s.as("Administrator"), s.as("Compliance officer")}})
		s.begin(name, code)
	}
	// Amounts that the limits of a client allow. The second rule waits only for the client of one test.
	s.copy.db.Exec(t, `UPDATE monitoring.rule SET amount = 40000 WHERE rule IN ('in_and_out', 'large_cash')`)
	s.copy.db.Exec(t, `UPDATE monitoring.rule SET amount = 40000, active = true WHERE rule = 'hold_fast'`)
	looksEvery = time.Second
	go s.app.runMonitoring(t.Context(), s.in())
	s.provisionSamples()
	s.partnerSamples()
	if app := os.Getenv("SCREENS_CLIENT"); app != "" { // the program behind the app of the clients
		s.beside("client", app)
	}
	go s.app.runPayments(t.Context(), s.in())
	go s.app.runAliases(t.Context(), s.in())
	go s.app.Watch(t.Context())
	go s.app.runImports(t.Context(), s.in())
	go s.app.runSecrets(t.Context(), s.in())
	go s.app.runClients(t.Context(), s.in())
	go s.app.runMessages(t.Context(), s.in())
	s.copy.db.Exec(t, `INSERT INTO bulk.rule (sms_price, currency, per_minute, change_id, version) SELECT 0.25, 'ETB', 6000, change_id, 1 FROM organisation.office LIMIT 1`)
	go s.app.runBulk(t.Context(), s.in())
	go s.app.runReports(t.Context(), s.in())
	host := s.copy.config.Hosts[0]
	phones := s.phoneSamples()
	server := &http.Server{Addr: listen, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/test/partner-brings" {
			s.bringsSample(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/v1/test/rides") {
			s.rides(w, r)
			return
		}
		if r.URL.Path == "/v1/test/phone" {
			phones(w, r)
			return
		}
		r.Host = host
		if r.Header.Get("Origin") != "" {
			r.Header.Set("Origin", "https://"+host)
		}
		s.app.Handler().ServeHTTP(w, r)
	})}
	go func() { <-t.Context().Done(); server.Close() }()
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

// Pages with sums start with the currency of the institution, also for those
// who have no right for the settings of the institution.
func TestEverybodyWithReportsKnowsTheCurrency(t *testing.T) {
	s, branch := withStaff(t, "2026-12-24")
	for _, role := range []string{"Branch manager", "Accountant", "Loan officer", "Credit committee"} {
		name := "sees." + strings.ToLower(strings.ReplaceAll(role, " ", "."))
		_, code := s.newUser(name, object{"office_id": branch, "roles": []any{s.as(role, object{"office_id": branch})}})
		if got := s.begin(name, code).read("/currencies")["base"]; got != "ETB" {
			t.Errorf("%s: the currency of the institution is %v", role, got)
		}
	}
}
