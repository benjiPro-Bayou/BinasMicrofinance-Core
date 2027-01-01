package shares

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Line is what a client bought or gave back.
type Line struct {
	ID     uuid.UUID
	Date   day.Date
	Kind   string
	Shares int64
	Amount decimal.Decimal
}

// Last gives the newest movements of a share account, the newest first.
func Last(ctx context.Context, q database.Querier, id uuid.UUID, number int) ([]Line, error) {
	rows, err := q.Query(ctx, `SELECT id, business_date, kind, shares, amount FROM shares.movement WHERE account_id = $1 ORDER BY id DESC LIMIT $2`, id, number)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Line])
}
