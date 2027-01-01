package products

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
)

// WalletBooks is one currency of mobile wallets: the products, and the ledger
// accounts on which their money stands.
type WalletBooks struct {
	Products, Controls []uuid.UUID
	Mixed              []string // products that are no wallets and use the same account
}

// Wallets gives the products that are mobile wallets, by currency. A product
// that was a wallet in an older version is one of them.
func Wallets(ctx context.Context, q database.Querier) (map[string]WalletBooks, error) {
	rows, err := q.Query(ctx, `
		WITH wallet AS (
			SELECT DISTINCT p.item_id, p.content->>'currency' AS currency, (p.content->>'control')::uuid AS control
			FROM products.version t JOIN products.version p ON p.content->>'account_type' = t.item_id::text
			WHERE t.content @> '{"wallet": true}')
		SELECT currency, array_agg(DISTINCT item_id), array_agg(DISTINCT control),
			coalesce((SELECT array_agg(DISTINCT o.name ORDER BY o.name) FROM products.version o WHERE (o.content->>'control')::uuid = ANY(array_agg(w.control)) AND o.item_id NOT IN (SELECT item_id FROM wallet)), '{}')
		FROM wallet w GROUP BY currency`)
	if err != nil {
		return nil, err
	}
	out := map[string]WalletBooks{}
	var currency string
	var b WalletBooks
	_, err = pgx.ForEachRow(rows, []any{&currency, &b.Products, &b.Controls, &b.Mixed}, func() error {
		out[currency] = b
		b = WalletBooks{}
		return nil
	})
	return out, err
}
