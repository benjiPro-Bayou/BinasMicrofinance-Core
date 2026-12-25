package shares

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

type dividend struct {
	id, product, paidFrom uuid.UUID
	currency              string
	from, until           day.Date // the last day counts too
	each, pool            *decimal.Decimal
	status                coreapi.DividendStatus
	declaredOn            day.Date
	reason                *string
	holders, leftOut      *int
	shareDays             *int64
	gross, tax, net       *decimal.Decimal
	version               int
}

func dividends(ctx context.Context, q database.Querier, rest string, args ...any) ([]dividend, error) {
	rows, err := q.Query(ctx, `SELECT d.id, d.product_id, d.paid_from, d.currency, d.from_on, d.until_on, d.each, d.pool, d.status, d.declared_on, d.reason, d.holders, d.left_out, d.share_days, d.gross, d.tax, d.net, d.version FROM shares.dividend d `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (d dividend, err error) {
		return d, r.Scan(&d.id, &d.product, &d.paidFrom, &d.currency, &d.from, &d.until, &d.each, &d.pool, &d.status, &d.declaredOn, &d.reason, &d.holders, &d.leftOut, &d.shareDays, &d.gross, &d.tax, &d.net, &d.version)
	})
}

// part is what one account gets.
type part struct {
	account, office uuid.UUID
	calculation.Payout
}

// result is a dividend that is worked out.
type result struct {
	parts           []part
	leftOut         int
	shareDays       int64
	gross, tax, net decimal.Decimal
}

func value(d *decimal.Decimal) decimal.Decimal {
	if d == nil {
		return decimal.Zero
	}
	return *d
}

// workOut gives every holder a part. Days with shares count, so who came later
// or gave shares back gets less. It changes nothing.
func workOut(ctx context.Context, q database.Querier, t products.ShareTerms, d dividend) (out result, err error) {
	rows, err := q.Query(ctx, `
		SELECT a.id, a.client_id, a.office_id, a.opened_on, sum(m.shares * ($3::date + 1 - greatest(m.value_on, $2::date)))::bigint
		FROM shares.account a JOIN shares.movement m ON m.account_id = a.id AND m.value_on <= $3
		WHERE a.product_id = $1 GROUP BY a.id HAVING sum(m.shares * ($3::date + 1 - greatest(m.value_on, $2::date))) > 0 ORDER BY a.id`, d.product, d.from, d.until)
	if err != nil {
		return out, err
	}
	type holder struct {
		part
		client uuid.UUID
		opened day.Date
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (h holder, err error) {
		return h, r.Scan(&h.account, &h.client, &h.office, &h.opened, &h.ShareDays)
	})
	if err != nil {
		return out, err
	}
	var list []part
	for some := range slices.Chunk(all, 1000) {
		var ids []uuid.UUID
		for _, h := range some {
			ids = append(ids, h.client)
		}
		who, err := clients.Shorts(ctx, q, ids)
		if err != nil {
			return out, err
		}
		for _, h := range some {
			if h.opened.DaysTo(d.until) < t.ActiveDays || !t.Inactive && who[h.client].Status != coreapi.ClientActive {
				out.leftOut++
				continue
			}
			list = append(list, h.part)
		}
	}
	if len(list) == 0 {
		return out, nil
	}
	days := make([]int64, len(list))
	for n, p := range list {
		days[n] = p.ShareDays
	}
	percents := make([]decimal.Decimal, len(t.Taxes.Client))
	for n, tax := range t.Taxes.Client {
		percents[n] = tax.Percent
	}
	paid, err := calculation.Dividend{From: d.from, Until: d.until.Add(1), Each: value(d.each), Pool: value(d.pool), Taxes: percents, Rounding: t.Rounding}.Pay(days)
	if err != nil {
		return out, err
	}
	for n, p := range paid {
		if !p.Gross.IsPositive() { // less than the smallest coin
			out.leftOut++
			continue
		}
		list[n].Payout = p
		out.parts = append(out.parts, list[n])
		out.shareDays += p.ShareDays
		out.gross, out.tax, out.net = out.gross.Add(p.Gross), out.tax.Add(p.Tax), out.net.Add(p.Net)
	}
	return out, nil
}

