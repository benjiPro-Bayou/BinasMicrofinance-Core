package query

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/program"
)

// The copy of the database is a moment behind. arriving is how long a report
// waits for it.
const arriving = 10 * time.Second

// connect gives a connection to the copy. A login that the Vault has just made
// is known there a moment later, so a refused one is tried again.
func connect(ctx context.Context, pool *pgxpool.Pool) (*pgxpool.Conn, error) {
	for end := time.Now().Add(arriving); ; {
		conn, err := pool.Acquire(ctx)
		if err == nil || !database.LoginRefused(err) || time.Now().After(end) {
			return conn, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// inCopy runs do in a transaction that only reads and that sees everything
// the core saved before it asked, first of all the run of this report with its
// offices.
func inCopy(ctx context.Context, i *program.Institution, do func(tx pgx.Tx) error) error {
	place := ""
	if i.Main != nil {
		if err := i.Main.QueryRow(ctx, `SELECT pg_current_wal_flush_lsn()::text`).Scan(&place); err != nil {
			return fmt.Errorf("the place of the database in charge: %w", err)
		}
	}
	conn, err := connect(ctx, i.Pool)
	if err != nil {
		return err
	}
	defer conn.Release()
	return pgx.BeginTxFunc(ctx, conn, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if place != "" {
			// It has to be the first thing in the transaction, and it takes no
			// numbered values. The answer "not in recovery" means that there is
			// no copy at the moment and this is the database in charge itself.
			var answer string
			if err := tx.QueryRow(ctx, fmt.Sprintf(`WAIT FOR LSN '%s' WITH (MODE 'standby_replay', TIMEOUT '%dms', NO_THROW)`, place, arriving.Milliseconds()),
				pgx.QueryExecModeSimpleProtocol).Scan(&answer); err != nil {
				return err
			}
			if answer == "timeout" {
				return inside.Refusal{Status: http.StatusTooManyRequests, Code: "copy_behind", Message: "the copy of the database for reports is behind at this moment; try again in a few minutes"}
			}
		}
		return do(tx)
	})
}
