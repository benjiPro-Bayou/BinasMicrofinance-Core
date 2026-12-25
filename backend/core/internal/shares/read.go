package shares

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

func short(id uuid.UUID, s clients.Short) coreapi.AccountClientShort {
	return coreapi.AccountClientShort{Id: id, Name: s.Name, Number: s.Number, Kind: s.Kind}
}

// filter puts the parts of a question together.
type filter struct {
	parts []string
	args  []any
}

func (f *filter) and(sql string, args ...any) {
	for _, v := range args {
		f.args = append(f.args, v)
		sql = strings.Replace(sql, "?", "$"+strconv.Itoa(len(f.args)), 1)
	}
	f.parts = append(f.parts, sql)
}

// rest ends the question: one more than fits says that there are more.
func (f *filter) rest(order string, limit int) string {
	where := ""
	if len(f.parts) > 0 {
		where = `WHERE ` + strings.Join(f.parts, ` AND `)
	}
	return where + ` ORDER BY ` + order + ` LIMIT ` + strconv.Itoa(limit+1)
}

func page[T any](list []T, limit int, id func(T) uuid.UUID) ([]T, *string) {
	if len(list) <= limit {
		return list, nil
	}
	return list[:limit], listing.Cursor{ID: id(list[limit-1])}.Text()
}

// known remembers products and names for one answer.
type known struct {
	terms map[uuid.UUID]products.ShareTerms
	today day.Date
}

func begun(ctx context.Context, q database.Querier) (known, error) {
	today, err := organisation.BusinessDate(ctx, q)
	return known{terms: map[uuid.UUID]products.ShareTerms{}, today: today}, err
}

func (k known) of(ctx context.Context, q database.Querier, product uuid.UUID) (products.ShareTerms, error) {
	t, there := k.terms[product]
	if there {
		return t, nil
	}
	t, err := products.SharesOf(ctx, q, product, k.today)
	k.terms[product] = t
	return t, err
}

func (k known) show(ctx context.Context, q database.Querier, list []account) ([]coreapi.ShareAccount, error) {
	var who, places []uuid.UUID
	for _, a := range list {
		who, places = append(who, a.client), append(places, a.office)
	}
	names, err := clients.Shorts(ctx, q, who)
	if err != nil {
		return nil, err
	}
	offices, err := organisation.OfficeNames(ctx, q, places)
	if err != nil {
		return nil, err
	}
	out := make([]coreapi.ShareAccount, len(list))
	for n, a := range list {
		t, err := k.of(ctx, q, a.product)
		if err != nil {
			return nil, err
		}
		out[n] = coreapi.ShareAccount{Id: a.id, Number: a.number, Client: short(a.client, names[a.client]), Office: coreapi.Named{Id: a.office, Name: offices[a.office]}, Product: coreapi.Named{Id: a.product, Name: t.Name},
			Currency: a.currency, Status: a.status, Shares: a.shares, Price: priced(t), Value: trade{terms: t}.text(t.Rounding.Round(t.Price.Mul(whole(a.shares)))), OpenedOn: a.openedOn, ClosedOn: a.closedOn}
	}
	return out, nil
}

// priced writes a price with the decimals of the currency, or more when the
// price has them.
func priced(t products.ShareTerms) string {
	return t.Price.StringFixed(max(int32(t.Currency.Decimals()), -t.Price.Exponent()))
}

