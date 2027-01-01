package query

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/testdb"
)

// On a real copy that is held back: a report never shows less than what the
// core saved before it asked.
func TestAReportWaitsForTheCopy(t *testing.T) {
	ctx := context.Background()
	where := os.Getenv("TEST_DATABASE_COPY")
	if where == "" {
		t.Fatal("TEST_DATABASE_COPY is not set; run the tests with: make test")
	}
	db := testdb.New(t)
	db.Exec(t, `CREATE TABLE sample (n int)`)
	db.Exec(t, `GRANT SELECT ON sample TO binas_app`)

	address, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	address.Host = where
	control, err := pgx.Connect(ctx, address.String())
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close(ctx)
	hold := func(sql string) {
		t.Helper()
		if _, err := control.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	defer hold(`SELECT pg_wal_replay_resume()`)

	name := "new_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	address.Path = "/" + db.Name
	pool, err := database.Open(ctx, address.String(), func(context.Context) (string, string, error) { return name, "secret", nil },
		database.Options{MaxConnections: 4, StatementTimeout: time.Minute, LockTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	i := &program.Institution{Code: "a", Pool: pool, Main: db.App}
	line := NewLine(4, time.Second)
	order := inside.ReportOrder{Query: `SELECT count(*) AS n FROM sample`, Rows: 10}

	// The other tests make databases at the same time, so the copy can be far
	// behind before this test holds it back. The wait below is only for what is
	// made here.
	var place string
	if err := db.App.QueryRow(ctx, `SELECT pg_current_wal_flush_lsn()::text`).Scan(&place); err != nil {
		t.Fatal(err)
	}
	hold(`WAIT FOR LSN '` + place + `' WITH (MODE 'standby_replay', TIMEOUT '2min')`)

	// The login and the row are made while the copy stands still.
	hold(`SELECT pg_wal_replay_pause()`)
	db.Exec(t, `CREATE ROLE `+name+` LOGIN PASSWORD 'secret' IN ROLE binas_app`)
	t.Cleanup(func() { db.Exec(t, `DROP ROLE `+name) })
	db.Exec(t, `INSERT INTO sample VALUES (1)`)
	type result struct {
		table inside.ReportTable
		err   error
	}
	done := make(chan result, 1)
	go func() {
		table, err := line.Run(ctx, i, order)
		done <- result{table, err}
	}()
	select {
	case r := <-done:
		t.Fatalf("the report did not wait: %+v", r)
	case <-time.After(1500 * time.Millisecond):
	}
	hold(`SELECT pg_wal_replay_resume()`)
	if r := <-done; r.err != nil || *r.table.Rows[0][0] != "1" {
		t.Fatalf("after the copy went on: %+v, %v", r.table, r.err)
	}

	// A copy that stays behind gives a clear answer, never old figures.
	hold(`SELECT pg_wal_replay_pause()`)
	db.Exec(t, `INSERT INTO sample VALUES (2)`)
	var no inside.Refusal
	if table, err := line.Run(ctx, i, order); !errors.As(err, &no) || no.Code != "copy_behind" {
		t.Errorf("a copy that is behind: %+v, %v", table, err)
	}
	hold(`SELECT pg_wal_replay_resume()`)

	// It really was the copy.
	if err := inCopy(ctx, i, func(tx pgx.Tx) error {
		var copied bool
		if err := tx.QueryRow(ctx, `SELECT pg_is_in_recovery()`).Scan(&copied); err != nil || !copied {
			t.Errorf("not read from the copy: %v", err)
		}
		return nil
	}); err != nil {
		t.Error(err)
	}
	// Without a copy, the database in charge answers itself.
	i.Pool = db.App
	if table, err := line.Run(ctx, i, order); err != nil || *table.Rows[0][0] != "2" {
		t.Errorf("without a copy: %+v, %v", table, err)
	}
}