func (t trade) figures(r result) coreapi.DividendFigures {
	return coreapi.DividendFigures{Holders: len(r.parts), LeftOut: r.leftOut, ShareDays: r.shareDays, Gross: t.text(r.gross), Tax: t.text(r.tax), Net: t.text(r.net), Currency: t.terms.Currency.Code()}
}

// asked checks the days and the amount of a dividend.
func asked(ctx context.Context, q database.Querier, today day.Date, product uuid.UUID, from, until day.Date, each, pool *string) (d dividend, t products.ShareTerms, err error) {
	if t, err = products.SharesOf(ctx, q, product, today); err != nil {
		return d, t, err
	}
	if t.Product == uuid.Nil {
		return d, t, httpapi.Wrong("product_id", "item_not_active", "this product does not count today")
	}
	if until.Before(from) {
		return d, t, httpapi.Wrong("until_on", "date_wrong", "the last day is not before the first one")
	}
	if !until.Before(today) {
		return d, t, httpapi.Wrong("until_on", "date_wrong", "the last day must be over")
	}
	if (each == nil) == (pool == nil) {
		return d, t, httpapi.Wrong("each", "field_missing", "write an amount for one share, or one amount for all together")
	}
	d = dividend{product: product, currency: t.Currency.Code(), from: from, until: until, status: coreapi.DividendDeclared, declaredOn: today, version: 1}
	field, text, to, places := "each", each, &d.each, int32(6)
	if pool != nil { // a rate for one share can be finer than the coins
		field, text, to, places = "pool", pool, &d.pool, int32(t.Currency.Decimals())
	}
	x, err := decimal.NewFromString(*text)
	if err != nil || !x.IsPositive() || !x.Equal(x.Truncate(places)) {
		return d, t, httpapi.Wrong(field, "amount_wrong", "write an amount above zero with the decimals of the currency")
	}
	*to = &x
	return d, t, nil
}

// Figures says what a dividend would cost.
func Figures(ctx context.Context, q database.Querier, p coreapi.GetDividendFiguresParams) (out coreapi.DividendFigures, err error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	d, t, err := asked(ctx, q, today, p.Product, p.From, p.Until, p.Each, p.Pool)
	if err != nil {
		return out, err
	}
	r, err := workOut(ctx, q, t, d)
	return trade{terms: t}.figures(r), err
}

func (d dividend) told(ctx context.Context, tx pgx.Tx, c change.Record, name string, more map[string]any) error {
	more["name"], more["from"], more["until"] = name, d.from, d.until
	return audit.Changed(ctx, tx, c, audit.Line{Record: DividendRecord, ID: d.id, New: more})
}

