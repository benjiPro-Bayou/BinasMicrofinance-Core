package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// DepositEnd is a deposit whose term ends.
type DepositEnd struct {
	Account, Client uuid.UUID
	Number          string
}

// DepositsEnding gives the deposits whose term ends on a day, after one of them.
func DepositsEnding(ctx context.Context, q database.Querier, on day.Date, after uuid.UUID, limit int) ([]DepositEnd, error) {
	rows, err := q.Query(ctx, `SELECT a.id, a.client_id, a.number FROM accounts.term t JOIN accounts.account a ON a.id = t.account_id
		WHERE t.status = 'open' AND t.until_on = $1 AND t.account_id > $2 ORDER BY t.account_id LIMIT $3`, on, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[DepositEnd])
}
