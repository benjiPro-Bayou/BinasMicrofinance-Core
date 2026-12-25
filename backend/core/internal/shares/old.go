package shares

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

// Old is a share account that comes from another system.
type Old struct {
	Number                 string // there
	Client, Product, Money uuid.UUID
	Currency               string
	Lots                   []OldLot
}

// OldLot is shares that were bought together, as many as are left of them.
type OldLot struct {
	Shares   int64
	Price    decimal.Decimal // that was paid for one
	BoughtOn day.Date
}

// Brought is what became of an old account: the key, or everything that is
// wrong.
type Brought struct {
	ID    uuid.UUID
	Wrong []httpapi.Problem
}

func (b *Brought) no(field, code, text string) {
	b.Wrong = append(b.Wrong, httpapi.Problem{Field: field, Code: code, Message: text})
}

type arriving struct {
	account
	terms products.ShareTerms
	paid  []decimal.Decimal // for each lot
	sum   decimal.Decimal
}

// Bring adds share accounts from another system, hundreds in one go. The
// opening balances of the ledger hold what was paid for them in one sum
// already, so each account takes its part out of that sum. A trial writes
// nothing.
func Bring(ctx context.Context, tx pgx.Tx, c change.Record, trial bool, list []Old) ([]Brought, error) {
	out, all, today := make([]Brought, len(list)), make([]arriving, len(list)), c.BusinessDate
	people, savings, known := []uuid.UUID{}, []uuid.UUID{}, map[uuid.UUID]products.ShareTerms{}
	for _, o := range list {
		people, savings = append(people, o.Client), append(savings, o.Money)
	}
	who, err := clients.Shorts(ctx, tx, people)
	if err != nil {
		return nil, err
	}
	pays, err := accounts.Briefs(ctx, tx, savings)
	if err != nil {
		return nil, err
	}
	type pair struct{ client, product uuid.UUID }
	has := map[pair]bool{}
	rows, err := tx.Query(ctx, `SELECT client_id, product_id FROM shares.account WHERE client_id = ANY($1) AND status = 'active'`, people)
	if err != nil {
		return nil, err
	}
	var p pair
	if _, err := pgx.ForEachRow(rows, []any{&p.client, &p.product}, func() error { has[p] = true; return nil }); err != nil {
		return nil, err
	}
	left := map[uuid.UUID]int64{}
	for n, o := range list {
		b := &out[n]
		if b.ID, err = uuid.NewV7(); err != nil {
			return nil, err
		}
		t, there := known[o.Product]
		if !there {
			if t, err = products.SharesOf(ctx, tx, o.Product, today); err != nil {
				return nil, err
			}
			known[o.Product] = t
			if left[o.Product], err = toIssue(ctx, tx, t, trial); err != nil {
				return nil, err
			}
		}
		client, there := who[o.Client]
		a := arriving{terms: t, account: account{id: b.ID, client: o.Client, office: client.Office, product: o.Product, money: o.Money, control: t.Equity, status: coreapi.ShareActive}}
		switch {
		case !there:
			b.no("client", "not_found", "this client does not exist")
			continue
		case t.Product == uuid.Nil:
			b.no("product", "item_not_active", "this product does not count today")
			continue
		case client.Status != coreapi.ClientActive:
			b.no("client", "client_not_active", "this client is not active")
		case has[pair{o.Client, o.Product}]:
			b.no("client", "has_shares", "this client has an account for these shares already")
		}
		if a.currency = t.Currency.Code(); o.Currency != a.currency {
			b.no("currency", "field_wrong", "this product has "+a.currency)
		}
		if err := moneyIn(pays, o.Money, o.Client, a.currency); err != nil {
			b.no("money", "not_own_savings", "choose an open savings account of the same client in the same currency")
		}
		for i, l := range o.Lots {
			at := fmt.Sprintf("lots.%d.", i)
			paid := l.Price.Mul(whole(l.Shares))
			switch {
			case l.Shares < 1:
				b.no(at+"shares", "too_little", "write a number above zero")
			case !l.Price.IsPositive() || !l.Price.Equal(l.Price.Round(int32(t.Currency.Decimals()))):
				b.no(at+"price", "amount_wrong", "write an amount above zero with the decimals of the currency")
			case today.Before(l.BoughtOn):
				b.no(at+"bought_on", "date_wrong", "this day has not come yet")
			}
			if a.openedOn.IsZero() || l.BoughtOn.Before(a.openedOn) {
				a.openedOn = l.BoughtOn
			}
			a.shares, a.paid, a.sum = a.shares+l.Shares, append(a.paid, paid), a.sum.Add(paid)
		}
		if len(b.Wrong) == 0 && a.shares > left[o.Product] {
			b.no("lots.0.shares", "too_much", fmt.Sprintf("only %d shares can still be issued", left[o.Product]))
		}
		if len(b.Wrong) == 0 {
			left[o.Product] -= a.shares
			has[pair{o.Client, o.Product}] = true
		}
		all[n] = a
	}
	old, at, good := []numbers.Before{}, []int{}, []int{}
	for n := range out {
		if len(out[n].Wrong) == 0 {
			old, at = append(old, numbers.Before{Kind: coreapi.NumberShare, Record: out[n].ID, Number: list[n].Number}), append(at, n)
		}
	}
	wrong, err := numbers.AddOld(ctx, tx, c, trial, old)
	if err != nil {
		return nil, err
	}
	for i, w := range wrong {
		if p := (httpapi.Problem{}); errors.As(w, &p) {
			out[at[i]].Wrong = append(out[at[i]].Wrong, p)
		} else {
			good = append(good, at[i])
		}
	}
	if trial || len(good) == 0 {
		return out, nil
	}
	return out, write(ctx, tx, c, list, all, good, func(id uuid.UUID) string { return who[id].Name + " (" + who[id].Number + ")" })
}

