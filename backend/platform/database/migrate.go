package database

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
)

//go:embed sql/*.sql
var platformFiles embed.FS

// Set is a numbered list of database changes: 0001_name.sql, 0002_name.sql.
type Set struct {
	Name  string
	Files fs.FS
}

// PlatformSet comes before the files of each program.
func PlatformSet() Set {
	files, err := fs.Sub(platformFiles, "sql")
	if err != nil {
		panic(err) // the folder is part of the program
	}
	return Set{Name: "platform", Files: files}
}

type step struct {
	number int
	name   string
	sql    string
	sum    string
}

var stepName = regexp.MustCompile(`^([0-9]{4})_[a-z0-9_]+\.sql$`)

func (s Set) steps() ([]step, error) {
	entries, err := fs.ReadDir(s.Files, ".")
	if err != nil {
		return nil, err
	}
	var steps []step
	for _, e := range entries {
		if e.IsDir() || !regexp.MustCompile(`\.sql$`).MatchString(e.Name()) {
			continue
		}
		m := stepName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("%s: %s: the form is 0001_name.sql", s.Name, e.Name())
		}
		number, _ := strconv.Atoi(m[1])
		if number != len(steps)+1 {
			return nil, fmt.Errorf("%s: %s: expected number %04d", s.Name, e.Name(), len(steps)+1)
		}
		content, err := fs.ReadFile(s.Files, e.Name())
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(content)
		steps = append(steps, step{number, e.Name(), string(content), hex.EncodeToString(sum[:])})
	}
	return steps, nil
}

// migrationLock keeps two servers from changing the database together.
const migrationLock = 7_310_001

// ErrFileChanged protects the history of the database: a released file is never
// edited, a new one is added. The opposite case, a database that is newer than
// the program, is normal during a release and after going back to the old one.
var ErrFileChanged = errors.New("a database change that was already released was edited")

// Migrate runs the steps that are missing, each in its own transaction, as the
// owner of the database. It gives back how many steps it ran.
func Migrate(ctx context.Context, conn *pgx.Conn, sets ...Set) (int, error) {
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, migrationLock); err != nil {
		return 0, err
	}
	defer conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, migrationLock)

	if _, err := conn.Exec(ctx, `
		CREATE SCHEMA IF NOT EXISTS migrations;
		CREATE TABLE IF NOT EXISTS migrations.step (
			set_name text NOT NULL,
			number   integer NOT NULL,
			name     text NOT NULL,
			checksum text NOT NULL,
			ran_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
			PRIMARY KEY (set_name, number)
		);
		GRANT USAGE ON SCHEMA migrations TO binas_app;
		GRANT SELECT ON migrations.step TO binas_app`); err != nil {
		return 0, fmt.Errorf("migrations table: %w", err)
	}

	ran := 0
	for _, set := range sets {
		steps, err := set.steps()
		if err != nil {
			return ran, err
		}
		for _, st := range steps {
			var known string
			err := conn.QueryRow(ctx,
				`SELECT checksum FROM migrations.step WHERE set_name = $1 AND number = $2`,
				set.Name, st.number).Scan(&known)
			if err == nil {
				if known != st.sum {
					return ran, fmt.Errorf("%w: %s/%s", ErrFileChanged, set.Name, st.name)
				}
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return ran, err
			}
			if err := runStep(ctx, conn, set.Name, st); err != nil {
				return ran, fmt.Errorf("%s/%s: %w", set.Name, st.name, err)
			}
			ran++
		}
	}
	return ran, nil
}

func runStep(ctx context.Context, conn *pgx.Conn, set string, st step) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		// A change that must wait for a long running payment gives up instead
		// of making every following payment wait behind it.
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, st.sql); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO migrations.step (set_name, number, name, checksum) VALUES ($1, $2, $3, $4)`,
			set, st.number, st.name, st.sum)
		return err
	})
}

// Missing counts the steps of this release that the database does not have. A
// server with missing steps must not take requests.
func Missing(ctx context.Context, q Querier, sets ...Set) (int, error) {
	missing := 0
	for _, set := range sets {
		steps, err := set.steps()
		if err != nil {
			return 0, err
		}
		var have int
		if err := q.QueryRow(ctx,
			`SELECT count(*) FROM migrations.step WHERE set_name = $1 AND number <= $2`,
			set.Name, len(steps)).Scan(&have); err != nil {
			return 0, err
		}
		missing += len(steps) - have
	}
	return missing, nil
}
