package audit_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/storage"
	"binascore.local/backend/platform/testdb"
	"binascore.local/backend/platform/testvault"
	"binascore.local/backend/platform/vault"
)

var ctx = context.Background()

type trail struct {
	db     testdb.Database
	client *vault.Client
	sign   audit.Signer
	keys   vault.PublicKeys
	bucket *storage.Bucket
}

func setup(t *testing.T) trail {
	t.Helper()
	db, v := testdb.New(t), testvault.New(t, "")
	c := v.Open(t)
	keys, err := c.PublicKeys(ctx, v.AuditKey)
	if err != nil {
		t.Fatal(err)
	}
	bucket, err := storage.Open(storage.Config{Endpoint: os.Getenv("TEST_STORAGE"), Bucket: "t" + uuid.NewString(),
		AccessKey: "test", SecretKey: "testtest", Plain: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := bucket.MakeLocked(ctx); err != nil {
		t.Fatal(err)
	}
	return trail{db, c, func(ctx context.Context, b []byte) (string, error) { return c.Sign(ctx, v.AuditKey, b) }, keys, bucket}
}

// batch closes the lines made so far. Another test can hold them back for a
// moment, because the oldest transaction counts for the whole server.
func (s trail) batch(t *testing.T, lines int64) *audit.Batch {
	t.Helper()
	var got int64
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		b, err := audit.CloseBatch(ctx, s.db.App, s.sign)
		if err != nil {
			t.Fatal(err)
		}
		if b != nil {
			if got += b.Lines; got == lines {
				return b
			}
		}
	}
	t.Fatalf("%d lines in batches, want %d", got, lines)
	return nil
}

func (s trail) check(t *testing.T) []audit.Problem {
	t.Helper()
	r, err := audit.Check(ctx, s.db.App, s.keys, func(audit.Batch) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return r.Problems
}

func all(problems []audit.Problem) string {
	b, _ := json.Marshal(problems)
	return string(b)
}

// Criterion A10.8: the trail shows who, what and when with the values before
// and after, and no plain personal data gets in.
func TestALineShowsTheValuesBeforeAndAfter(t *testing.T) {
	s := setup(t)
	who, office, record := uuid.New(), uuid.New(), uuid.New()
	date, _ := day.Parse("2026-12-24")
	runner := change.Runner{BusinessDate: func(context.Context, pgx.Tx) (day.Date, error) { return date, nil },
		Fingerprint: func(b []byte) []byte { return make([]byte, 32) }, MoneyAllowed: func() error { return nil }}
	do := func(old, new any) error {
		n, _ := uuid.NewV7()
		_, _, err := runner.Do(ctx, s.db.App, change.Request{Number: n, Action: "sample.branch.change", Kind: action.Change,
			Actor:    change.Actor{Kind: change.User, ID: who, Origin: "10.0.0.7"},
			Approval: change.Approval{NoReason: change.ApprovalsNotBuilt}},
			func(ctx context.Context, tx pgx.Tx, c change.Record) (change.Answer, error) {
				return change.Answer{Status: 200}, audit.Changed(ctx, tx, c, audit.Line{
					Record: "sample.branch", ID: record, Office: office, Old: old, New: new})
			})
		return err
	}
	if err := do(map[string]string{"name": "Bole"}, map[string]string{"name": "Bole 2"}); err != nil {
		t.Fatal(err)
	}
	var gotWho, gotOffice uuid.UUID
	var origin, before, after string
	if err := s.db.App.QueryRow(ctx, `SELECT actor_id, office_id, origin, old_values->>'name', new_values->>'name'
		FROM platform.audit_line WHERE record_id = $1`, record).Scan(&gotWho, &gotOffice, &origin, &before, &after); err != nil {
		t.Fatal(err)
	}
	if gotWho != who || gotOffice != office || origin != "10.0.0.7" || before != "Bole" || after != "Bole 2" {
		t.Errorf("line: %s %s %s %s %s", gotWho, gotOffice, origin, before, after)
	}
	if err := do(nil, map[string]any{"phone": personal.New("+251911234567")}); err == nil {
		t.Error("a plain phone number was saved")
	}
	if err := do(nil, nil); err == nil {
		t.Error("a change without values was saved")
	}
	if err := audit.Noted(ctx, s.db.App, audit.Look, "sample.branch.look", change.Actor{Kind: change.User, ID: who},
		audit.Line{Record: "sample.branch", ID: record}); err != nil {
		t.Error(err)
	}
	if n := s.db.Count(t, `SELECT count(*) FROM platform.audit_line`); n != 2 {
		t.Errorf("%d lines", n)
	}
}

// Criterion A10.10: somebody who changes the trail in the database is found,
// even as the administrator of the database who removed every protection.
func TestTamperingIsFound(t *testing.T) {
	const free = `SET session_replication_role = replica;`
	for name, c := range map[string]struct{ sql, want string }{
		"nothing":      {"", ""},
		"value":        {`UPDATE platform.audit_line SET new_values = '{"x": 2}' WHERE change_id = $1`, `"batch":2,"text":"a line was changed"`},
		"who":          {`UPDATE platform.audit_line SET actor_id = gen_random_uuid() WHERE change_id = $1`, "a line was changed"},
		"line removed": {`DELETE FROM platform.audit_line WHERE change_id = $1`, "has 1 lines, but had 2"},
		"line slipped in": {`INSERT INTO platform.audit_line (transaction_id, kind, action, actor_kind, actor_id, record_type)
			SELECT transaction_id, 'look', 'a.b.c', 'user', gen_random_uuid(), 'a.b' FROM platform.audit_line WHERE change_id = $1`, "has 3 lines, but had 2"},
		"batch rewritten": {`UPDATE platform.audit_batch SET lines_hash = sha256('x') WHERE number = 2 AND $1::uuid IS NOT NULL`, "was changed"},
		"batch removed":   {`DELETE FROM platform.audit_batch WHERE number = 2 AND $1::uuid IS NOT NULL`, "batches 2 to 2 are missing"},
		"signature":       {`UPDATE platform.audit_batch SET signature = (SELECT signature FROM platform.audit_batch WHERE number = 1) WHERE number = 2 AND $1::uuid IS NOT NULL`, "the signature is wrong"},
	} {
		t.Run(name, func(t *testing.T) {
			s := setup(t)
			s.db.Change(t)
			s.batch(t, 1)
			// One transaction, so that both lines are always in one batch.
			s.db.Exec(t, `BEGIN`)
			id := s.db.Change(t)
			if err := audit.Noted(ctx, s.db.Owner, audit.Refused, "a.b.c", change.Actor{Kind: change.User, ID: uuid.New()}, audit.Line{Record: "a.b"}); err != nil {
				t.Fatal(err)
			}
			s.db.Exec(t, `COMMIT`)
			s.batch(t, 2)
			s.db.Change(t)
			s.batch(t, 1)
			if c.sql != "" {
				s.db.Exec(t, free)
				s.db.Exec(t, c.sql, id)
			}
			got := all(s.check(t))
			if c.want == "" && got != "null" || !strings.Contains(got, c.want) {
				t.Errorf("found %s, want %q", got, c.want)
			}
		})
	}
}

func TestTheProgramCannotChangeTheTrail(t *testing.T) {
	s := setup(t)
	since := time.Now().Add(-time.Second)
	s.db.Change(t)
	s.batch(t, 1)
	for _, sql := range []string{
		`UPDATE platform.audit_line SET actor_id = gen_random_uuid()`,
		`DELETE FROM platform.audit_line`,
		`TRUNCATE platform.audit_line`,
		`DELETE FROM platform.audit_batch`,
		`UPDATE platform.audit_check SET problems = '[]'`,
		`DELETE FROM platform.data_key`,
		`INSERT INTO platform.audit_line (recorded_at, kind, action, actor_kind, actor_id, record_type)
			VALUES ('2020-01-01', 'look', 'a.b.c', 'user', gen_random_uuid(), 'a.b')`,
	} {
		if _, err := s.db.App.Exec(ctx, sql); database.Code(err) != "42501" {
			t.Errorf("%s: %v", sql, err)
		}
		if _, err := s.db.Owner.Exec(ctx, sql); err == nil && !strings.HasPrefix(sql, "INSERT") {
			t.Errorf("the owner: %s", sql)
		}
	}
	// The tries are undone completely, but the server wrote them down.
	var tries []audit.Try
	for range 50 { // the log is written a moment later
		var err error
		if tries, err = audit.FindTries(ctx, s.db.App, since); err != nil {
			t.Fatal(err)
		}
		if len(tries) >= 12 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	text, _ := json.Marshal(tries)
	if len(tries) < 12 || !strings.Contains(string(text), "test_app") || !strings.Contains(string(text), "postgres") {
		t.Errorf("found %d tries: %s", len(tries), text)
	}
}

func (s trail) keeper(log io.Writer) audit.Keeper {
	return audit.Keeper{Pool: s.db.App, Sign: s.sign, KeepDays: 30,
		Keys:    func(context.Context) (audit.Verifier, error) { return s.keys, nil },
		Storage: func(context.Context) (*storage.Bucket, error) { return s.bucket, nil },
		Log:     slog.New(slog.NewTextHandler(log, nil))}
}

func TestTheDailyCopy(t *testing.T) {
	s := setup(t)
	s.db.Change(t)
	s.batch(t, 1)
	s.db.Change(t)
	s.db.Change(t)
	s.batch(t, 2)
	var log bytes.Buffer
	keeper := s.keeper(&log)
	if err := keeper.Day(ctx, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if s.db.Count(t, `SELECT count(*) FROM platform.audit_copy`) != 0 {
		t.Error("today was copied before it ended")
	}
	tomorrow := time.Now().Add(24 * time.Hour)
	for range 2 { // the second time there is nothing to do
		if err := keeper.Day(ctx, nil, tomorrow); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(log.String(), "alert") {
		t.Errorf("alert: %s", &log)
	}
	var f storage.File
	if err := s.db.App.QueryRow(ctx, `SELECT object, version, sha256, locked_until FROM platform.audit_copy`).
		Scan(&f.Name, &f.Version, &f.SHA256, &f.LockedUntil); err != nil {
		t.Fatal(err)
	}
	if f.LockedUntil.Before(time.Now().Add(29 * 24 * time.Hour)) {
		t.Errorf("locked until %s", f.LockedUntil)
	}
	// The copy proves itself without the database.
	var content bytes.Buffer
	if err := s.bucket.Read(ctx, f, &content); err != nil {
		t.Fatal(err)
	}
	first, last, lines, err := audit.CheckCopy(bytes.NewReader(content.Bytes()), s.keys)
	if err != nil || first.Number != 1 || lines != 3 {
		t.Errorf("copy: %d to %d, %d lines, %v", first.Number, last.Number, lines, err)
	}

	// The administrator cuts off the end of the trail, with all notes about it.
	s.db.Exec(t, `SET session_replication_role = replica`)
	s.db.Exec(t, `DELETE FROM platform.audit_copy`)
	s.db.Exec(t, `DELETE FROM platform.audit_batch`)
	s.db.Exec(t, `DELETE FROM platform.audit_line`)
	if p := s.check(t); p != nil {
		t.Errorf("the chain alone cannot see this: %s", all(p))
	}
	log.Reset()
	if err := keeper.Day(ctx, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "audit_changed") || !strings.Contains(log.String(), "does not know it") {
		t.Errorf("not found: %s", &log)
	}
}

func TestTheKeeperWorksOnceADay(t *testing.T) {
	s := setup(t)
	s.db.Change(t)
	keeper := s.keeper(io.Discard)
	done := make(chan error)
	for range 4 { // four servers in the same minute
		go func() { done <- keeper.Work(ctx) }()
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if err := keeper.Work(ctx); err != nil {
		t.Error(err)
	}
	if n := s.db.Count(t, `SELECT count(*) FROM platform.audit_check`); n != 1 {
		t.Errorf("%d checks", n)
	}
	if n := s.db.Count(t, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`); n != 0 {
		t.Errorf("%d locks are left", n)
	}
}
