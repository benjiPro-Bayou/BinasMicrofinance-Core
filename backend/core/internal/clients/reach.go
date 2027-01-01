package clients

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Reach says which clients a message to many people is for. Only persons and
// companies who are clients now are among them.
type Reach struct {
	Offices []uuid.UUID // empty: all
	Only    []uuid.UUID // empty: all
	// Offers leaves out who did not say yes to offers.
	Offers bool
	Joined *day.Date // became a client on this day
	Born   *day.Date // has the birthday on this day
}

func (r Reach) where() (string, []any) {
	birthdays := []int32{}
	if r.Born != nil {
		_, month, date := r.Born.Parts()
		birthdays = append(birthdays, int32(month*100+date))
		// Who was born on 29 February has the birthday on the 28th in the other years.
		if _, next, first := r.Born.Add(1).Parts(); month == 2 && date == 28 && next == 3 && first == 1 {
			birthdays = append(birthdays, 229)
		}
	}
	return `status = 'active' AND kind IN ('person', 'company') AND (cardinality($1::uuid[]) = 0 OR office_id = ANY($1)) AND (cardinality($2::uuid[]) = 0 OR id = ANY($2))
		AND (NOT $3 OR coalesce((SELECT p.given FROM clients.permission p WHERE p.client_id = client.id AND p.what = 'offers' ORDER BY p.id DESC LIMIT 1), false))
		AND ($4::date IS NULL OR active_on = $4) AND (cardinality($5::int[]) = 0 OR (extract(month FROM born_on) * 100 + extract(day FROM born_on)) = ANY($5))`,
		[]any{append([]uuid.UUID{}, r.Offices...), append([]uuid.UUID{}, r.Only...), r.Offers, r.Joined, birthdays}
}

// Reached gives the next of them after one, in the order of their keys.
func Reached(ctx context.Context, q database.Querier, r Reach, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	where, args := r.where()
	rows, err := q.Query(ctx, `SELECT id FROM clients.client WHERE `+where+` AND id > $6 ORDER BY id LIMIT $7`, append(args, after, limit)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// Counted is how many of them speak one language.
type Counted struct {
	Language               string
	People, Phones, Emails int
}

func CountReached(ctx context.Context, q database.Querier, r Reach) ([]Counted, error) {
	where, args := r.where()
	rows, err := q.Query(ctx, `SELECT coalesce(details->>'language', ''), count(*), count(mobile), count(email) FROM clients.client WHERE `+where+` GROUP BY 1`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Counted])
}

// SaidYes gives those of some clients who are clients now and, for an offer,
// said yes to offers.
func SaidYes(ctx context.Context, q database.Querier, ids []uuid.UUID, offers bool) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(ids) == 0 {
		return out, nil
	}
	list, err := Reached(ctx, q, Reach{Only: ids, Offers: offers}, uuid.Nil, len(ids))
	for _, id := range list {
		out[id] = true
	}
	return out, err
}
