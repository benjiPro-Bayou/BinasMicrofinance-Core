package provisions

import (
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
)

// among gives the offices that a page is about. Nothing stands for all.
func among(ctx context.Context, q database.Querier, below *uuid.UUID) ([]uuid.UUID, error) {
	mine := reach.List(ctx)
	if below == nil {
		return mine, nil
	}
	list, err := organisation.OfficesBelow(ctx, q, *below)
	if err != nil {
		return nil, err
	}
	return reach.Both(mine, append([]uuid.UUID{}, list...)), nil
}

func fixed(c money.Currency, d decimal.Decimal) string { return d.StringFixed(int32(c.Decimals())) }

// totals puts the sums of offices on months.
func totals(ctx context.Context, q database.Querier, list []month, c money.Currency, offices []uuid.UUID, setting coreapi.ProvisionWay) ([]coreapi.ProvisionMonth, error) {
	ids := make([]uuid.UUID, len(list))
	out := make([]coreapi.ProvisionMonth, len(list))
	at := map[uuid.UUID]int{}
	zero := fixed(c, decimal.Zero)
	for n, m := range list {
		ids[n], at[m.id] = m.id, n
		out[n] = coreapi.ProvisionMonth{Id: m.id, Version: m.version, EndsOn: m.ends, State: m.state, Way: m.way, TakenBack: m.takenBack, BookedOn: m.bookedOn, Balance: zero, Regulator: zero, Own: zero}
	}
	rows, err := q.Query(ctx, `
		SELECT month_id, sum(loans) FILTER (WHERE way = 'regulator'), sum(balance) FILTER (WHERE way = 'regulator'), sum(amount) FILTER (WHERE way = 'regulator'), sum(amount) FILTER (WHERE way = 'own'),
			coalesce(sum(loans) FILTER (WHERE way = 'regulator' AND grp = ''), 0), coalesce(sum(loans) FILTER (WHERE way = 'own' AND grp = ''), 0)
		FROM provisions.sum WHERE month_id = ANY($1) AND currency = $2 AND ($3::uuid[] IS NULL OR office_id = ANY($3)) GROUP BY 1`, ids, c.Code(), offices)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var loans, noDays, noOwn int
	var balance, days, own decimal.Decimal
	_, err = pgx.ForEachRow(rows, []any{&id, &loans, &balance, &days, &own, &noDays, &noOwn}, func() error {
		m := &out[at[id]]
		m.Loans, m.Balance, m.Regulator, m.Own, m.Without = loans, fixed(c, balance), fixed(c, days), fixed(c, own), noDays
		way := setting
		if m.Way != nil {
			way = *m.Way
		}
		if way == coreapi.ProvisionOwn {
			m.Without = noOwn
		}
		return nil
	})
	return out, err
}

func Months(ctx context.Context, q database.Querier, p coreapi.ListProvisionMonthsParams) (out coreapi.ProvisionMonthList, err error) {
	out.Items = []coreapi.ProvisionMonth{}
	c, err := organisation.Currency(ctx, q, p.Currency)
	if err != nil {
		return out, err
	}
	text, _, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	var until *day.Date
	if text != "" {
		d, err := day.Parse(text)
		if err != nil {
			return out, listing.ErrCursor
		}
		until = &d
	}
	s, err := Setting(ctx, q)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := months(ctx, q, `WHERE $1::date IS NULL OR m.ends_on < $1 ORDER BY m.ends_on DESC LIMIT $2`, until, limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{Sort: list[limit-1].ends.String(), ID: list[limit-1].id}.Text()
	}
	out.Items, err = totals(ctx, q, list, c, reach.List(ctx), s.Way)
	return out, err
}

type group struct {
	name                      string
	from, to                  *int
	rate                      *decimal.Decimal
	loans                     int
	balance, security, amount decimal.Decimal
}

func groups(ctx context.Context, q database.Querier, id uuid.UUID, way coreapi.ProvisionWay, currency string, offices []uuid.UUID) ([]group, error) {
	rows, err := q.Query(ctx, `
		SELECT grp, from_days, to_days, rate, sum(loans), sum(balance)::numeric, sum(security)::numeric, sum(amount)::numeric FROM provisions.sum
		WHERE month_id = $1 AND way = $2 AND currency = $3 AND ($4::uuid[] IS NULL OR office_id = ANY($4)) GROUP BY 1, 2, 3, 4 ORDER BY grp = '', from_days, grp, rate`, id, way, currency, offices)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g group, err error) {
		return g, r.Scan(&g.name, &g.from, &g.to, &g.rate, &g.loans, &g.balance, &g.security, &g.amount)
	})
}