// List gives share accounts, the newest first.
func List(ctx context.Context, q database.Querier, p coreapi.ListShareAccountsParams) (out coreapi.ShareAccountList, err error) {
	out.Items = []coreapi.ShareAccount{}
	k, err := begun(ctx, q)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	offices := reach.List(ctx)
	if p.Below != nil {
		chosen, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		offices = reach.Both(offices, chosen)
	}
	var f filter
	if offices != nil {
		f.and(`a.office_id = ANY(?)`, offices)
	}
	if p.Status != nil {
		f.and(`a.status = ?`, *p.Status)
	}
	if p.Client != nil {
		f.and(`a.client_id = ?`, *p.Client)
	}
	if p.Product != nil {
		f.and(`a.product_id = ?`, *p.Product)
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		found, who, err := accounts.Search(ctx, q, *p.Search, coreapi.NumberShare)
		if err != nil {
			return out, err
		}
		f.and(`(a.id = ANY(?) OR a.client_id = ANY(?))`, found, who)
	}
	if after != nil {
		f.and(`a.id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, f.rest(`a.id DESC`, limit), f.args...)
	if err != nil {
		return out, err
	}
	list, out.Next = page(list, limit, func(a account) uuid.UUID { return a.id })
	out.Items, err = k.show(ctx, q, list)
	return out, err
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (account, error) {
	list, err := read(ctx, q, `WHERE a.id = $1`, id)
	if err != nil {
		return account{}, err
	}
	if len(list) == 0 {
		return account{}, record.NotFound
	}
	return list[0], reach.Check(ctx, list[0].office)
}

// Get gives one share account with its last dividends.
func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.ShareAccountFull, err error) {
	a, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	k, err := begun(ctx, q)
	if err != nil {
		return out, err
	}
	shown, err := k.show(ctx, q, []account{a})
	if err != nil {
		return out, err
	}
	number, err := accounts.Names(ctx, q, []uuid.UUID{a.money})
	if err != nil {
		return out, err
	}
	list, err := lots(ctx, q, id)
	if err != nil {
		return out, err
	}
	t := k.terms[a.product]
	paid := decimal.Zero
	for _, l := range list {
		paid = paid.Add(l.paid)
	}
	out = coreapi.ShareAccountFull{Version: a.version, Account: shown[0], MoneyAccount: &coreapi.AccountShortNumber{Id: a.money, Number: number[a.money]}, Paid: trade{terms: t}.text(paid), Dividends: []coreapi.SharePayout{}, Waits: []coreapi.Waits{}}
	out.Free, out.FreeFrom = free(list, t.LockDays, k.today)
	rows, err := q.Query(ctx, `SELECT p.dividend_id, d.from_on, d.until_on, p.share_days, p.gross, p.net, p.status, p.paid_on, p.note FROM shares.payout p JOIN shares.dividend d ON d.id = p.dividend_id WHERE p.account_id = $1 ORDER BY p.id DESC LIMIT 50`, id)
	if err != nil {
		return out, err
	}
	out.Dividends, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (p coreapi.SharePayout, err error) {
		var gross, net decimal.Decimal
		err = r.Scan(&p.DividendId, &p.FromOn, &p.UntilOn, &p.ShareDays, &gross, &net, &p.Status, &p.PaidOn, &p.Note)
		x := trade{terms: t}
		p.Gross, p.Net, p.Tax = x.text(gross), x.text(net), x.text(gross.Sub(net))
		return p, err
	})
	if out.Dividends == nil {
		out.Dividends = []coreapi.SharePayout{}
	}
	return out, err
}

// Movements gives what was bought and given back, the newest first.
func Movements(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListShareMovementsParams) (out coreapi.ShareMovementList, err error) {
	out.Items = []coreapi.ShareMovement{}
	a, err := one(ctx, q, id)
	if err != nil {
		return out, err
	}
	currency, err := organisation.Currency(ctx, q, a.currency)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `SELECT m.id, m.entry_id, m.kind, m.shares, m.price, m.amount, m.charges, m.business_date, m.note, m.undoes, EXISTS (SELECT FROM shares.movement u WHERE u.undoes = m.id)
		FROM shares.movement m WHERE m.account_id = $1 AND ($2::uuid IS NULL OR m.id < $2) ORDER BY m.id DESC LIMIT $3`, id, after, limit+1)
	if err != nil {
		return out, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m coreapi.ShareMovement, err error) {
		x := trade{terms: products.ShareTerms{Currency: currency}}
		err = r.Scan(&m.Id, &m.EntryId, &m.Kind, &m.Shares, &x.terms.Price, &x.amount, &x.charges, &m.Date, &m.Note, &m.Undoes, &m.Undone)
		m.Price, m.Amount, m.Charges = priced(x.terms), x.text(x.amount), x.text(x.charges)
		return m, err
	})
	if err != nil || len(list) == 0 {
		return out, err
	}
	out.Items, out.Next = page(list, limit, func(m coreapi.ShareMovement) uuid.UUID { return m.Id })
	return out, nil
}

// Form gives the shares that a client can buy, and the accounts that can pay.
func Form(ctx context.Context, q database.Querier, client uuid.UUID) (out coreapi.ShareForm, err error) {
	who, err := holder(ctx, q, client)
	if err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	offices, err := organisation.OfficeNames(ctx, q, []uuid.UUID{who.Office})
	if err != nil {
		return out, err
	}
	out = coreapi.ShareForm{Client: short(client, who), Office: coreapi.Named{Id: who.Office, Name: offices[who.Office]}, Products: []coreapi.ShareChoice{}, Accounts: []coreapi.ShareMoneyAccount{}}
	list, err := products.ShareProducts(ctx, q, today)
	if err != nil {
		return out, err
	}
	for _, t := range list {
		if !t.Open {
			continue
		}
		x := coreapi.ShareChoice{Id: t.Product, Name: t.Name, Currency: t.Currency.Code(), Price: priced(t), Usual: int64(t.Usual), LockDays: t.LockDays, WhyNot: []string{}}
		if t.Description != "" {
			x.Description = &t.Description
		}
		for _, y := range []struct {
			n  int
			to **int64
		}{{t.Least, &x.Least}, {t.Most, &x.Most}} {
			if y.n > 0 {
				n := int64(y.n)
				*y.to = &n
			}
		}
		var has bool
		if err := q.QueryRow(ctx, `SELECT coalesce((SELECT shares FROM shares.issued WHERE product_id = $1), 0), EXISTS (SELECT FROM shares.account WHERE client_id = $2 AND product_id = $1 AND status = 'active')`, t.Product, client).Scan(&x.Left, &has); err != nil {
			return out, err
		}
		x.Left = max(int64(t.ToIssue)-x.Left, 0)
		if who.Status != coreapi.ClientActive {
			x.WhyNot = append(x.WhyNot, "The client is not active yet.")
		}
		if has {
			x.WhyNot = append(x.WhyNot, "The client has these shares already. Buy more in that account.")
		}
		if x.Left == 0 {
			x.WhyNot = append(x.WhyNot, "All shares are with clients.")
		}
		out.Products = append(out.Products, x)
	}
	money, err := accounts.Savings(ctx, q, client)
	if err != nil {
		return out, err
	}
	for _, b := range money {
		out.Accounts = append(out.Accounts, coreapi.ShareMoneyAccount{Id: b.ID, Number: b.Number, Product: b.Product, Currency: b.Currency, Available: b.Available.StringFixed(b.Places)})
	}
	return out, nil
}

func (k known) dividends(ctx context.Context, q database.Querier, list []dividend) ([]coreapi.Dividend, error) {
	var ids, paidFrom []uuid.UUID
	for _, d := range list {
		ids, paidFrom = append(ids, d.id), append(paidFrom, d.paidFrom)
	}
	names, err := ledger.Names(ctx, q, paidFrom)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT dividend_id, count(*) FROM shares.payout WHERE dividend_id = ANY($1) AND status = 'waits' GROUP BY dividend_id`, ids)
	if err != nil {
		return nil, err
	}
	waiting := map[uuid.UUID]int{}
	var id uuid.UUID
	var count int
	if _, err := pgx.ForEachRow(rows, []any{&id, &count}, func() error { waiting[id] = count; return nil }); err != nil {
		return nil, err
	}
	out := make([]coreapi.Dividend, len(list))
	for n, d := range list {
		t, err := k.of(ctx, q, d.product)
		if err != nil {
			return nil, err
		}
		x := coreapi.Dividend{Id: d.id, Version: d.version, Product: coreapi.Named{Id: d.product, Name: t.Name}, Currency: d.currency, FromOn: d.from, UntilOn: d.until, Status: d.status, DeclaredOn: d.declaredOn,
			PaidFrom: coreapi.Named{Id: d.paidFrom, Name: names[d.paidFrom]}, Waiting: waiting[d.id], Reason: d.reason}
		b := trade{terms: t}
		if d.each != nil {
			b.terms.Price = *d.each
			text := priced(b.terms)
			x.Each = &text
		} else {
			text := b.text(*d.pool)
			x.Pool = &text
		}
		if d.gross != nil {
			x.Figures = &coreapi.DividendFigures{Holders: *d.holders, LeftOut: *d.leftOut, ShareDays: *d.shareDays, Gross: b.text(*d.gross), Tax: b.text(*d.tax), Net: b.text(*d.net), Currency: d.currency}
		}
		out[n] = x
	}
	return out, nil
}

// Dividends gives the dividends, the newest first.
func Dividends(ctx context.Context, q database.Querier, p coreapi.ListDividendsParams) (out coreapi.DividendList, err error) {
	out.Items = []coreapi.Dividend{}
	k, err := begun(ctx, q)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	var f filter
	if p.Product != nil {
		f.and(`d.product_id = ?`, *p.Product)
	}
	if after != nil {
		f.and(`d.id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	list, err := dividends(ctx, q, f.rest(`d.id DESC`, limit), f.args...)
	if err != nil {
		return out, err
	}
	list, out.Next = page(list, limit, func(d dividend) uuid.UUID { return d.id })
	out.Items, err = k.dividends(ctx, q, list)
	return out, err
}

// GetDividend gives one dividend.
func GetDividend(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.Dividend, err error) {
	k, err := begun(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := dividends(ctx, q, `WHERE d.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	shown, err := k.dividends(ctx, q, list)
	if err != nil {
		return out, err
	}
	return shown[0], nil
}

// Payouts gives what each holder gets, for the offices of whoever asks.
func Payouts(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListDividendPayoutsParams) (out coreapi.DividendPayoutList, err error) {
	out.Items = []coreapi.DividendPayout{}
	list, err := dividends(ctx, q, `WHERE d.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		return out, record.NotFound
	}
	currency, err := organisation.Currency(ctx, q, list[0].currency)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	var f filter
	f.and(`p.dividend_id = ?`, id)
	if offices := reach.List(ctx); offices != nil {
		f.and(`a.office_id = ANY(?)`, offices)
	}
	if p.Status != nil {
		f.and(`p.status = ?`, *p.Status)
	}
	if after != nil {
		f.and(`p.id > ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `SELECT p.id, a.id, a.number, a.client_id, p.share_days, p.gross, p.net, p.status, p.paid_on, p.note FROM shares.payout p JOIN shares.account a ON a.id = p.account_id `+f.rest(`p.id`, limit), f.args...)
	if err != nil {
		return out, err
	}
	b := trade{terms: products.ShareTerms{Currency: currency}}
	items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.DividendPayout, err error) {
		var gross, net decimal.Decimal
		err = r.Scan(&x.Id, &x.Account.Id, &x.Account.Number, &x.Client.Id, &x.ShareDays, &gross, &net, &x.Status, &x.PaidOn, &x.Note)
		x.Gross, x.Net, x.Tax = b.text(gross), b.text(net), b.text(gross.Sub(net))
		return x, err
	})
	if err != nil || len(items) == 0 {
		return out, err
	}
	out.Items, out.Next = page(items, limit, func(x coreapi.DividendPayout) uuid.UUID { return x.Id })
	var who []uuid.UUID
	for _, x := range out.Items {
		who = append(who, x.Client.Id)
	}
	names, err := clients.Shorts(ctx, q, who)
	for n, x := range out.Items {
		out.Items[n].Client = short(x.Client.Id, names[x.Client.Id])
	}
	return out, err
}