// toIssue says how many shares of a product can still go to clients.
func toIssue(ctx context.Context, tx pgx.Tx, t products.ShareTerms, trial bool) (left int64, err error) {
	if t.Product == uuid.Nil {
		return 0, nil
	}
	if trial {
		return left, tx.QueryRow(ctx, `SELECT $2::bigint - coalesce((SELECT shares FROM shares.issued WHERE product_id = $1), 0)`, t.Product, t.ToIssue).Scan(&left)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO shares.issued (product_id, shares) VALUES ($1, 0) ON CONFLICT DO NOTHING`, t.Product); err != nil {
		return 0, err
	}
	return left, tx.QueryRow(ctx, `SELECT $2::bigint - shares FROM shares.issued WHERE product_id = $1 FOR UPDATE`, t.Product, t.ToIssue).Scan(&left)
}

func write(ctx context.Context, tx pgx.Tx, c change.Record, list []Old, all []arriving, good []int, name func(uuid.UUID) string) error {
	wants, entries, q := make([]numbers.Want, len(good)), make([]ledger.Entry, len(good)), &database.Queue{Tx: tx}
	for i, n := range good {
		a := all[n]
		wants[i] = numbers.Want{Kind: coreapi.NumberShare, Record: a.id, Office: a.office, Product: a.terms.Code, Currency: a.currency}
		sum, err := money.FromDecimal(a.sum, a.terms.Currency)
		if err != nil {
			return err
		}
		entries[i] = ledger.Entry{Source: "shares.opening", SourceID: a.id, Office: a.office, Lines: []ledger.Line{{Office: a.office, Account: a.control, Debit: sum}, {Office: a.office, Account: a.control, Customer: a.id, Credit: sum}}}
	}
	given, err := numbers.GiveMany(ctx, tx, c, wants)
	if err != nil {
		return err
	}
	for i, n := range good {
		a := all[n]
		if err := ledger.OpenCustomer(ctx, q, c, ledger.CustomerAccount{ID: a.id, Account: a.control, Office: a.office, Currency: a.currency}); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO shares.account (id, number, client_id, office_id, product_id, currency, money_id, control_id, status, shares, opened_on, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'active', $9, $10, 1, $11)`,
			a.id, given[i], a.client, a.office, a.product, a.currency, a.money, a.control, a.shares, a.openedOn, c.ID); err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `UPDATE shares.issued SET shares = shares + $2 WHERE product_id = $1`, a.product, a.shares); err != nil {
			return err
		}
		if err := audit.Changed(ctx, q, c, audit.Line{Record: Record, ID: a.id, Office: a.office, New: map[string]any{"name": name(a.client), "number": given[i], "old number": list[n].Number, "what": "came from the old system",
			"product": a.terms.Name, "shares now": a.shares, "amount": a.currency + " " + a.sum.StringFixed(int32(a.terms.Currency.Decimals()))}}); err != nil {
			return err
		}
	}
	if err := q.Send(ctx); err != nil {
		return err
	}
	booked, err := ledger.PostMany(ctx, tx, c, entries)
	if err != nil {
		return err
	}
	for _, n := range good {
		a := all[n]
		for i, l := range list[n].Lots {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if _, err := q.Exec(ctx, `INSERT INTO shares.movement (id, account_id, entry_id, kind, shares, price, amount, charges, business_date, value_on, change_id) VALUES ($1, $2, $3, 'opening', $4, $5, $6, 0, $7, $8, $9)`,
				id, a.id, booked[a.id].ID, l.Shares, l.Price, a.paid[i], c.BusinessDate, l.BoughtOn, c.ID); err != nil {
				return err
			}
			if _, err := q.Exec(ctx, `INSERT INTO shares.lot (id, account_id, bought_on, price, shares, left_over, paid) VALUES ($1, $2, $3, $4, $5, $5, $6)`, id, a.id, l.BoughtOn, l.Price, l.Shares, a.paid[i]); err != nil {
				return err
			}
		}
	}
	return q.Send(ctx)
}

// SumsOfOld gives how many of these accounts are there, the shares they
// brought and what was paid for them.
func SumsOfOld(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, shares decimal.Decimal, paid map[string]decimal.Decimal, err error) {
	rows, err := q.Query(ctx, `SELECT a.currency, count(DISTINCT a.id), sum(m.shares), sum(m.amount) FROM shares.account a JOIN shares.movement m ON m.account_id = a.id AND m.kind = 'opening' WHERE a.id = ANY($1) GROUP BY a.currency`, ids)
	if err != nil {
		return 0, shares, nil, err
	}
	paid = map[string]decimal.Decimal{}
	var currency string
	var count int
	var some, amount decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&currency, &count, &some, &amount}, func() error {
		n, shares, paid[currency] = n+count, shares.Add(some), amount
		return nil
	})
	return n, shares, paid, err
}
