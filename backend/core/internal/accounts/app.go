package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/record"
)

// What the app shows before a client pays, and on the receipt.

// TransferCost is what a transfer costs besides its amount, with the tax.
func TransferCost(ctx context.Context, q database.Querier, id uuid.UUID, amount decimal.Decimal) (sum decimal.Decimal, err error) {
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return sum, err
	}
	if len(list) == 0 {
		return sum, record.NotFound
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return sum, err
	}
	all, err := look(ctx, q, list, today)
	if err != nil || !all[0].terms.TransferFee {
		return sum, err
	}
	for _, ch := range all[0].terms.Charges {
		if ch.When == "withdrawal" {
			_, _, cost := ch.Cost(all[0].terms.Rule.Rounding, amount)
			sum = sum.Add(cost)
		}
	}
	return sum, nil
}

// Took is what an entry took out of an account, with every charge.
func Took(ctx context.Context, q database.Querier, entry, account uuid.UUID) (sum decimal.Decimal, err error) {
	return sum, q.QueryRow(ctx, `SELECT coalesce(-sum(amount), 0)::numeric FROM accounts.movement WHERE entry_id = $1 AND account_id = $2`, entry, account).Scan(&sum)
}

// Undone says which entries another one took back.
func Undone(ctx context.Context, q database.Querier, entries []uuid.UUID) (map[uuid.UUID]bool, error) {
	rows, err := q.Query(ctx, `SELECT entry_id FROM accounts.undone WHERE entry_id = ANY($1)`, entries)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Numbered gives the savings account with a number, or nothing.
func Numbered(ctx context.Context, q database.Querier, number string) (*Brief, error) {
	list, err := read(ctx, q, `WHERE a.number = $1 AND a.kind = 'savings' AND a.status IN ('active', 'dormant')`, number)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	all, err := briefs(ctx, q, list)
	if err != nil {
		return nil, err
	}
	return &all[0], nil
}