// compared gives the groups of a month with the change since the one before. A
// group that is empty now is there with what left it.
func compared(now, was []group, c money.Currency) []coreapi.ProvisionGroup {
	old := map[string]decimal.Decimal{}
	for _, g := range was {
		old[g.name] = old[g.name].Add(g.amount)
	}
	for _, g := range was {
		if !slices.ContainsFunc(now, func(x group) bool { return x.name == g.name }) {
			now = append(now, group{name: g.name, from: g.from, to: g.to, rate: g.rate})
		}
	}
	out := []coreapi.ProvisionGroup{}
	for _, g := range now {
		x := coreapi.ProvisionGroup{Name: g.name, From: g.from, To: g.to, Loans: g.loans, Balance: fixed(c, g.balance), Security: fixed(c, g.security), Amount: fixed(c, g.amount), Change: fixed(c, g.amount.Sub(old[g.name]))}
		old[g.name] = decimal.Zero // products with other rates share a name
		if g.rate != nil {
			text := g.rate.String()
			x.Rate = &text
		}
		out = append(out, x)
	}
	return out
}

const mostOffices = 1000

func Month(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.GetProvisionMonthParams) (out coreapi.ProvisionMonthFull, err error) {
	c, err := organisation.Currency(ctx, q, p.Currency)
	if err != nil {
		return out, err
	}
	m, err := oneMonth(ctx, q, id, "")
	if err != nil {
		return out, err
	}
	offices, err := among(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	if out.Setting, err = Setting(ctx, q); err != nil {
		return out, err
	}
	way := out.Setting.Way
	if m.way != nil {
		way = *m.way
	}
	list, err := totals(ctx, q, []month{m}, c, offices, way)
	if err != nil {
		return out, err
	}
	out.Month = list[0]
	if out.Problems, err = hinders(ctx, q, m, way); err != nil {
		return out, err
	}
	earlier, err := months(ctx, q, `WHERE m.ends_on < $1 AND m.state <> 'working' ORDER BY m.ends_on DESC LIMIT 1`, m.ends)
	if err != nil {
		return out, err
	}
	for _, x := range []struct {
		way coreapi.ProvisionWay
		to  *[]coreapi.ProvisionGroup
	}{{coreapi.ProvisionRegulator, &out.ByDays}, {coreapi.ProvisionOwn, &out.ByStage}} {
		now, err := groups(ctx, q, m.id, x.way, p.Currency, offices)
		if err != nil {
			return out, err
		}
		var was []group
		if len(earlier) > 0 {
			out.ComparedWith = &earlier[0].ends
			if was, err = groups(ctx, q, earlier[0].id, x.way, p.Currency, offices); err != nil {
				return out, err
			}
		}
		*x.to = compared(now, was, c)
	}
	here := func(s stand) (sum decimal.Decimal) {
		for p, a := range s {
			if p.currency == c.Code() && (offices == nil || slices.Contains(offices, p.office)) {
				sum = sum.Add(a)
			}
		}
		return sum
	}
	was, err := before(ctx, q, m)
	if err != nil {
		return out, err
	}
	now, err := wanted(ctx, q, m, way)
	if err != nil {
		return out, err
	}
	out.Before, out.ToBook = fixed(c, here(was)), fixed(c, here(now).Sub(here(was)))
	out.Offices, err = byOffice(ctx, q, m.id, c, offices)
	return out, err
}

func byOffice(ctx context.Context, q database.Querier, id uuid.UUID, c money.Currency, offices []uuid.UUID) ([]coreapi.ProvisionOffice, error) {
	rows, err := q.Query(ctx, `
		SELECT coalesce(s.office_id, e.office_id), coalesce(s.loans, 0), coalesce(s.balance, 0), coalesce(s.days, 0), coalesce(s.own, 0), e.entry_id, e.number
		FROM (SELECT office_id, sum(loans) FILTER (WHERE way = 'regulator') AS loans, sum(balance) FILTER (WHERE way = 'regulator')::numeric AS balance, sum(amount) FILTER (WHERE way = 'regulator')::numeric AS days, sum(amount) FILTER (WHERE way = 'own')::numeric AS own
			FROM provisions.sum WHERE month_id = $1 AND currency = $2 GROUP BY 1) s
		FULL JOIN (SELECT * FROM provisions.entry WHERE month_id = $1) e ON e.office_id = s.office_id
		WHERE $3::uuid[] IS NULL OR coalesce(s.office_id, e.office_id) = ANY($3) LIMIT $4`, id, c.Code(), offices, mostOffices)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (o coreapi.ProvisionOffice, err error) {
		var balance, days, own decimal.Decimal
		var entry *uuid.UUID
		var number *int64
		err = r.Scan(&o.Office.Id, &o.Loans, &balance, &days, &own, &entry, &number)
		o.Balance, o.Regulator, o.Own = fixed(c, balance), fixed(c, days), fixed(c, own)
		if entry != nil {
			o.Entry = &coreapi.LedgerBooked{Id: *entry, Number: *number}
		}
		ids = append(ids, o.Office.Id)
		return o, err
	})
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, q, ids)
	for n := range list {
		list[n].Office.Name = names[list[n].Office.Id]
	}
	slices.SortFunc(list, func(a, b coreapi.ProvisionOffice) int { return strings.Compare(a.Office.Name, b.Office.Name) })
	return append([]coreapi.ProvisionOffice{}, list...), err
}

