package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
)

// Places gives the office in which each of these entries was made.
func Places(ctx context.Context, q database.Querier, entries []uuid.UUID) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id, office_id FROM ledger.entry WHERE id = ANY($1)`, entries)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]uuid.UUID{}
	var id, office uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id, &office}, func() error {
		out[id] = office
		return nil
	})
	return out, err
}