// Declare writes down a dividend. The next day end works it out.
func (m *Module) Declare(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.DividendInput) (int, error) {
	if err := record.NewID(id, 0); err != nil {
		return 0, err
	}
	d, t, err := asked(ctx, tx, c.BusinessDate, in.ProductId, in.FromOn, in.UntilOn, in.Each, in.Pool)
	if err != nil {
		return 0, err
	}
	list, err := ledger.Accounts(ctx, tx)
	if err != nil {
		return 0, err
	}
	n := slices.IndexFunc(list, func(a coreapi.LedgerAccount) bool { return a.Id == in.PaidFrom })
	if n < 0 || list[n].Header || list[n].Kind != coreapi.Equity && list[n].Kind != coreapi.Expense {
		return 0, httpapi.Wrong("paid_from", "account_wrong", "choose an account for equity or expenses")
	}
	if _, err := ledger.AccountFor(ctx, tx, ledger.DividendPayable); err != nil {
		return 0, err
	}
	d.id, d.paidFrom = id, in.PaidFrom
	r, err := workOut(ctx, tx, t, d)
	if err != nil {
		return 0, err
	}
	if len(r.parts) == 0 {
		return 0, problem("nobody_holds", "nobody gets anything for these days")
	}
	if err := ledger.Moves(ctx, tx, c, d.currency, r.gross); err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO shares.dividend (id, product_id, currency, from_on, until_on, each, pool, paid_from, status, declared_on, version, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, 1, $11)`,
		id, d.product, d.currency, d.from, d.until, d.each, d.pool, d.paidFrom, d.status, d.declaredOn, c.ID)
	if database.Constraint(err) == "dividend_product_id_daterange_excl" {
		return 0, httpapi.Wrong("from_on", "days_paid", "another dividend of these shares counts some of these days")
	} else if err != nil {
		return 0, err
	}
	f := trade{terms: t}.figures(r)
	return 1, d.told(ctx, tx, c, t.Name, map[string]any{"what": "declared", "holders": f.Holders, "amount": f.Currency + " " + f.Gross})
}

// End takes back a dividend that is not worked out yet.
func (m *Module) End(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.AccountStopEnd) (int, error) {
	if err := record.Texts(map[string]*string{"reason": &in.Reason}); err != nil {
		return 0, err
	}
	list, err := dividends(ctx, tx, `WHERE d.id = $1 FOR UPDATE`, id)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, record.NotFound
	}
	d := list[0]
	if d.status != coreapi.DividendDeclared {
		return 0, problem("status_wrong", "this dividend is paid or ended already")
	}
	if _, err := tx.Exec(ctx, `UPDATE shares.dividend SET status = 'ended', reason = $2, version = version + 1, change_id = $3 WHERE id = $1`, id, in.Reason, c.ID); err != nil {
		return 0, err
	}
	names, err := products.Names(ctx, tx, []uuid.UUID{d.product})
	if err != nil {
		return 0, err
	}
	return d.version + 1, d.told(ctx, tx, c, names[d.product], map[string]any{"what": "ended", "reason": in.Reason})
}

// Work gives every holder a part of the dividends that were declared, and
// books what is owed to them now, in one entry for each office.
func (m *Module) Work(ctx context.Context, tx pgx.Tx, c change.Record) error {
	list, err := dividends(ctx, tx, `WHERE d.status = 'declared' ORDER BY d.id FOR UPDATE`)
	if err != nil {
		return err
	}
	for _, d := range list {
		t, err := products.SharesOf(ctx, tx, d.product, c.BusinessDate)
		if err != nil {
			return err
		}
		r, err := workOut(ctx, tx, t, d)
		if err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"shares", "payout"}, []string{"dividend_id", "account_id", "office_id", "share_days", "gross", "taxes", "net"}, pgx.CopyFromSlice(len(r.parts), func(n int) ([]any, error) {
			p := r.parts[n]
			return []any{d.id, p.account, p.office, p.ShareDays, p.Gross, p.Taxes, p.Net}, nil
		})); err != nil {
			return err
		}
		if err := d.owe(ctx, tx, c, t, r.parts); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE shares.dividend SET status = CASE WHEN $2 = 0 THEN 'paid' ELSE 'paying' END, holders = $2, left_out = $3, share_days = $4, gross = $5, tax = $6, net = $7, version = version + 1, change_id = $8 WHERE id = $1`,
			d.id, len(r.parts), r.leftOut, r.shareDays, r.gross, r.tax, r.net, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// owe books a dividend: it goes from the account that bears it to what the
// institution owes the clients and the tax office.
func (d dividend) owe(ctx context.Context, tx pgx.Tx, c change.Record, t products.ShareTerms, parts []part) error {
	owed, err := ledger.AccountFor(ctx, tx, ledger.DividendPayable)
	if err != nil {
		return err
	}
	type sums struct {
		gross, net decimal.Decimal
		taxes      []decimal.Decimal
	}
	offices, order := map[uuid.UUID]*sums{}, []uuid.UUID{}
	for _, p := range parts {
		s, there := offices[p.office]
		if !there {
			s = &sums{taxes: make([]decimal.Decimal, len(p.Taxes))}
			offices[p.office], order = s, append(order, p.office)
		}
		s.gross, s.net = s.gross.Add(p.Gross), s.net.Add(p.Net)
		for n, x := range p.Taxes {
			s.taxes[n] = s.taxes[n].Add(x)
		}
	}
	for _, office := range order {
		s, b := offices[office], &trade{terms: t}
		b.put(office, d.paidFrom, uuid.Nil, s.gross.Neg())
		b.put(office, owed, uuid.Nil, s.net)
		for n, tax := range t.Taxes.Client {
			b.put(office, tax.To, uuid.Nil, s.taxes[n])
		}
		b.own(office, t.Taxes.Own, s.gross)
		if b.err != nil {
			return b.err
		}
		if _, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "shares.dividend", SourceID: d.id, Office: office, Lines: b.lines}); err != nil {
			return err
		}
	}
	return nil
}

