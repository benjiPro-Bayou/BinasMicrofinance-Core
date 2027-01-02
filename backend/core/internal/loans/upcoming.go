package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// Upcoming is a loan whose next payment is on a day.
type Upcoming struct {
	Loan, Client   uuid.UUID
	Number, Amount string // the amount as a client reads it
}

// UpcomingOn gives the loans with a payment on a day, after one of them.
func UpcomingOn(ctx context.Context, q database.Querier, on day.Date, after uuid.UUID, limit int) ([]Upcoming, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, number, currency, next_amount FROM loans.account
		WHERE status = 'active' AND next_on = $1 AND next_amount > 0 AND stopped_on IS NULL AND id > $2 ORDER BY id LIMIT $3`, on, after, limit)
	if err != nil {
		return nil, err
	}
	var codes []string
	var sums []decimal.Decimal
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (u Upcoming, err error) {
		var code string
		var sum decimal.Decimal
		err = r.Scan(&u.Loan, &u.Client, &u.Number, &code, &sum)
		codes, sums = append(codes, code), append(sums, sum)
		return u, err
	})
	if err != nil {
		return nil, err
	}
	known := map[string]money.Currency{}
	for n, code := range codes {
		c, there := known[code]
		if !there {
			if c, err = organisation.Currency(ctx, q, code); err != nil {
				return nil, err
			}
			known[code] = c
		}
		list[n].Amount = Owing{Currency: c}.Words(sums[n])
	}
	return list, nil
}
