package remittances

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/platform/database"
)

// Check compares what waits for its receivers with the ledger, for each
// account, office and currency.
func Check(ctx context.Context, q database.Querier) (list []ledger.Difference, err error) {
	// Branches may work meanwhile, and these are several questions. So only
	// what differs twice is a difference.
	for range 3 {
		if list, err = compare(ctx, q); err != nil || len(list) == 0 {
			return list, err
		}
	}
	return list, nil
}

func compare(ctx context.Context, q database.Querier) (list []ledger.Difference, err error) {
	rows, err := q.Query(ctx, `
		SELECT owed_id, office_id, currency, sum(amount)::numeric FROM remittances.remittance WHERE state = 'ready' GROUP BY 1, 2, 3`)
	if err != nil {
		return nil, err
	}
	waits := map[uuid.UUID]map[ledger.OfficeSum]decimal.Decimal{}
	var account uuid.UUID
	var at ledger.OfficeSum
	var sum decimal.Decimal
	if _, err := pgx.ForEachRow(rows, []any{&account, &at.Office, &at.Currency, &sum}, func() error {
		if waits[account] == nil {
			waits[account] = map[ledger.OfficeSum]decimal.Decimal{}
		}
		waits[account][at] = sum
		return nil
	}); err != nil {
		return nil, err
	}
	chosen, err := ledger.Chosen(ctx, q, ledger.RemittancesToPay)
	if err != nil {
		return nil, err
	}
	if chosen != uuid.Nil && waits[chosen] == nil {
		waits[chosen] = nil
	}
	for account, each := range waits {
		books, err := ledger.HoldsEach(ctx, q, account)
		if err != nil {
			return nil, err
		}
		for at, sum := range each {
			if !books[at].Equal(sum) {
				list = append(list, difference(at, books[at], sum))
			}
			delete(books, at)
		}
		for at, sum := range books {
			list = append(list, difference(at, sum, decimal.Zero))
		}
	}
	return list, nil
}

func difference(at ledger.OfficeSum, books, waits decimal.Decimal) ledger.Difference {
	return ledger.Difference{What: "money sent by name", About: at.Office.String() + " " + at.Currency, Left: books.String(), Right: waits.String()}
}
