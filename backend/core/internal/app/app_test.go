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
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/migrations"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/testdb"
)

var ctx = context.Background()

func installed(t *testing.T, code, environment, date string) (testdb.Database, config.Institution) {
	t.Helper()
	db := testdb.New(t, migrations.Sets()[1:]...)
	db.Install(t, Program, code, environment)
	first, err := day.Parse(date)
	if err != nil {
		t.Fatal(err)
	}
	etb, err := money.NewCurrency("ETB", 2, money.HalfUp)
	if err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, db.Owner, func(tx pgx.Tx) error {
		return organisation.Install(ctx, tx, organisation.InstallationData{BusinessDate: first, BaseCurrency: etb, CurrencyName: "Ethiopian birr"})
	}); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(db.AppURL)
	password, _ := u.User.Password()
	file := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(file, []byte(password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	return db, config.Institution{Code: code, Hosts: []string{code + ".test"}, Database: config.Database{
		Host: u.Hostname(), Port: port, Name: u.Path[1:], User: u.User.Username(), PasswordFile: file, TLS: "disable"}}
}

func start(environment string, list ...config.Institution) (*App, error) {
	return New(ctx, config.Config{Environment: environment, Release: "r1", MaxConnections: 4, Institutions: list},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func get(t *testing.T, a *App, address string) (int, map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	a.Handler().ServeHTTP(w, httptest.NewRequest("GET", address, nil))
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: %s", address, w.Body)
	}
	return w.Code, body
}

func TestEachInstitutionHasItsOwnDatabase(t *testing.T) {
	_, one := installed(t, "one", "test", "2026-12-24")
	_, two := installed(t, "two", "test", "2027-01-31")
	a, err := start("test", one, two)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for host, want := range map[string]string{"one.test": "2026-12-24", "TWO.test:443": "2027-01-31"} {
		code, body := get(t, a, "http://"+host+"/v1/system")
		if code != 200 || body["business_date"] != want || body["environment"] != "test" {
			t.Errorf("%s: %d %v", host, code, body)
		}
	}
	if code, body := get(t, a, "http://three.test/v1/system"); code != 421 || body["code"] != "unknown_institution" {
		t.Errorf("unknown address: %d %v", code, body)
	}
	if code, body := get(t, a, "http://one.test/v1/other"); code != 404 || body["code"] != "not_found" {
		t.Errorf("unknown page: %d %v", code, body)
	}
}

func TestATestProgramRefusesLiveData(t *testing.T) {
	_, live := installed(t, "one", "live", "2026-12-24")
	if _, err := start("test", live); !errors.Is(err, database.ErrWrongDatabase) {
		t.Errorf("a test program opened live data: %v", err)
	}
	_, other := installed(t, "other", "test", "2026-12-24")
	other.Code = "one"
	if _, err := start("test", other); !errors.Is(err, database.ErrWrongDatabase) {
		t.Errorf("the database of another institution was opened: %v", err)
	}
}

func TestReady(t *testing.T) {
	db, good := installed(t, "good", "test", "2026-12-24")
	_, bad := installed(t, "bad", "test", "2026-12-24")
	bad.Database.Port = 1 // nothing answers there
	a, err := start("test", good, bad)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if code, body := get(t, a, "http://x/v1/health/ready"); code != 200 || len(body["institutions"].([]any)) != 1 {
		t.Errorf("one of two is down: %d %v", code, body)
	}
	db.Exec(t, `DELETE FROM migrations.step WHERE set_name = 'core'`)
	time.Sleep(2100 * time.Millisecond)
	if code, _ := get(t, a, "http://x/v1/health/ready"); code != 503 {
		t.Errorf("database changes are missing: %d", code)
	}
}

func TestStoppingServerIsNotReady(t *testing.T) {
	_, in := installed(t, "one", "test", "2026-12-24")
	a, err := start("test", in)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if code, _ := get(t, a, "http://x/v1/health/ready"); code != 200 {
		t.Errorf("before: %d", code)
	}
	a.Stop()
	if code, _ := get(t, a, "http://x/v1/health/ready"); code != 503 {
		t.Errorf("after: %d", code)
	}
	if code, _ := get(t, a, "http://one.test/v1/system"); code != 200 {
		t.Errorf("a stopping server must still finish its work: %d", code)
	}
}

// The business date must not move under a change that has already read it.
func TestDayEndWaitsForRunningChanges(t *testing.T) {
	db, _ := installed(t, "one", "test", "2026-12-24")
	runner := change.NewRunner(organisation.HoldBusinessDate)
	number, _ := uuid.NewV7()
	free := false
	_, _, err := runner.Do(ctx, db.App, change.Request{Number: number, Action: "sample.thing.create",
		Actor: change.Actor{Kind: change.User, ID: uuid.New()}, Approval: change.Approval{NoReason: change.ApprovalsNotBuilt}},
		func(_ context.Context, _ pgx.Tx, c change.Record) (change.Answer, error) {
			if c.BusinessDate.String() != "2026-12-24" {
				t.Errorf("business date %s", c.BusinessDate)
			}
			err := db.Owner.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(7310010)`).Scan(&free)
			return change.Answer{Status: 200}, err
		})
	if err != nil {
		t.Fatal(err)
	}
	if free {
		t.Error("the day end could start in the middle of a change")
	}
}

func TestCurrencyComesFromTheDatabase(t *testing.T) {
	db, _ := installed(t, "one", "test", "2026-12-24")
	c, err := organisation.Currency(ctx, db.App, "ETB")
	if err != nil || c.Decimals() != 2 {
		t.Errorf("ETB: %+v, %v", c, err)
	}
	if _, err := organisation.Currency(ctx, db.App, "USD"); !errors.Is(err, money.ErrCurrency) {
		t.Errorf("a currency that is not set up: %v", err)
	}
}
