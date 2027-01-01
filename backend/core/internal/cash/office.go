package cash

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/listing"
)

// AtOffice says which drawers of an office are open, and how much cash is in
// the vault.
func AtOffice(ctx context.Context, q database.Querier, office uuid.UUID) ([]string, error) {
	out, err := listing.Count(ctx, q, office, listing.Left{One: "open drawer", Many: "open drawers", From: `cash.turn WHERE office_id = $1 AND state = 'open'`})
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT currency, amount FROM cash.balance WHERE place_id = $1 AND amount <> 0 ORDER BY currency`, office)
	if err != nil {
		return nil, err
	}
	var code string
	var amount decimal.Decimal
	there := map[string]decimal.Decimal{}
	var codes []string
	if _, err := pgx.ForEachRow(rows, []any{&code, &amount}, func() error {
		there[code], codes = amount, append(codes, code)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, code := range codes {
		c, err := organisation.Currency(ctx, q, code)
		if err != nil {
			return nil, err
		}
		out = append(out, "cash in the vault ("+code+" "+there[code].StringFixed(int32(c.Decimals()))+")")
	}
	return out, nil
}
