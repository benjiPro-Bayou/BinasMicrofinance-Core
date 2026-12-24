package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/migrations"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
	"binascore.local/backend/platform/vault"
)

var ctx = context.Background()

type copyOf struct {
	db     testdb.Database
	vault  testvault.Vault
	config config.Institution
	access vault.Config
}

func installed(t testing.TB, environment, date string) copyOf {
	t.Helper()
	db := testdb.New(t, migrations.Sets()[1:]...)
	v := testvault.New(t, db.Name)
	db.Install(t, Program.Name, v.Institution, environment)
	first, err := day.Parse(date)
	if err != nil {
		t.Fatal(err)
	}
	file, err := os.Open("../../../../deploy/start/ethiopia.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	begin, err := ReadStart(file)
	if err != nil {
		t.Fatal(err)
	}
	begin.Name = "Sample Microfinance"
	if err := pgx.BeginFunc(ctx, db.Owner, func(tx pgx.Tx) error {
		if _, err := personal.AddKey(ctx, tx, v.Open(t), v.DataKey); err != nil {
			return err
		}
		return Install(ctx, tx, first, begin)
	}); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	port, _ := strconv.Atoi(u.Port())
	return copyOf{db, v, config.Institution{Code: v.Institution, Hosts: []string{v.Institution + ".test"}, Database: config.Database{
		Host: u.Hostname(), Port: port, Name: db.Name, VaultRole: "core-" + v.Institution + "-app", TLS: "disable"}}, v.Config}
}

// settings of one program for some institutions. The policy of the first one
// also gets the others, as on a server that runs several.
func settings(t testing.TB, environment string, list ...copyOf) config.Config {
	t.Helper()
	c := config.Config{Environment: environment, Release: "r1", MaxConnections: 4, Vault: list[0].access}
	policies := []string{}
	for _, l := range list {
		c.Institutions = append(c.Institutions, l.config)
		policies = append(policies, "core-"+l.vault.Institution+"-app")
	}
	testvault.Call(t, "POST", "auth/approle/role/"+policies[0], map[string]any{"token_policies": policies})
	return c
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func start(t *testing.T, environment string, list ...copyOf) (*App, error) {
	return New(ctx, settings(t, environment, list...), quiet)
}

func get(t *testing.T, a *App, address string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", address, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: %s", address, w.Body)
	}
	if _, path, _ := strings.Cut(address, "/v1"); fitsAgreement("GET", path, w.Code, w.Header(), w.Body.Bytes()) != nil {
		t.Errorf("%s does not fit the agreement: %s", address, w.Body)
	}
	return w.Code, body
}

func TestEachInstitutionHasItsOwnDatabase(t *testing.T) {
	one := installed(t, "test", "2026-12-24")
	two := installed(t, "test", "2027-01-31")
	a, err := start(t, "test", one, two)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for host, want := range map[string]string{one.config.Hosts[0]: "2026-12-24", strings.ToUpper(two.config.Hosts[0]) + ":443": "2027-01-31"} {
		code, body := get(t, a, "http://"+host+"/v1/system")
		if code != 200 || body["business_date"] != want || body["environment"] != "test" {
			t.Errorf("%s: %d %v", host, code, body)
		}
	}
	if code, body := get(t, a, "http://three.test/v1/system"); code != 421 || body["code"] != "unknown_institution" {
		t.Errorf("unknown address: %d %v", code, body)
	}
	if code, body := get(t, a, "http://"+one.config.Hosts[0]+"/v1/other"); code != 404 || body["code"] != "not_found" {
		t.Errorf("unknown page: %d %v", code, body)
	}
}

func TestATestProgramRefusesLiveData(t *testing.T) {
	live := installed(t, "live", "2026-12-24")
	if _, err := start(t, "test", live); !errors.Is(err, database.ErrWrongDatabase) {
		t.Errorf("a test program opened live data: %v", err)
	}
	other := installed(t, "test", "2026-12-24")
	other.config.Code = live.config.Code
	if _, err := start(t, "test", other); !errors.Is(err, database.ErrWrongDatabase) {
		t.Errorf("the database of another institution was opened: %v", err)
	}
}

func TestReady(t *testing.T) {
	good := installed(t, "test", "2026-12-24")
	bad := installed(t, "test", "2026-12-24")
	bad.config.Database.Port = 1 // nothing answers there
	a, err := start(t, "test", good, bad)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if code, body := get(t, a, "http://x/v1/health/ready"); code != 200 || len(body["institutions"].([]any)) != 1 {
		t.Errorf("one of two is down: %d %v", code, body)
	}
	good.db.Exec(t, `DELETE FROM migrations.step WHERE set_name = 'core'`)
	time.Sleep(2100 * time.Millisecond)
	if code, _ := get(t, a, "http://x/v1/health/ready"); code != 503 {
		t.Errorf("database changes are missing: %d", code)
	}
}

