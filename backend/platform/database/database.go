// Package database opens the database of one institution and runs its changes.
package database

import (
	"context"
	"errors"
	"fmt"
	"net"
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

// Login gives the user and password for a new connection.
type Login func(ctx context.Context) (user, password string, err error)

type Options struct {
	MaxConnections   int32
	StatementTimeout time.Duration
	LockTimeout      time.Duration
}

// silence is how long a server may not answer at all, not even the network
// part of it, before its connections end. A long query is no silence.
const silence = 15 * time.Second

// Open makes a pool. It does not wait for the database, so one institution
// whose database is down does not keep the others from starting.
//
// Every new connection asks for the login again, and no connection lives longer
// than ten minutes. So a password can change while the program runs.
func Open(ctx context.Context, url string, login Login, o Options) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("database address is not valid") // the error of pgx can hold the password
	}
	cfg.MaxConns = o.MaxConnections
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.MaxConnLifetime = 10 * time.Minute
	cfg.MaxConnLifetimeJitter = time.Minute
	if login != nil {
		cfg.BeforeConnect = func(ctx context.Context, c *pgx.ConnConfig) (err error) {
			c.User, c.Password, err = login(ctx)
			return err
		}
	}
	cfg.AfterConnect = plainKeys
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	dialer := &net.Dialer{Control: giveUp, KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 5 * time.Second, Interval: 3 * time.Second, Count: 3}}
	cfg.ConnConfig.DialFunc = dialer.DialContext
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

// Constraint names the rule of the database that refused a change, or "".
func Constraint(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.ConstraintName
	}
	return ""
}

// LoginRefused is true when the database does not know the user or password.
func LoginRefused(err error) bool { return Code(err) == "28P01" || Code(err) == "28000" }

const (
	// CodeLockTimeout is the answer when something else held a lock too long.
	CodeLockTimeout = "55P03"
	// CodeDeadlock: two transactions waited for each other, and this one gave
	// way.
	CodeDeadlock = "40P01"
)
