package database_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/testdb"
)

var ctx = context.Background()

func files(content map[string]string) database.Set {
	fs := fstest.MapFS{}
	for name, sql := range content {
		fs[name] = &fstest.MapFile{Data: []byte(sql)}
	}
	return database.Set{Name: "sample", Files: fs}
}

func TestMigrate(t *testing.T) {
	db := testdb.New(t)
	first := map[string]string{"0001_a.sql": `CREATE TABLE a (x int)`}
	run := func(content map[string]string) (int, error) {
		return database.Migrate(ctx, db.Owner, database.PlatformSet(), files(content))
	}
	if n, err := run(first); n != 1 || err != nil {
		t.Fatalf("first run: %d, %v", n, err)
	}
	if n, err := run(first); n != 0 || err != nil {
		t.Fatalf("second run: %d, %v", n, err)
	}

	if _, err := run(map[string]string{"0001_a.sql": `CREATE TABLE a (x bigint)`}); !errors.Is(err, database.ErrFileChanged) {
		t.Errorf("an edited file: %v", err)
	}
	if _, err := run(map[string]string{"0001_a.sql": first["0001_a.sql"], "0003_c.sql": ``}); err == nil {
		t.Error("a missing number was accepted")
	}

	// A step that fails halfway leaves nothing behind.
	broken := map[string]string{"0001_a.sql": first["0001_a.sql"], "0002_b.sql": `CREATE TABLE b (x int); SELECT 1/0`}
	if n, err := run(broken); err == nil || n != 0 {
		t.Errorf("broken step: %d, %v", n, err)
	}
	if db.Count(t, `SELECT count(*) FROM pg_tables WHERE tablename = 'b'`) != 0 {
		t.Error("half of a broken step was saved")
	}

	missing, err := database.Missing(ctx, db.App, database.PlatformSet(), files(broken))
	if err != nil || missing != 1 {
		t.Errorf("Missing: %d, %v", missing, err)
	}
	// Going back to an older release: the database has more steps than the program.
	missing, err = database.Missing(ctx, db.App, database.PlatformSet())
	if err != nil || missing != 0 {
		t.Errorf("Missing for an older release: %d, %v", missing, err)
	}
}

func TestInstallationIsChecked(t *testing.T) {
	db := testdb.New(t)
	want := database.Installation{Program: "core", Institution: "sample", Environment: "test"}
	if err := database.CheckInstallation(ctx, db.App, want); err == nil {
		t.Error("an empty database was accepted")
	}
	db.Install(t, "core", "sample", "live")
	if err := database.CheckInstallation(ctx, db.App, want); !errors.Is(err, database.ErrWrongDatabase) {
		t.Errorf("a test program on live data: %v", err)
	}
	if _, err := db.Owner.Exec(ctx, `UPDATE platform.installation SET environment = 'test'`); err == nil {
		t.Error("a live database could be renamed to a test database")
	}
}

