package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/personal"
)

// OfficerOf gives the member of staff who looks after the client of an
// application. That person does not vote on it.
func OfficerOf(ctx context.Context, q database.Querier, application uuid.UUID) (officer uuid.UUID, err error) {
	return officer, q.QueryRow(ctx, `SELECT officer_id FROM loans.application WHERE id = $1`, application).Scan(&officer)
}

// assigned gives the open applications of a client to the member of staff who
// looks after the client from now on.
func assigned(ctx context.Context, tx pgx.Tx, _ *personal.Keys, r change.Record, client uuid.UUID, from, to *uuid.UUID) error {
	if from == nil || to == nil {
		return nil
	}
	list, err := read(ctx, tx, `WHERE a.client_id = $1 AND a.stage = ANY($2) AND $3 IN (a.officer_id, a.owner_id) ORDER BY a.id FOR UPDATE`, client, open, *from)
	for _, one := range list {
		before, err := load(ctx, tx, one.id)
		if err != nil {
			return err
		}
		now := *before
		if now.officer == *from {
			now.officer = *to
		}
		if now.owner == *from {
			now.owner = *to
		}
		if _, err := now.save(ctx, tx, r, before, nil); err != nil {
			return err
		}
	}
	return err
}

// OpenAt counts the applications of offices that are not over.
func OpenAt(ctx context.Context, q database.Querier, offices []uuid.UUID) (map[uuid.UUID]int64, error) {
	return openBy(ctx, q, "office_id", offices)
}

// OpenWith counts the applications of one office that are not over, for each
// member of staff who looks after them.
func OpenWith(ctx context.Context, q database.Querier, office uuid.UUID) (map[uuid.UUID]int64, error) {
	return openBy(ctx, q, "officer_id", []uuid.UUID{office})
}

func openBy(ctx context.Context, q database.Querier, by string, offices []uuid.UUID) (map[uuid.UUID]int64, error) {
	rows, err := q.Query(ctx, `SELECT `+by+`, count(*) FROM loans.application WHERE stage IN ('contact', 'documents', 'checks', 'offer', 'ready') AND office_id = ANY($1) GROUP BY 1`, offices)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]int64{}
	var id uuid.UUID
	var n int64
	_, err = pgx.ForEachRow(rows, []any{&id, &n}, func() error { out[id] = n; return nil })
	return out, err
}