func TestStoppingServerIsNotReady(t *testing.T) {
	in := installed(t, "test", "2026-12-24")
	a, err := start(t, "test", in)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if code, body := get(t, a, "http://x/v1/health/live"); code != 200 || body["release"] == "" {
		t.Errorf("the program runs: %d %v", code, body)
	}
	if code, _ := get(t, a, "http://x/v1/health/ready"); code != 200 {
		t.Errorf("before: %d", code)
	}
	a.Stop()
	if code, _ := get(t, a, "http://x/v1/health/ready"); code != 503 {
		t.Errorf("after: %d", code)
	}
	if code, _ := get(t, a, "http://"+in.config.Hosts[0]+"/v1/system"); code != 200 {
		t.Errorf("a stopping server must still finish its work: %d", code)
	}
}

// The business date must not move under a change that has already read it.
func TestDayEndWaitsForRunningChanges(t *testing.T) {
	one := installed(t, "test", "2026-12-24")
	db := one.db
	runner := change.Runner{BusinessDate: organisation.HoldBusinessDate,
		Fingerprint: func([]byte) []byte { return make([]byte, 32) }}
	number, _ := uuid.NewV7()
	free := false
	_, _, err := runner.Do(ctx, db.App, change.Request{Number: number, Action: "sample.thing.create", Kind: action.Change,
		Actor: change.Actor{Kind: change.User, ID: uuid.New()}, Approval: change.Approval{NoReason: change.ApprovalStep}},
		func(_ context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
			if c.BusinessDate.String() != "2026-12-24" {
				t.Errorf("business date %s", c.BusinessDate)
			}
			err := db.Owner.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(7310010)`).Scan(&free)
			if err != nil {
				return change.Answer{}, err
			}
			return change.Answer{Status: 200}, audit.Changed(ctx, tx, c, audit.Line{Record: "sample.thing", New: map[string]int{"x": 1}})
		})
	if err != nil {
		t.Fatal(err)
	}
	if free {
		t.Error("the day end could start in the middle of a change")
	}
}

func TestCurrencyComesFromTheDatabase(t *testing.T) {
	one := installed(t, "test", "2026-12-24")
	c, err := organisation.Currency(ctx, one.db.App, "ETB")
	if err != nil || c.Decimals() != 2 {
		t.Errorf("ETB: %+v, %v", c, err)
	}
	if _, err := organisation.Currency(ctx, one.db.App, "USD"); !errors.Is(err, money.ErrCurrency) {
		t.Errorf("a currency that is not set up: %v", err)
	}
}

// The worker signs the first batch, takes the access to the storage from the
// Vault and checks the trail.
func TestTheWorker(t *testing.T) {
	one := installed(t, "test", "2026-12-24")
	name := "core-" + one.vault.Institution
	one.config.AuditStorage = &config.Storage{Endpoint: os.Getenv("TEST_STORAGE"), Bucket: "t" + one.vault.Institution,
		Secret: name + "/audit-storage", Plain: true, KeepDays: 30}
	testvault.Call(t, "POST", "secret/data/"+name+"/audit-storage",
		map[string]any{"data": map[string]string{"access_key": "test", "secret_key": "testtest"}})
	a, err := NewWorker(ctx, settings(t, "test", one), quiet)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if err := a.MakeStorage(ctx, one.vault.Institution); err != nil {
		t.Fatal(err)
	}
	healthy := func() int {
		w := httptest.NewRecorder()
		a.Worked(w, nil)
		return w.Code
	}
	if healthy() != 503 {
		t.Error("healthy before any work was done")
	}
	short, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	go a.Work(short)
	for healthy() != 200 && short.Err() == nil {
		time.Sleep(20 * time.Millisecond)
	}
	if n := one.db.Count(t, `SELECT count(*) FROM platform.audit_check WHERE problems = '[]'`); n != 1 {
		t.Errorf("%d good checks", n)
	}
	day := time.Now().Add(48 * time.Hour)
	in := a.institutions.List[0]
	for one.db.Count(t, `SELECT count(*) FROM platform.audit_batch`) == 0 && short.Err() == nil {
		if err := a.keeper(in).Work(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.keeper(in).Day(ctx, nil, day); err != nil {
		t.Fatal(err)
	}
	if n := one.db.Count(t, `SELECT count(*) FROM platform.audit_copy`); n != 1 {
		t.Errorf("%d copies", n)
	}
}
