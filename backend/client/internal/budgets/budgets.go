// Package budgets knows for what a client spent money, the limits of each
// month, and which levels were told. What was spent is added up from the
// payments that the core gives, each time again, so a category that changes
// and money that came back are right at once.
package budgets

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/platform/httpapi"
)

// All are the categories in the order of the app.
var All = []clientapi.PayCategory{clientapi.CategoryFood, clientapi.CategoryTransport, clientapi.CategoryBills, clientapi.CategoryShopping, clientapi.CategoryFamily,
	clientapi.CategoryHealth, clientapi.CategorySchool, clientapi.CategoryFun, clientapi.CategoryOther}

var errLimit = httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "limit_form", Message: "a limit is an amount above zero"}

// Counts: a move between own accounts and the payment of a loan are not spent.
func Counts(kind clientapi.PayKind) bool {
	return kind == clientapi.PayPerson || kind == clientapi.PayToBank || kind == clientapi.PayToBiller
}

// usual is for what a payment is when nobody said it.
func usual(kind clientapi.PayKind) clientapi.PayCategory {
	switch kind {
	case clientapi.PayToBiller:
		return clientapi.CategoryBills
	case clientapi.PayPerson:
		return clientapi.CategoryFamily
	default:
		return clientapi.CategoryOther
	}
}

// Suggest fills in the category of a new payment: what the last payment to
// this biller was for, or what such payments usually are.
func Suggest(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, kind clientapi.PayKind, place *uuid.UUID) (*clientapi.PayCategory, error) {
	if !Counts(kind) {
		return nil, nil
	}
	c := usual(kind)
	if kind != clientapi.PayToBiller || place == nil {
		return &c, nil
	}
	err := pool.QueryRow(ctx, `SELECT category FROM budgets.payment WHERE client_id = $1 AND place_id = $2 ORDER BY changed_at DESC LIMIT 1`, client, *place).Scan(&c)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return &c, err
}

