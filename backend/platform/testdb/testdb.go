// Package testdb gives each test its own real PostgreSQL database. There is
// no stand in for the database in this project: without TEST_DATABASE_URL a
// test that needs it fails, it is never left out quietly.
package testdb

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/platform/database"
)

// Database is empty but complete: all steps ran, nothing is installed.
type Database struct {
	// Owner may do everything in this database.
	Owner *pgx.Conn
	// App has only the rights of the running program.
	App    *pgxpool.Pool
	AppURL string
}

// New makes a database, runs the steps as its owner and opens it the way the
// program does.
func New(t testing.TB, sets ...database.Set) Database {
	t.Helper()
	ctx := context.Background()
	admin := os.Getenv("TEST_DATABASE_URL")
	if admin == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run the tests with: make test")
	}
	root, err := pgx.Connect(ctx, admin)
	check(t, err)
	name := "t_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	for _, sql := range []string{
		`SELECT pg_advisory_lock(7310099)`,
		`DO $$ BEGIN
			IF to_regrole('binas_app') IS NULL THEN CREATE ROLE binas_app NOLOGIN; END IF;
			IF to_regrole('test_app') IS NULL THEN CREATE ROLE test_app LOGIN PASSWORD 'test_app' IN ROLE binas_app; END IF;
		END $$`,
		`SELECT pg_advisory_unlock(7310099)`,
		`CREATE DATABASE ` + name,
	} {
		_, err = root.Exec(ctx, sql)
		check(t, err)
	}
	t.Cleanup(func() {
		_, err := root.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`)
		if err != nil {
			t.Error(err)
		}
		root.Close(ctx)
	})

	u, err := url.Parse(admin)
	check(t, err)
	u.Path = "/" + name
	owner, err := pgx.Connect(ctx, u.String())
	check(t, err)
	t.Cleanup(func() { owner.Close(ctx) })
	_, err = database.Migrate(ctx, owner, append([]database.Set{database.PlatformSet()}, sets...)...)
	check(t, err)

	u.User = url.UserPassword("test_app", "test_app")
	app, err := database.Open(ctx, u.String(), database.Options{
		MaxConnections: 20, StatementTimeout: 20 * time.Second, LockTimeout: 10 * time.Second,
	})
	check(t, err)
	t.Cleanup(app.Close)
	return Database{Owner: owner, App: app, AppURL: u.String()}
}

// Install marks the database as the test copy of one institution.
func (d Database) Install(t testing.TB, program, institution, environment string) {
	t.Helper()
	d.Exec(t, `INSERT INTO platform.installation (program, institution, environment) VALUES ($1, $2, $3)`,
		program, institution, environment)
}

// Exec runs SQL as the owner.
func (d Database) Exec(t testing.TB, sql string, args ...any) {
	t.Helper()
	if _, err := d.Owner.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// Count reads one number as the owner.
func (d Database) Count(t testing.TB, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := d.Owner.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(fmt.Errorf("test database: %w", err))
	}
}
