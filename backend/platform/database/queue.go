package database

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Queue collects the writes of many records and sends them together, because
// one question for each takes ten times as long. It says that every write
// changed one row, so it is only for new rows: what cannot be written comes
// back as the error of Send.
type Queue struct {
	pgx.Tx
	batch pgx.Batch
}

func (q *Queue) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	q.batch.Queue(sql, args...)
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (q *Queue) Send(ctx context.Context) error {
	b := q.batch
	q.batch = pgx.Batch{}
	if b.Len() == 0 {
		return nil
	}
	return q.Tx.SendBatch(ctx, &b).Close()
}
