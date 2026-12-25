package remittances

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// CashSources are the sources of cash that a sender gives, or gets back.
var CashSources = []string{"remittances.sending", "remittances.return"}

// Sent is money sent by name, for those who look for unusual payments.
type Sent struct {
	ID, Client, Office uuid.UUID // where the sender stood
	Currency, Receipt  string
	Amount, Fee        decimal.Decimal
	Day                day.Date
}

func sent(ctx context.Context, q database.Querier, rest string, args ...any) ([]Sent, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, office_id, currency, receipt, amount::numeric, fee::numeric, business_date FROM remittances.remittance WHERE `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s Sent, err error) {
		return s, r.Scan(&s.ID, &s.Client, &s.Office, &s.Currency, &s.Receipt, &s.Amount, &s.Fee, &s.Day)
	})
}

// SentOf gives remittances by their keys.
func SentOf(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]Sent, error) {
	return sent(ctx, q, `id = ANY($1)`, ids)
}

// SentBy gives what a client sent on one day and did not get back.
func SentBy(ctx context.Context, q database.Querier, client uuid.UUID, currency string, on day.Date) ([]Sent, error) {
	return sent(ctx, q, `client_id = $1 AND currency = $2 AND business_date = $3 AND state <> 'returned' ORDER BY id`, client, currency, on)
}
