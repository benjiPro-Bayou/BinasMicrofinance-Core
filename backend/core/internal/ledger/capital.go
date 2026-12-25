package ledger

import (
	"context"

	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
)

// Capital is the own capital of the whole institution in one currency as the
// books have it now: equity with the income and expenses that are not closed
// yet. The lending limits are a part of it.
func Capital(ctx context.Context, q database.Querier, currency string) (sum decimal.Decimal, err error) {
	return sum, q.QueryRow(ctx, `
		SELECT coalesce(sum(t.credit - t.debit), 0)
		FROM (SELECT account_id, currency, debit, credit FROM ledger.account_total UNION ALL SELECT account_id, currency, debit, credit FROM ledger.uncounted) t
		JOIN ledger.account a ON a.id = t.account_id WHERE a.kind IN ('equity', 'income', 'expense') AND t.currency = $1`, currency).Scan(&sum)
}