func TestAmountDomainNeverRounds(t *testing.T) {
	db := testdb.New(t)
	for text, ok := range map[string]bool{
		"0.000001": true, "-999999999999999999.999999": true,
		"0.0000001": false, "1000000000000000000": false, "NaN": false, "Infinity": false, "-Infinity": false,
	} {
		_, err := db.App.Exec(ctx, `SELECT CAST(CAST($1 AS text) AS platform.amount)`, text)
		if (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestProgramCannotRewriteHistory(t *testing.T) {
	db := testdb.New(t)
	db.Change(t)
	for _, sql := range []string{
		`UPDATE platform.change SET business_date = '2020-01-01'`,
		`DELETE FROM platform.change`,
		`TRUNCATE platform.change CASCADE`,
		`UPDATE platform.audit_line SET new_values = '{}'`,
		`DELETE FROM platform.audit_line`,
		`TRUNCATE platform.audit_line`,
	} {
		if _, err := db.App.Exec(ctx, sql); database.Code(err) != "42501" {
			t.Errorf("the program: %s: %v", sql, err)
		}
		if _, err := db.Owner.Exec(ctx, sql); database.Code(err) != "42501" {
			t.Errorf("the owner: %s: %v", sql, err)
		}
	}
	for _, sql := range []string{
		`CREATE TABLE platform.x (y int)`,
		`DELETE FROM platform.event`,
		`UPDATE platform.event SET payload = '{}'`,
		`INSERT INTO platform.change (recorded_at, request_number, action, actor_kind, actor_id, business_date, no_approval_reason)
			VALUES (now(), uuidv7(), 'a.b.c', 'system', gen_random_uuid(), '2026-12-24', 'installation')`,
		`INSERT INTO platform.installation (program, institution, environment) VALUES ('core', 'other', 'test')`,
	} {
		if _, err := db.App.Exec(ctx, sql); database.Code(err) != "42501" {
			t.Errorf("the program: %s: %v", sql, err)
		}
	}
}

func TestEveryChangeNamesItsApproval(t *testing.T) {
	db := testdb.New(t)
	insert := `INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, approval_id, no_approval_reason)
		VALUES (uuidv7(), 'a.b.c', 'user', gen_random_uuid(), '2026-12-24', $1, $2)`
	approval := "018f0000-0000-7000-8000-000000000001"
	reason, other := "installation", "because"
	cases := []struct {
		name             string
		approval, reason *string
		ok               bool
	}{
		{"neither", nil, nil, false}, {"both", &approval, &reason, false}, {"unknown reason", nil, &other, false},
		{"approval", &approval, nil, true}, {"known reason", nil, &reason, true},
	}
	for _, c := range cases {
		tx, err := db.App.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, insert, c.approval, c.reason)
		tx.Rollback(ctx)
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestPartsAreReadyAhead(t *testing.T) {
	db := testdb.New(t)
	if n := db.Count(t, `SELECT min(later_parts) FROM platform.parts_left`); n < 2 {
		t.Errorf("only %d later parts", n)
	}
	var made int
	if err := db.App.QueryRow(ctx, `SELECT platform.add_parts(120)`).Scan(&made); err != nil || made != 0 {
		t.Errorf("second run made %d, %v", made, err)
	}
	if err := db.App.QueryRow(ctx, `SELECT platform.add_parts(200)`).Scan(&made); err != nil || made == 0 {
		t.Errorf("more days ahead made %d, %v", made, err)
	}
	// No gap and no overlap from 40 days ago to 200 days ahead.
	if n := db.Count(t, `SELECT count(*) FROM generate_series(now() - interval '40 days', now() + interval '200 days', interval '1 hour') h
		WHERE (SELECT count(*) FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
			WHERE i.inhparent = 'platform.request'::regclass
			AND to_date(right(c.relname, 8), 'YYYYMMDD') <= (h AT TIME ZONE 'UTC')
			AND to_date(right(c.relname, 8), 'YYYYMMDD') + 7 > (h AT TIME ZONE 'UTC')) <> 1`); n != 0 {
		t.Errorf("%d hours have no part or two parts", n)
	}
}

func TestOpenDoesNotShowThePassword(t *testing.T) {
	_, err := database.Open(ctx, "postgres://user:very-secret@host:notaport/db", nil, database.Options{})
	if err == nil || strings.Contains(err.Error(), "very-secret") {
		t.Errorf("got %v", err)
	}
}

func TestNoChangeWithoutAuditLine(t *testing.T) {
	db := testdb.New(t)
	_, err := db.App.Exec(ctx, `INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, no_approval_reason)
		VALUES (uuidv7(), 'a.b.c', 'system', gen_random_uuid(), '2026-12-24', 'installation')`)
	if database.Code(err) != "23000" {
		t.Errorf("got %v", err)
	}
}

// Criterion A10.8: records go only after their legal time.
func TestRecordsStayForTheirLegalTime(t *testing.T) {
	db := testdb.New(t)
	for _, sql := range []string{
		`UPDATE platform.split_table SET keep_days = 365 WHERE name = 'platform.audit_line'`,
		`UPDATE platform.split_table SET keep_days = 30 WHERE name = 'platform.request'`,
	} {
		if _, err := db.Owner.Exec(ctx, sql); err == nil {
			t.Errorf("a time below the law was accepted: %s", sql)
		}
	}
	// One part of requests that is long over, one that is not.
	db.Exec(t, `CREATE TABLE platform.request_20260105 PARTITION OF platform.request
		FOR VALUES FROM (platform.first_key_of('2026-01-05Z')) TO (platform.first_key_of('2026-01-12Z'))`)
	db.Exec(t, `CREATE TABLE platform.audit_line_20230101 PARTITION OF platform.audit_line
		FOR VALUES FROM (platform.first_key_of('2023-01-01Z')) TO (platform.first_key_of('2023-02-01Z'))`)
	db.Exec(t, `UPDATE platform.split_table SET keep_days = 1827 WHERE name = 'platform.audit_line'`)
	before := db.Count(t, `SELECT count(*) FROM pg_inherits`)
	var removed string
	if err := db.App.QueryRow(ctx, `SELECT string_agg(r, ',') FROM platform.remove_old_parts() r`).Scan(&removed); err != nil {
		t.Fatal(err)
	}
	if removed != "platform.request_20260105" || db.Count(t, `SELECT count(*) FROM pg_inherits WHERE inhparent = 'platform.audit_line'::regclass`) == 0 {
		t.Errorf("removed %q of %d", removed, before)
	}
}
