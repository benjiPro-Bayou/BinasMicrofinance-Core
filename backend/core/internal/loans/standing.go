package loans

import (
	"context"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
)

// Standing is what clients owe of their loans, without interest and fees.
type Standing struct {
	All, Largest decimal.Decimal
	Late         map[int]decimal.Decimal // of loans that are late for more than so many days
}

// StandingNow adds up all running loans in one currency. The past of a loan is
// not kept, so this is only for today.
func StandingNow(ctx context.Context, q database.Querier, currency string, days []int) (s Standing, err error) {
	s.Late = map[int]decimal.Decimal{}
	if err = q.QueryRow(ctx, `
		SELECT coalesce(sum(owed), 0), coalesce(max(owed), 0)
		FROM (SELECT sum(principal) AS owed FROM loans.account WHERE status = 'active' AND currency = $1 GROUP BY client_id) c`, currency).Scan(&s.All, &s.Largest); err != nil {
		return s, err
	}
	for _, d := range days {
		var sum decimal.Decimal
		if err = q.QueryRow(ctx, `SELECT coalesce(sum(principal), 0) FROM loans.account WHERE status = 'active' AND past > 0 AND late_days > $2 AND currency = $1`, currency, d).Scan(&sum); err != nil {
			return s, err
		}
		s.Late[d] = sum
	}
	return s, nil
}
