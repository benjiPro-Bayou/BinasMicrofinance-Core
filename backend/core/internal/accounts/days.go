package accounts

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// AddUpDay writes down what came and went today, and what each product holds
// in each office. The day before is written again, because clients could still
// pay between its day end and the move to the next day.
func AddUpDay(ctx context.Context, tx pgx.Tx, c change.Record) error {
	var before *day.Date
	if err := tx.QueryRow(ctx, `SELECT max(on_day) FROM accounts.day WHERE on_day < $1`, c.BusinessDate).Scan(&before); err != nil {
		return err
	}
	for _, d := range []*day.Date{before, &c.BusinessDate} {
		if d == nil {
			continue
		}
		if _, err := tx.Exec(ctx, `DELETE FROM accounts.day WHERE on_day = $1`, *d); err != nil {
			return err
		}
		// What is taken back lessens the side that it was on.
		if _, err := tx.Exec(ctx, `
			WITH moved AS (
				SELECT account_id, sum(amount) FILTER (WHERE business_date = $1 AND (amount > 0) = (undoes IS NULL)) AS came,
					-sum(amount) FILTER (WHERE business_date = $1 AND (amount > 0) <> (undoes IS NULL)) AS went, sum(amount) FILTER (WHERE business_date > $1) AS later
				FROM accounts.movement WHERE business_date >= $1 GROUP BY 1)
			INSERT INTO accounts.day (on_day, office_id, product_id, currency, accounts, came, went, balance)
			SELECT $1, a.office_id, a.product_id, a.currency, count(*) FILTER (WHERE a.status NOT IN ('closed', 'withdrawn', 'pending')), coalesce(sum(m.came), 0), coalesce(sum(m.went), 0), sum(a.balance - coalesce(m.later, 0))
			FROM accounts.reported a LEFT JOIN moved m USING (account_id) GROUP BY 2, 3, 4`, *d); err != nil {
			return err
		}
	}
	return nil
}
