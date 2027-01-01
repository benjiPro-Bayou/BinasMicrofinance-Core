package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Taken is money that clients took out on one day, in one channel. What was
// taken back does not count, and neither does money that stays with the same
// client.
type Taken struct {
	Day     day.Date
	Channel coreapi.PayChannel
	Cash    bool
	Office  uuid.UUID // where it was paid out
	Home    uuid.UUID
	Amount  decimal.Decimal
}

const (
	takenOf   = `SELECT m.business_date, m.channel, m.cash, m.office_id, m.home_id, sum(-m.amount)::numeric FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id WHERE m.undoes IS NULL AND a.currency = $2 AND m.id >= $3 AND `
	notUndone = ` AND NOT EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)`
)

func taken(ctx context.Context, q database.Querier, sql string, args ...any) ([]Taken, error) {
	rows, err := q.Query(ctx, takenOf+sql+notUndone+` GROUP BY 1, 2, 3, 4, 5`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (t Taken, err error) {
		return t, r.Scan(&t.Day, &t.Channel, &t.Cash, &t.Office, &t.Home, &t.Amount)
	})
}

// TakenBy is what one client took out since a day, from all accounts.
func TakenBy(ctx context.Context, q database.Querier, client uuid.UUID, currency string, from day.Date) ([]Taken, error) {
	// The condition on the channel is written in a way that fits no index of
	// all payments. While a month is new, the database believes that this index
	// is empty and would read the payments of everybody for each payment.
	return taken(ctx, q, `coalesce(m.channel, '') <> '' AND a.client_id = $1 AND m.business_date >= $4`, client, currency, since(from), from)
}

// TakenAt is what a branch paid out on a day, also to clients of others.
// TakenFrom is what the clients of a branch took out, anywhere.
func TakenAt(ctx context.Context, q database.Querier, office uuid.UUID, currency string, on day.Date) ([]Taken, error) {
	return taken(ctx, q, `m.channel IS NOT NULL AND m.office_id = $1 AND m.business_date = $4`, office, currency, since(on), on)
}

func TakenFrom(ctx context.Context, q database.Querier, office uuid.UUID, currency string, on day.Date) ([]Taken, error) {
	return taken(ctx, q, `m.channel IS NOT NULL AND m.home_id = $1 AND m.business_date = $4`, office, currency, since(on), on)
}

// Limit is a limit that is only tried on what happened.
type Limit struct {
	Offices                    []uuid.UUID // the branches
	Paid                       bool        // where it was paid out, and not where the clients belong
	Currency                   string
	Transfers                  bool // not only cash
	Channels                   []string
	Each, ClientDay, OfficeDay *decimal.Decimal
	From                       day.Date
}

// Above counts the payments since a day that a limit would have stopped, and
// the clients who made them.
func Above(ctx context.Context, q database.Querier, l Limit) (payments, people int, err error) {
	place := "m.home_id"
	if l.Paid {
		place = "m.office_id"
	}
	who := "a.client_id, " + place // cash of a branch counts there only
	if !l.Paid {
		who = "a.client_id"
	}
	err = q.QueryRow(ctx, `SELECT count(*), count(DISTINCT client_id) FROM (
			SELECT a.client_id, -m.amount AS amount,
				sum(-m.amount) OVER (PARTITION BY `+who+`, m.business_date ORDER BY m.id) AS client_day,
				sum(-m.amount) OVER (PARTITION BY `+place+`, m.business_date ORDER BY m.id) AS office_day
			FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id
			WHERE m.channel IS NOT NULL AND m.undoes IS NULL AND `+place+` = ANY($1) AND m.business_date >= $2 AND m.id >= $3 AND a.currency = $4 AND (m.cash OR $5) AND ($6::text[] IS NULL OR m.channel = ANY($6))`+notUndone+`) p
		WHERE amount > $7::numeric OR client_day > $8::numeric OR office_day > $9::numeric`,
		l.Offices, l.From, since(l.From), l.Currency, l.Transfers, l.Channels, l.Each, l.ClientDay, l.OfficeDay).Scan(&payments, &people)
	return payments, people, err
}

// mostCounted: a preview never counts further.
const mostCounted = 100_000

// Instructions gives the clients of the standing instructions that run in
// some branches, once for each instruction. Only those to others, and only
// those above an amount, when there is one.
func Instructions(ctx context.Context, q database.Querier, offices []uuid.UUID, product *uuid.UUID, currency string, above *decimal.Decimal) ([]uuid.UUID, error) {
	return ids(ctx, q, `SELECT a.client_id FROM accounts.standing s JOIN accounts.account a ON a.id = s.account_id JOIN accounts.account t ON t.id = s.to_id
		WHERE s.status = 'active' AND a.office_id = ANY($1) AND ($2::uuid IS NULL OR a.product_id = $2) AND ($3 = '' OR a.currency = $3) AND ($4::numeric IS NULL OR s.amount > $4 AND t.client_id <> a.client_id) LIMIT $5`,
		offices, product, currency, above, mostCounted)
}

// WithProduct gives clients who have an open account of a product, by their
// number, so that a long list can go on.
func WithProduct(ctx context.Context, q database.Querier, product uuid.UUID, offices []uuid.UUID, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	return ids(ctx, q, `SELECT DISTINCT client_id FROM accounts.account WHERE product_id = $1 AND office_id = ANY($2) AND status NOT IN ('closed', 'withdrawn') AND client_id > $3 ORDER BY client_id LIMIT $4`, product, offices, after, limit)
}

func CountWithProduct(ctx context.Context, q database.Querier, product uuid.UUID, offices []uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(DISTINCT client_id) FROM accounts.account WHERE product_id = $1 AND office_id = ANY($2) AND status NOT IN ('closed', 'withdrawn')`, product, offices).Scan(&n)
}

// Has says whether a client has an open account of one of these products.
func Has(ctx context.Context, q database.Querier, client uuid.UUID, list []uuid.UUID) (found []uuid.UUID, err error) {
	return ids(ctx, q, `SELECT DISTINCT product_id FROM accounts.account WHERE client_id = $1 AND product_id = ANY($2) AND status NOT IN ('closed', 'withdrawn')`, client, list)
}
