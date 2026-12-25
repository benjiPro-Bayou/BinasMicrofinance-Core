package counter

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// LoanCash are the sources of cash that goes to a loan and not to an account.
var LoanCash = []string{"counter.loan", "counter.undoing"}

// Paid is a loan payment in cash. One that takes another one back has the day
// of that one and an amount below zero.
type Paid struct {
	ID, Client, Office uuid.UUID
	Currency           string
	Day                day.Date
	At                 time.Time
	Amount             decimal.Decimal
	Receipt            string
	Person             *string
}

const paidFrom = `SELECT p.id, p.client_id, p.office_id, p.currency, coalesce(o.business_date, p.business_date), uuid_extract_timestamp(p.id), p.amount::numeric, p.receipt, p.person
	FROM counter.payment p LEFT JOIN counter.payment o ON o.id = p.undoes WHERE p.kind = 'loan' AND `

func paid(ctx context.Context, q database.Querier, rest string, args ...any) ([]Paid, error) {
	rows, err := q.Query(ctx, paidFrom+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p Paid, err error) {
		return p, r.Scan(&p.ID, &p.Client, &p.Office, &p.Currency, &p.Day, &p.At, &p.Amount, &p.Receipt, &p.Person)
	})
}

// LoansPaid gives the loan payments among these keys.
func LoansPaid(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]Paid, error) {
	return paid(ctx, q, `p.id = ANY($1)`, ids)
}

// LoansPaidBy gives what a client paid on loans on one day, without what was
// taken back.
func LoansPaidBy(ctx context.Context, q database.Querier, client uuid.UUID, currency string, on day.Date) ([]Paid, error) {
	return paid(ctx, q, `p.client_id = $1 AND p.currency = $2 AND p.business_date = $3 AND p.id >= platform.first_key_of($3::date - interval '40 days') AND p.undoes IS NULL
		AND NOT EXISTS (SELECT FROM counter.payment u WHERE u.client_id = p.client_id AND u.kind = 'loan' AND u.undoes = p.id) ORDER BY p.id`, client, currency, on)
}

// Persons says who came to the counter instead of the client.
func Persons(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, person FROM counter.payment WHERE id = ANY($1) AND person IS NOT NULL`, ids)
}
