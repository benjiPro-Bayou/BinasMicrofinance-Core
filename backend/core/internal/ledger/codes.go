package ledger

import (
	"context"

	"github.com/google/uuid"

	"binascore.local/backend/platform/database"
)

// CodesOf gives the codes of accounts, for a file that goes to another system.
func CodesOf(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	found := map[uuid.UUID]string{}
	rows, err := q.Query(ctx, `SELECT id, code FROM ledger.account WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		found[id] = code
	}
	return found, rows.Err()
}

// KeysOf finds accounts by their codes. Headings and closed accounts take no
// money, so they are left out.
func KeysOf(ctx context.Context, q database.Querier, codes []string) (map[string]uuid.UUID, error) {
	found := map[string]uuid.UUID{}
	rows, err := q.Query(ctx, `SELECT id, code FROM ledger.account WHERE code = ANY($1) AND NOT header AND status = 'active'`, codes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var code string
		if err := rows.Scan(&id, &code); err != nil {
			return nil, err
		}
		found[code] = id
	}
	return found, rows.Err()
}