// Say keeps for what a payment was.
func Say(ctx context.Context, pool *pgxpool.Pool, client, payment uuid.UUID, c clientapi.PayCategory, place *uuid.UUID) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO budgets.payment AS p (payment_id, client_id, category, place_id) VALUES ($1, $2, $3, $4)
		ON CONFLICT (payment_id) DO UPDATE SET category = excluded.category, place_id = coalesce(excluded.place_id, p.place_id), changed_at = clock_timestamp() WHERE p.client_id = excluded.client_id`, payment, client, c, place)
	return err
}

// Fill writes the category on each payment that counts.
func Fill(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, list []clientapi.Receipt) error {
	ids := []uuid.UUID{}
	for _, p := range list {
		if Counts(p.Kind) {
			ids = append(ids, p.Id)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := pool.Query(ctx, `SELECT payment_id, category FROM budgets.payment WHERE client_id = $1 AND payment_id = ANY($2)`, client, ids)
	if err != nil {
		return err
	}
	said := map[uuid.UUID]clientapi.PayCategory{}
	var id uuid.UUID
	var c clientapi.PayCategory
	if _, err := pgx.ForEachRow(rows, []any{&id, &c}, func() error { said[id] = c; return nil }); err != nil {
		return err
	}
	for n, p := range list {
		if !Counts(p.Kind) {
			continue
		}
		c, there := said[p.Id]
		if !there {
			c = usual(p.Kind)
		}
		list[n].Category = &c
	}
	return nil
}

// Month adds up the payments of a month that Fill has seen.
func Month(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, month, currency string, list []clientapi.Receipt) (out clientapi.Budgets, err error) {
	out = clientapi.Budgets{Month: month, Currency: currency, Items: []clientapi.Budget{}}
	spent := map[clientapi.PayCategory]decimal.Decimal{}
	for _, p := range list {
		if p.Category == nil || p.Currency != currency {
			continue
		}
		total, err := decimal.NewFromString(p.Total)
		if err != nil {
			return out, err
		}
		back, err := decimal.NewFromString(p.Returned)
		if err != nil {
			return out, err
		}
		spent[*p.Category] = spent[*p.Category].Add(total).Sub(back)
	}
	type limit struct {
		most    *decimal.Decimal
		level   int
		repeats bool
	}
	limits := map[clientapi.PayCategory]limit{}
	// The newest row up to this month. One of an older month only if it repeats.
	rows, err := pool.Query(ctx, `
		SELECT DISTINCT ON (category) category, CASE WHEN month = $2 OR repeats THEN most END, level, repeats FROM budgets.budget
		WHERE client_id = $1 AND month <= $2 ORDER BY category, month DESC`, client, month)
	if err != nil {
		return out, err
	}
	var c clientapi.PayCategory
	var l limit
	if _, err := pgx.ForEachRow(rows, []any{&c, &l.most, &l.level, &l.repeats}, func() error { limits[c] = l; l.most = nil; return nil }); err != nil {
		return out, err
	}
	for _, c := range All {
		b := clientapi.Budget{Category: c, Spent: written(spent[c]), Repeats: true}
		if l := limits[c]; l.most != nil {
			most, level := written(*l.most), l.level
			b.Limit, b.Level, b.Repeats = &most, &level, l.repeats
		}
		out.Items = append(out.Items, b)
	}
	return out, nil
}

// written keeps small parts that a currency with three of them has.
func written(d decimal.Decimal) string {
	if d.Equal(d.Round(2)) {
		return d.StringFixed(2)
	}
	return d.String()
}

// Save sets a limit from a month on, or takes it away. Older months keep theirs.
func Save(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, month string, in clientapi.BudgetInput) error {
	var most *decimal.Decimal
	if in.Limit != nil {
		d, err := decimal.NewFromString(*in.Limit)
		if err != nil || !d.IsPositive() || d.GreaterThanOrEqual(decimal.New(1, 15)) || !d.Equal(d.Round(4)) {
			return errLimit
		}
		most = &d
	}
	level, repeats := 80, true
	if in.Level != nil {
		level = int(*in.Level)
	}
	if in.Repeats != nil {
		repeats = *in.Repeats
	}
	_, err := pool.Exec(ctx, `INSERT INTO budgets.budget (client_id, category, month, most, level, repeats) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (client_id, category, month) DO UPDATE SET most = excluded.most, level = excluded.level, repeats = excluded.repeats`, client, in.Category, month, most, level, repeats)
	return err
}

// Level is one that was reached and is not told yet.
type Level struct {
	Category clientapi.PayCategory
	Full     bool
	level    int
	month    string
}

// Reached finds the levels that were passed, each one once in a month, and
// those of before that the core did not take.
func Reached(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, b clientapi.Budgets) (out []Level, err error) {
	for _, x := range b.Items {
		if x.Limit == nil {
			continue
		}
		spent, err := decimal.NewFromString(x.Spent)
		if err != nil {
			return nil, err
		}
		most, err := decimal.NewFromString(*x.Limit)
		if err != nil {
			return nil, err
		}
		for _, level := range []int{*x.Level, 100} {
			if spent.Shift(2).LessThan(most.Mul(decimal.NewFromInt(int64(level)))) {
				continue
			}
			if _, err := pool.Exec(ctx, `INSERT INTO budgets.told (client_id, category, month, level) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`, client, x.Category, b.Month, level); err != nil {
				return nil, err
			}
		}
	}
	// Whoever takes a level has half a minute for it, so that two visits at the same moment do not both tell it.
	rows, err := pool.Query(ctx, `UPDATE budgets.told SET taken_until = clock_timestamp() + interval '35 seconds' WHERE client_id = $1 AND month = $2 AND sent_at IS NULL AND taken_until < clock_timestamp() RETURNING category, level`, client, b.Month)
	if err != nil {
		return nil, err
	}
	l := Level{month: b.Month}
	_, err = pgx.ForEachRow(rows, []any{&l.Category, &l.level}, func() error { l.Full = l.level == 100; out = append(out, l); return nil })
	// The limit says more than the level before it.
	slices.SortFunc(out, func(a, b Level) int { return b.level - a.level })
	return out, err
}

// Told writes that the core took the message.
func Told(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, l Level) error {
	_, err := pool.Exec(ctx, `UPDATE budgets.told SET sent_at = clock_timestamp() WHERE client_id = $1 AND category = $2 AND month = $3 AND level = $4`, client, l.Category, l.month, l.level)
	return err
}

// Free gives a level back that could not be told, so that the next try finds it.
func Free(ctx context.Context, pool *pgxpool.Pool, client uuid.UUID, l Level) {
	_, _ = pool.Exec(ctx, `UPDATE budgets.told SET taken_until = '-infinity' WHERE client_id = $1 AND category = $2 AND month = $3 AND level = $4`, client, l.Category, l.month, l.level)
}
