package accounts

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/record"
)

// What a client sees of the own accounts in the app.

const alone = ` AND a.status NOT IN ('closed', 'withdrawn') AND NOT EXISTS (SELECT FROM accounts.person p WHERE p.account_id = a.id AND p.role = 'owner' AND p.until_on IS NULL)`

// Own gives the accounts of every kind that only this client owns. With an id
// it gives this one or nothing.
func Own(ctx context.Context, q database.Querier, client uuid.UUID, id *uuid.UUID) ([]coreapi.Account, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := read(ctx, q, `WHERE a.client_id = $1 AND ($2::uuid IS NULL OR a.id = $2)`+alone+` ORDER BY a.id LIMIT 200`, client, id)
	if err != nil {
		return nil, err
	}
	all, err := look(ctx, q, list, today)
	if err != nil {
		return nil, err
	}
	return show(ctx, q, all)
}

// Line is one movement with the balance after it.
type Line struct {
	ID              uuid.UUID
	Date            day.Date
	Kind            string
	Amount, Balance decimal.Decimal
	Text            *string
	Undone, Undoes  bool
}

// Most lines that one statement may have.
const Most = 5000

// Lines gives the movements between two days, the oldest first, with the
// balances before and after. They come from the ledger of now and what was
// booked since, so they fit it always.
func Lines(ctx context.Context, q database.Querier, id uuid.UUID, from, until day.Date) (start, end decimal.Decimal, out []Line, err error) {
	money, err := ledger.Balances(ctx, q, []uuid.UUID{id})
	if err != nil {
		return start, end, nil, err
	}
	var since0, after decimal.Decimal
	if err := q.QueryRow(ctx, `SELECT coalesce(sum(amount), 0), coalesce(sum(amount) FILTER (WHERE business_date > $4), 0) FROM accounts.movement WHERE account_id = $1 AND id >= $2 AND business_date >= $3`, id, since(from), from, until).Scan(&since0, &after); err != nil {
		return start, end, nil, err
	}
	start, end = money[id].Balance.Sub(since0), money[id].Balance.Sub(after)
	rows, err := q.Query(ctx, `
		SELECT m.id, m.kind, m.amount, m.business_date, m.other_id, m.charge_id, m.reference, m.undoes IS NOT NULL, EXISTS (SELECT FROM accounts.undone u WHERE u.entry_id = m.entry_id)
		FROM accounts.movement m WHERE m.account_id = $1 AND m.id >= $2 AND m.business_date BETWEEN $3 AND $4 ORDER BY m.business_date, m.id LIMIT $5`, id, since(from), from, until, Most+1)
	if err != nil {
		return start, end, nil, err
	}
	var others, charges []uuid.UUID
	type more struct{ other, charge *uuid.UUID }
	var with []more
	balance := start
	out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (l Line, err error) {
		var m more
		if err := r.Scan(&l.ID, &l.Kind, &l.Amount, &l.Date, &m.other, &m.charge, &l.Text, &l.Undoes, &l.Undone); err != nil {
			return l, err
		}
		balance = balance.Add(l.Amount)
		l.Balance, with = balance, append(with, m)
		if m.other != nil {
			others = append(others, *m.other)
		}
		if m.charge != nil {
			charges = append(charges, *m.charge)
		}
		return l, nil
	})
	if err != nil {
		return start, end, nil, err
	}
	known, err := numbersOf(ctx, q, others)
	if err != nil {
		return start, end, nil, err
	}
	names, err := products.Names(ctx, q, charges)
	for n, m := range with {
		if m.charge != nil {
			name := names[*m.charge]
			out[n].Text = &name
		} else if m.other != nil {
			name := known[*m.other].Number
			out[n].Text = &name
		}
	}
	return start, end, out, err
}

// Last gives the newest movements of an account, the newest first.
func Last(ctx context.Context, q database.Querier, id uuid.UUID, number int) ([]Line, error) {
	var first *day.Date
	if err := q.QueryRow(ctx, `SELECT min(business_date) FROM (SELECT business_date FROM accounts.movement WHERE account_id = $1 ORDER BY id DESC LIMIT $2) m`, id, number).Scan(&first); err != nil || first == nil {
		return nil, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	_, _, list, err := Lines(ctx, q, id, *first, today)
	if err != nil {
		return nil, err
	}
	return Newest(list, number), nil
}

// Newest turns a list around and keeps its first ones.
func Newest[T any](list []T, number int) []T {
	out := make([]T, 0, number)
	for n := len(list) - 1; n >= 0 && len(out) < number; n-- {
		out = append(out, list[n])
	}
	return out
}

// Opened says since when a client has an account.
func Opened(ctx context.Context, q database.Querier, client, id uuid.UUID) (coreapi.Account, error) {
	list, err := Own(ctx, q, client, &id)
	if err != nil {
		return coreapi.Account{}, err
	}
	if len(list) == 0 {
		return coreapi.Account{}, record.NotFound
	}
	return list[0], nil
}
