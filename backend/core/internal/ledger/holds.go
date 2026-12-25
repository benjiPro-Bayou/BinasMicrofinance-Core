package ledger

import (
	"context"

	"github.com/google/uuid"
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