// Loans gives the loans behind a sum.
func Loans(ctx context.Context, q database.Querier, id uuid.UUID, p coreapi.ListProvisionLoansParams) (out coreapi.ProvisionLoanList, err error) {
	out.Items = []coreapi.ProvisionLoan{}
	c, err := organisation.Currency(ctx, q, p.Currency)
	if err != nil {
		return out, err
	}
	if _, err := oneMonth(ctx, q, id, ""); err != nil {
		return out, err
	}
	offices, err := among(ctx, q, p.Below)
	if err != nil {
		return out, err
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	own, limit := p.Way == coreapi.ProvisionOwn, listing.Limit(p.Limit)
	columns, name := `nullif(l.r_group, ''), l.r_rate, l.principal::numeric, l.r_amount::numeric`, `l.r_group`
	if own {
		columns, name = `nullif(l.o_group, ''), NULL::numeric, l.carried::numeric, l.o_amount::numeric`, `l.o_group`
	}
	rows, err := q.Query(ctx, `
		SELECT l.loan_id, l.number, l.office_id, l.product_id, l.late_days, l.security::numeric, `+columns+` FROM provisions.loan l
		WHERE l.month_id = $1 AND l.currency = $2 AND ($3::uuid[] IS NULL OR l.office_id = ANY($3)) AND ($4::text IS NULL OR `+name+` = $4) AND ($5::uuid IS NULL OR l.loan_id > $5) ORDER BY l.loan_id LIMIT $6`,
		id, p.Currency, offices, p.Group, after, limit+1)
	if err != nil {
		return out, err
	}
	var places, kinds []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l coreapi.ProvisionLoan, err error) {
		var security, balance, amount decimal.Decimal
		var rate *decimal.Decimal
		err = r.Scan(&l.Id, &l.Number, &l.Office.Id, &l.Product.Id, &l.LateDays, &security, &l.Group, &rate, &balance, &amount)
		l.Security, l.Balance, l.Amount = fixed(c, security), fixed(c, balance), fixed(c, amount)
		if rate != nil {
			text := rate.String()
			l.Rate = &text
		}
		places, kinds = append(places, l.Office.Id), append(kinds, l.Product.Id)
		return l, err
	})
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].Id}.Text()
	}
	names, err := organisation.OfficeNames(ctx, q, places)
	if err != nil {
		return out, err
	}
	called, err := products.Names(ctx, q, kinds)
	if err != nil {
		return out, err
	}
	for n := range list {
		list[n].Office.Name, list[n].Product.Name = names[list[n].Office.Id], called[list[n].Product.Id]
	}
	out.Items = append(out.Items, list...)
	return out, nil
}
