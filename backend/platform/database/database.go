// Package database opens the database of one institution and runs its changes.
package database

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Querier is a pool, a connection or a transaction.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Options struct {
	MaxConnections   int32
	StatementTimeout time.Duration
	LockTimeout      time.Duration
}

// Open makes a pool. It does not wait for the database, so one institution
// whose database is down does not keep the others from starting.
func Open(ctx context.Context, url string, o Options) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("database address is not valid") // the error of pgx can hold the password
	}
	cfg.MaxConns = o.MaxConnections
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	p := cfg.ConnConfig.RuntimeParams
	p["timezone"] = "UTC"
	p["statement_timeout"] = fmt.Sprint(o.StatementTimeout.Milliseconds())
	p["lock_timeout"] = fmt.Sprint(o.LockTimeout.Milliseconds())
	p["idle_in_transaction_session_timeout"] = "60000"
	return pgxpool.NewWithConfig(ctx, cfg)
}

// Installation says whose database this is and which copy of the system.
type Installation struct {
	Program, Institution, Environment string
}

func ReadInstallation(ctx context.Context, q Querier) (Installation, error) {
	var i Installation
	err := q.QueryRow(ctx, `SELECT program, institution, environment FROM platform.installation`).
		Scan(&i.Program, &i.Institution, &i.Environment)
	if errors.Is(err, pgx.ErrNoRows) {
		return i, errors.New("this database is not installed yet")
	}
	return i, err
}

// ErrWrongDatabase stops a program that opened the database of another
// institution or of another copy, such as a test program on live data.
var ErrWrongDatabase = errors.New("this database belongs to something else")

func CheckInstallation(ctx context.Context, q Querier, want Installation) error {
	have, err := ReadInstallation(ctx, q)
	if err != nil {
		return err
	}
	if have != want {
		return fmt.Errorf("%w: expected %+v, found %+v", ErrWrongDatabase, want, have)
	}
	return nil
}

// Code gives the PostgreSQL error code, or "" for any other error.
func Code(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// CodeLockTimeout is the answer when something else held a lock too long.
const CodeLockTimeout = "55P03"
