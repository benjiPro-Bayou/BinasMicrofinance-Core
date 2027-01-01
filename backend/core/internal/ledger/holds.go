package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
)

// Holds gives debit less credit of one account in one office and currency,
// with everything that is booked up to now.
func Holds(ctx context.Context, q database.Querier, account, office uuid.UUID, currency string) (decimal.Decimal, error) {
	var text string
	if err := q.QueryRow(ctx, `
		SELECT (coalesce((SELECT debit - credit FROM ledger.account_total WHERE account_id = $1 AND office_id = $2 AND currency = $3), 0)
			+ coalesce((SELECT sum(debit) - sum(credit) FROM ledger.uncounted WHERE account_id = $1 AND office_id = $2 AND currency = $3), 0))::text`,
		account, office, currency).Scan(&text); err != nil {
		return decimal.Zero, err
	}
	return decimal.NewFromString(text)
}

// OfficeSum names what one office has on an account in one currency.
type OfficeSum struct {
	Office   uuid.UUID
	Currency string
}

// HoldsEach gives credit less debit of one account for each office and
// currency, without those that have nothing.
func HoldsEach(ctx context.Context, q database.Querier, account uuid.UUID) (map[OfficeSum]decimal.Decimal, error) {
	rows, err := q.Query(ctx, `
		SELECT office_id, currency, (sum(credit) - sum(debit))::numeric FROM (
			SELECT office_id, currency, debit, credit FROM ledger.account_total WHERE account_id = $1
			UNION ALL SELECT office_id, currency, debit, credit FROM ledger.uncounted WHERE account_id = $1) x
		GROUP BY 1, 2 HAVING sum(credit) <> sum(debit)`, account)
	if err != nil {
		return nil, err
	}
	out := map[OfficeSum]decimal.Decimal{}
	var s OfficeSum
	var sum decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&s.Office, &s.Currency, &sum}, func() error { out[s] = sum; return nil })
	return out, err
}

// HoldsAll gives credit less debit of some accounts together, for each of
// these offices.
func HoldsAll(ctx context.Context, q database.Querier, accounts, offices []uuid.UUID, currency string) (map[uuid.UUID]decimal.Decimal, error) {
	rows, err := q.Query(ctx, `
		SELECT office_id, (sum(credit) - sum(debit))::numeric FROM (
			SELECT office_id, debit, credit FROM ledger.account_total WHERE account_id = ANY($1) AND office_id = ANY($2) AND currency = $3
			UNION ALL SELECT office_id, debit, credit FROM ledger.uncounted WHERE account_id = ANY($1) AND office_id = ANY($2) AND currency = $3) x
		GROUP BY 1`, accounts, offices, currency)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]decimal.Decimal{}
	var office uuid.UUID
	var sum decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&office, &sum}, func() error { out[office] = sum; return nil })
	return out, err
}
