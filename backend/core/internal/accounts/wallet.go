package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

var errWalletThere = problem("wallet_there", "this client has a mobile wallet in this currency already")

// noWallet refuses a second wallet in one currency. The phone number of a
// client can only mean one.
func noWallet(ctx context.Context, tx pgx.Tx, client uuid.UUID, t products.AccountTerms) error {
	// Two requests of one client come one after the other.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310120, hashtext($1::text))`, client.String()); err != nil {
		return err
	}
	there, err := walletsOf(ctx, tx, client)
	if err == nil && there[t.Currency.Code()] {
		err = errWalletThere
	}
	return err
}

// walletsOf says in which currencies a client has a wallet.
func walletsOf(ctx context.Context, q database.Querier, client uuid.UUID) (map[string]bool, error) {
	all, err := products.Wallets(ctx, q)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for _, b := range all {
		ids = append(ids, b.Products...)
	}
	rows, err := q.Query(ctx, `SELECT DISTINCT currency, true FROM accounts.account WHERE client_id = $1 AND product_id = ANY($2) AND status NOT IN ('closed', 'withdrawn')`, client, ids)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	var currency string
	var yes bool
	_, err = pgx.ForEachRow(rows, []any{&currency, &yes}, func() error { out[currency] = true; return nil })
	return out, err
}

// WalletChoices gives the wallets that a client can open now, with the most
// that they hold for this client.
func WalletChoices(ctx context.Context, q database.Querier, client uuid.UUID) (out []products.AccountTerms, most map[string]*decimal.Decimal, err error) {
	h, err := holder(ctx, q, client)
	if err != nil {
		return nil, nil, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, nil, err
	}
	there, err := walletsOf(ctx, q, client)
	if err != nil {
		return nil, nil, err
	}
	list, err := products.AccountProducts(ctx, q, products.Savings, today)
	if err != nil {
		return nil, nil, err
	}
	most = map[string]*decimal.Decimal{}
	for _, t := range list {
		code := t.Currency.Code()
		if !t.Open || !t.Type.Wallet || there[code] || len(whyNot(t.Type, h, today)) > 0 {
			continue
		}
		if most[code], err = mostOf(ctx, q, client, code); err != nil {
			return nil, nil, err
		}
		out = append(out, t)
	}
	return out, most, nil
}

// OpenWallet opens a wallet at once as its client asks in the app. It can be
// used from now on, also when nothing is in it.
func (m *Module) OpenWallet(ctx context.Context, tx pgx.Tx, c change.Record, id, product uuid.UUID) error {
	t, open, err := products.TermsOf(ctx, tx, product, c.BusinessDate)
	if err != nil {
		return err
	}
	if !open || !t.Type.Wallet {
		return problem("wallet_closed", "this wallet cannot be opened")
	}
	if _, err := m.Open(ctx, tx, c, id, coreapi.AccountOpening{ClientId: c.Actor.ID, ProductId: product, People: []coreapi.AccountPersonInput{}}); err != nil {
		return err
	}
	all, err := hold(ctx, tx, c.BusinessDate, terms{}, id)
	if err != nil {
		return err
	}
	return all[id].begins(ctx, tx, c, c.BusinessDate)
}

// CountOf says how many open accounts some products have.
func CountOf(ctx context.Context, q database.Querier, list []uuid.UUID) (n int64, err error) {
	return n, q.QueryRow(ctx, `SELECT count(*) FROM accounts.account WHERE product_id = ANY($1) AND status NOT IN ('closed', 'withdrawn')`, list).Scan(&n)
}

// AreWallets says which of these accounts are mobile wallets.
func AreWallets(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	all, err := products.Wallets(ctx, q)
	if err != nil {
		return nil, err
	}
	var list []uuid.UUID
	for _, b := range all {
		list = append(list, b.Products...)
	}
	rows, err := q.Query(ctx, `SELECT id FROM accounts.account WHERE id = ANY($1) AND product_id = ANY($2)`, ids, list)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil })
	return out, err
}

// CameIn adds up what others paid into the accounts of a client between two
// days. What the client moved between own accounts, what was taken back, loans
// and interest do not count. With cash it also counts what was paid in at a
// counter.
func CameIn(ctx context.Context, q database.Querier, client uuid.UUID, currency string, from, until day.Date, cash bool) (sum decimal.Decimal, err error) {
	return cameIn(ctx, q, `a.client_id = $1 AND a.kind = 'savings'`, client, currency, from, until, cash)
}

// CameInto does the same for one account.
func CameInto(ctx context.Context, q database.Querier, account uuid.UUID, currency string, from, until day.Date) (sum decimal.Decimal, err error) {
	return cameIn(ctx, q, `a.id = $1`, account, currency, from, until, true)
}

func cameIn(ctx context.Context, q database.Querier, which string, id uuid.UUID, currency string, from, until day.Date, cash bool) (sum decimal.Decimal, err error) {
	err = q.QueryRow(ctx, `
		SELECT coalesce(sum(m.amount), 0)::numeric FROM accounts.account a JOIN accounts.movement m ON m.account_id = a.id AND m.id >= $5
		WHERE `+which+` AND a.currency = $2 AND m.business_date BETWEEN $3 AND $4 AND m.amount > 0 AND m.undoes IS NULL
			AND (m.kind = 'transfer' AND NOT m.owed OR $6 AND m.kind = 'deposit')
			AND NOT EXISTS (SELECT FROM accounts.account o WHERE o.id = m.other_id AND o.client_id = a.client_id)
			AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)`, id, currency, from, until, since(from), cash).Scan(&sum)
	return sum, err
}
