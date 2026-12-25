package cash

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
)

// Seen is cash that went through a drawer, for those who count large cash.
type Seen struct {
	Source string
	About  uuid.UUID
	Amount decimal.Decimal // above zero came in
}

// SeenAfter gives the payments of some sources after a key and before another one.
func SeenAfter(ctx context.Context, q database.Querier, after, until uuid.UUID, sources ...string) ([]Seen, error) {
	rows, err := q.Query(ctx, `SELECT source, source_id, amount::numeric FROM cash.line WHERE id > $1 AND id < $2 AND kind = 'payment' AND source = ANY($3) AND source_id IS NOT NULL`, after, until, sources)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s Seen, err error) { return s, r.Scan(&s.Source, &s.About, &s.Amount) })
}
