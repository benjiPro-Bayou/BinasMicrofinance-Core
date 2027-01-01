package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// OfYear gives the loans that a client had in a time, also those that are paid
// back by now.
func OfYear(ctx context.Context, q database.Querier, client uuid.UUID, from, until day.Date) ([]coreapi.Loan, error) {
	list, err := readLoans(ctx, q, `WHERE a.client_id = $1 AND a.status <> 'cancelled' AND a.paid_on <= $3 AND (a.closed_on IS NULL OR a.closed_on >= $2) ORDER BY a.id LIMIT 200`, client, from, until)
	if err != nil {
		return nil, err
	}
	return shown(ctx, q, list)
}

// InterestPaid is the interest that clients paid on loans between two days.
// What was given back or forgiven is not in it.
func InterestPaid(ctx context.Context, q database.Querier, ids []uuid.UUID, from, until day.Date) (map[uuid.UUID]decimal.Decimal, error) {
	rows, err := q.Query(ctx, `SELECT m.loan_id, sum(m.interest) FROM loans.movement m
		WHERE m.loan_id = ANY($1) AND m.business_date BETWEEN $2 AND $3 AND m.kind IN ('payment', 'closing', 'recovery', 'applied')
			AND NOT EXISTS (SELECT FROM loans.movement u WHERE u.loan_id = m.loan_id AND u.undoes = m.id) GROUP BY m.loan_id`, ids, from, until)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]decimal.Decimal{}
	var id uuid.UUID
	var sum decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&id, &sum}, func() error { out[id] = sum; return nil })
	return out, err
}