// Payable gives the payouts that are still to be made.
func Payable(ctx context.Context, tx pgx.Tx, _ day.Date, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM shares.payout WHERE status = 'open' AND id > $1 ORDER BY id LIMIT $2`, after, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// PayOut brings dividends to the savings accounts. When an account cannot
// take the money, it waits until somebody chooses another one.
func (m *Module) PayOut(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	owed, err := ledger.AccountFor(ctx, tx, ledger.DividendPayable)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT p.id, p.dividend_id, p.office_id, p.net, a.money_id, a.product_id FROM shares.payout p JOIN shares.account a ON a.id = p.account_id WHERE p.id = ANY($1) AND p.status = 'open' ORDER BY a.money_id, p.id FOR UPDATE OF p`, ids)
	if err != nil {
		return err
	}
	type payout struct {
		id, dividend, office, money, product uuid.UUID
		net                                  decimal.Decimal
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (p payout, err error) {
		return p, r.Scan(&p.id, &p.dividend, &p.office, &p.net, &p.money, &p.product)
	})
	if err != nil {
		return err
	}
	known, touched := map[uuid.UUID]products.ShareTerms{}, []uuid.UUID{}
	for _, p := range list {
		t, there := known[p.product]
		if !there {
			if t, err = products.SharesOf(ctx, tx, p.product, c.BusinessDate); err != nil {
				return err
			}
			known[p.product] = t
		}
		if !slices.Contains(touched, p.dividend) {
			touched = append(touched, p.dividend)
		}
		var entry *uuid.UUID
		if p.net.IsPositive() {
			b := &trade{terms: t}
			b.put(p.office, owed, uuid.Nil, p.net.Neg())
			if b.err != nil {
				return b.err
			}
			var done ledger.Booked
			err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) (err error) {
				done, err = m.Accounts.Book(ctx, tx, c, accounts.Other{Account: p.money, Kind: coreapi.MoveDividend, Amount: p.net, Source: "shares.payout", SourceID: p.id, Lines: b.lines, What: "dividend"})
				return err
			})
			var why httpapi.Problem
			if errors.As(err, &why) {
				if _, err := tx.Exec(ctx, `UPDATE shares.payout SET status = 'waits', note = $2 WHERE id = $1`, p.id, why.Message); err != nil {
					return err
				}
				continue
			} else if err != nil {
				return err
			}
			entry = &done.ID
		}
		if _, err := tx.Exec(ctx, `UPDATE shares.payout SET status = 'paid', paid_on = $2, entry_id = $3, note = NULL WHERE id = $1`, p.id, c.BusinessDate, entry); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE shares.dividend d SET status = 'paid', version = version + 1, change_id = $2 WHERE id = ANY($1) AND status = 'paying' AND NOT EXISTS (SELECT FROM shares.payout p WHERE p.dividend_id = d.id AND p.status <> 'paid')`, touched, c.ID)
	return err
}
