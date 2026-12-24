package audit

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/platform/storage"
)

// Keeper does the regular work on the audit trail of one institution: a batch
// each minute, and once a day the copy and the check.
type Keeper struct {
	Pool *pgxpool.Pool
	Sign Signer
	Keys func(ctx context.Context) (Verifier, error)
	// Storage opens the storage of the daily copy. Without one there is no
	// copy; live does not start without it.
	Storage  func(ctx context.Context) (*storage.Bucket, error)
	KeepDays int
	Log      *slog.Logger
}

// oneKeeper makes sure that only one program does this work at a time.
const oneKeeper = 7_310_005

// Work does what is due now. It is called every minute, on as many servers as
// there are; the ones that come second do nothing.
func (k Keeper) Work(ctx context.Context) error {
	conn, err := k.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var mine bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, oneKeeper).Scan(&mine); err != nil || !mine {
		return err
	}
	defer func() {
		// When this fails the connection is broken, and the lock ends with it.
		if _, err := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, oneKeeper); err != nil {
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
		}
	}()
	if _, err := CloseBatch(ctx, k.Pool, k.Sign); err != nil {
		return err
	}
	var last *time.Time
	if err := k.Pool.QueryRow(ctx, `SELECT max(checked_at) FROM platform.audit_check`).Scan(&last); err != nil {
		return err
	}
	now := time.Now()
	if last != nil && last.UTC().Format(time.DateOnly) == now.UTC().Format(time.DateOnly) {
		return nil
	}
	return k.Day(ctx, last, now)
}

// Day makes the copies that are due and checks everything.
func (k Keeper) Day(ctx context.Context, last *time.Time, now time.Time) error {
	keys, err := k.Keys(ctx)
	if err != nil {
		return err
	}
	var bucket *storage.Bucket
	if k.Storage != nil {
		if bucket, err = k.Storage(ctx); err != nil {
			return err
		}
		if _, err := CopyDays(ctx, k.Pool, bucket, k.KeepDays, now); err != nil {
			return err
		}
	}
	// The lines of the last days are calculated again each time, all others
	// once in 30 days. The chain and the signatures are checked completely.
	turn := now.Unix() / 86400 % 30
	result, err := Check(ctx, k.Pool, keys, func(b Batch) bool {
		return now.Sub(b.ClosedAt) < 48*time.Hour || b.Number%30 == turn
	})
	if err != nil {
		return err
	}
	if bucket != nil {
		more, err := CheckCopies(ctx, k.Pool, bucket, keys)
		if err != nil {
			return err
		}
		result.Problems = append(result.Problems, more...)
	}
	since := now.Add(-48 * time.Hour)
	if last != nil {
		since = *last
	}
	if result.Tries, err = FindTries(ctx, k.Pool, since); err != nil {
		return err
	}
	if err := Save(ctx, k.Pool, result); err != nil {
		return err
	}
	if len(result.Problems) > 0 {
		k.Log.Error("the audit trail was changed", "alert", "audit_changed", "problems", result.Problems)
	}
	if len(result.Tries) > 0 {
		k.Log.Error("somebody tried to change protected records", "alert", "audit_tried", "tries", result.Tries)
	}
	k.Log.Info("audit trail checked", "last_batch", result.LastBatch, "lines", result.Lines,
		"problems", len(result.Problems), "tries", len(result.Tries))
	return nil
}
