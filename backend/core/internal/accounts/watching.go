package accounts

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Seen is a movement for those who look for unusual payments: money that
// comes from outside, goes to somebody else, or is a loan. For one that takes
// another one back, Day is the day of that one and Undoes is set.
type Seen struct {
	ID, Account, Client uuid.UUID
	Currency            string
	Day                 day.Date
	Kind                coreapi.MovementKind
	Amount              decimal.Decimal // above zero comes in
	Cash, Undoes        bool
}

// seenFrom leaves out what stays with the same client.
const seenFrom = ` FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id LEFT JOIN accounts.account t ON t.id = m.other_id
	WHERE m.kind IN ('deposit', 'withdrawal', 'transfer', 'loan') AND t.client_id IS DISTINCT FROM a.client_id AND `

// SeenAfter gives the next movements after a key and before another one.
func SeenAfter(ctx context.Context, q database.Querier, after, until uuid.UUID, limit int) ([]Seen, error) {
	cash, err := cashTypes(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT m.id, a.id, a.client_id, a.currency,
			coalesce((SELECT o.business_date FROM accounts.movement o WHERE o.entry_id = m.undoes LIMIT 1), m.business_date), m.kind, m.amount::numeric,
			coalesce(m.payment_type = ANY($4), false), m.undoes IS NOT NULL`+seenFrom+`m.id > $1 AND m.id < $2 ORDER BY m.id LIMIT $3`, after, until, limit, cash)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s Seen, err error) {
		return s, r.Scan(&s.ID, &s.Account, &s.Client, &s.Currency, &s.Day, &s.Kind, &s.Amount, &s.Cash, &s.Undoes)
	})
}

func cashTypes(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	types, err := organisation.PaymentTypes(ctx, q)
	list := []uuid.UUID{}
	for _, t := range types {
		if t.IsCash {
			list = append(list, t.Id)
		}
	}
	return list, err
}

// Paid is one payment of a client, for somebody who looks at it closely.
type Paid struct {
	At      time.Time
	Day     day.Date
	Entry   uuid.UUID
	Kind    coreapi.MovementKind
	Cash    bool
	Amount  decimal.Decimal
	Account string
	Receipt *string
}

// PaidBy gives the payments of a client on some days, the newest first and
// without those that were taken back.
func PaidBy(ctx context.Context, q database.Querier, client uuid.UUID, currency string, from, until day.Date, limit int) ([]Paid, error) {
	cash, err := cashTypes(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT uuid_extract_timestamp(m.id), m.business_date, m.entry_id, m.kind, coalesce(m.payment_type = ANY($6), false), m.amount::numeric, a.number, m.receipt
		FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id LEFT JOIN accounts.account t ON t.id = m.other_id
		WHERE m.kind IN ('deposit', 'withdrawal', 'transfer', 'loan') AND t.client_id IS DISTINCT FROM a.client_id AND a.client_id = $1 AND a.currency = $2
			AND m.business_date BETWEEN $3 AND $4 AND m.id >= $5 AND m.undoes IS NULL`+notUndone+` ORDER BY m.id DESC LIMIT $7`, client, currency, from, until, since(from), cash, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (p Paid, err error) {
		return p, r.Scan(&p.At, &p.Day, &p.Entry, &p.Kind, &p.Cash, &p.Amount, &p.Account, &p.Receipt)
	})
}

// Sum is how many payments a client made, and how much together.
type Sum struct {
	Client uuid.UUID
	Number int
	Amount decimal.Decimal
	First  day.Date
}

// CashDeposits adds up the cash deposits of clients since a day that are at
// least one amount and below another one.
func CashDeposits(ctx context.Context, q database.Querier, list []uuid.UUID, currency string, from day.Date, least, below decimal.Decimal) ([]Sum, error) {
	cash, err := cashTypes(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT a.client_id, count(*), sum(m.amount)::numeric, min(m.business_date) FROM accounts.movement m JOIN accounts.account a ON a.id = m.account_id
		WHERE a.client_id = ANY($1) AND a.currency = $2 AND m.kind = 'deposit' AND m.payment_type = ANY($3) AND m.business_date >= $4 AND m.id >= $5
			AND m.amount >= $6::numeric AND m.amount < $7::numeric AND m.undoes IS NULL`+notUndone+` GROUP BY 1`, list, currency, cash, from, since(from), least, below)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s Sum, err error) {
		return s, r.Scan(&s.Client, &s.Number, &s.Amount, &s.First)
	})
}

// Woken gives the accounts that slept, or whose money was unclaimed, and that
// work again since a key of the audit trail.
func Woken(ctx context.Context, q database.Querier, after, until uuid.UUID) ([]uuid.UUID, error) {
	return ids(ctx, q, `SELECT DISTINCT record_id FROM platform.audit_line WHERE id > $1 AND id < $2 AND kind = 'change' AND record_type = '`+Record+`'
		AND action = 'accounts.status.change' AND old_values->>'status' IN ('dormant', 'unclaimed') AND new_values->>'status' = 'active'`, after, until)
}

// Before is what happened to a client and an account before a payment, for
// those who hold back a risky one.
type Before struct {
	First   *day.Date       // when the first account of the client began
	In, Out decimal.Decimal // of other people or in cash, on the days that were asked
	Today   decimal.Decimal // what left today
	WokenOn *time.Time
}

// Earlier looks back some days from today. It reads only rows of this client.
func Earlier(ctx context.Context, q database.Querier, client, account uuid.UUID, currency string, today day.Date, days int, wokenSince time.Time) (b Before, err error) {
	from := today.Add(1 - days)
	err = q.QueryRow(ctx, `SELECT (SELECT min(active_on) FROM accounts.account WHERE client_id = $1), p.came, p.went, p.today,
			(SELECT max(uuid_extract_timestamp(l.id)) FROM platform.audit_line l WHERE l.record_type = '`+Record+`' AND l.record_id = $2 AND l.id >= platform.first_key_of($7)
				AND l.kind = 'change' AND l.action = 'accounts.status.change' AND l.old_values->>'status' IN ('dormant', 'unclaimed') AND l.new_values->>'status' = 'active')
		FROM (SELECT coalesce(sum(m.amount) FILTER (WHERE m.amount > 0 AND m.kind <> 'loan'), 0)::numeric AS came, coalesce(-sum(m.amount) FILTER (WHERE m.amount < 0), 0)::numeric AS went,
				coalesce(-sum(m.amount) FILTER (WHERE m.amount < 0 AND m.business_date = $4), 0)::numeric AS today
			`+seenFrom+`a.client_id = $1 AND a.currency = $3 AND m.business_date >= $5 AND m.id >= $6 AND m.undoes IS NULL`+notUndone+`) p`,
		client, account, currency, today, from, since(from), wokenSince).Scan(&b.First, &b.In, &b.Out, &b.Today, &b.WokenOn)
	return b, err
}
