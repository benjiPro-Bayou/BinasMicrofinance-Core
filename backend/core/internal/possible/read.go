package possible

import (
	"context"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// shown gives them as the pages show them.
func shown(ctx context.Context, q database.Querier, list []debt) ([]coreapi.PossibleDebt, error) {
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	var who, places []uuid.UUID
	for _, d := range list {
		who, places = append(who, d.client), append(places, d.office)
	}
	names, err := clients.Names(ctx, q, who)
	if err != nil {
		return nil, err
	}
	offices, err := organisation.OfficeNames(ctx, q, places)
	if err != nil {
		return nil, err
	}
	currencies := map[string]money.Currency{}
	out := make([]coreapi.PossibleDebt, len(list))
	for n, d := range list {
		c, there := currencies[d.currency]
		if !there {
			if c, err = organisation.Currency(ctx, q, d.currency); err != nil {
				return nil, err
			}
			currencies[d.currency] = c
		}
		fixed := func(a decimal.Decimal) string { return a.StringFixed(int32(c.Decimals())) }
		state := coreapi.PossibleOpen
		switch {
		case d.closedAs != nil:
			state = *d.closedAs
		case d.ends.Before(today):
			state = coreapi.PossibleOver
		}
		out[n] = coreapi.PossibleDebt{Id: d.id, Version: d.version, Number: text(d.number), Kind: d.kind, Client: coreapi.Named{Id: d.client, Name: names[d.client]}, Office: coreapi.Named{Id: d.office, Name: offices[d.office]},
			Beneficiary: d.beneficiary, Currency: d.currency, Amount: fixed(d.amount), Used: fixed(d.used), Left: fixed(d.left()), Security: fixed(d.security), SecurityIs: d.securityIs, StartsOn: d.starts, EndsOn: d.ends,
			State: state, ClosedOn: d.closedOn, Note: d.note}
	}
	return out, nil
}

// List gives those that can still become a debt, the one that ends first
// first, or the closed ones, the last one first.
func List(ctx context.Context, q database.Querier, p coreapi.ListPossibleDebtsParams) (out coreapi.PossibleDebtList, err error) {
	out.Items = []coreapi.PossibleDebt{}
	where, args := `WHERE ($1::uuid[] IS NULL OR d.office_id = ANY($1))`, []any{reach.List(ctx)}
	and := func(sql string, value any) {
		args = append(args, value)
		where += " AND " + strings.ReplaceAll(sql, "?", "$"+strconv.Itoa(len(args)))
	}
	after, order := `(d.ends_on, d.id) > (SELECT ends_on, id FROM possible.debt WHERE id = ?)`, ` ORDER BY d.ends_on, d.id`
	which := coreapi.PossibleListOpen
	if p.List != nil {
		which = *p.List
	}
	switch which {
	case coreapi.PossibleListClosed:
		where += ` AND d.closed_on IS NOT NULL`
		after, order = `(d.closed_on, d.id) < (SELECT closed_on, id FROM possible.debt WHERE id = ?)`, ` ORDER BY d.closed_on DESC, d.id DESC`
	case coreapi.PossibleListOver:
		today, err := organisation.BusinessDate(ctx, q)
		if err != nil {
			return out, err
		}
		and(`d.closed_on IS NULL AND d.ends_on < ?`, today)
	default:
		where += ` AND d.closed_on IS NULL`
	}
	if p.Kind != nil {
		and(`d.kind = ?`, *p.Kind)
	}
	if p.Client != nil {
		and(`d.client_id = ?`, *p.Client)
	}
	if p.Below != nil {
		below, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return out, err
		}
		and(`d.office_id = ANY(?)`, below)
	}
	if p.Search != nil && strings.TrimSpace(*p.Search) != "" {
		if number, err := strconv.ParseInt(strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(*p.Search)), "P-"), 10, 64); err == nil {
			and(`d.number = ?`, number)
		} else if found, err := clients.Named(ctx, q, *p.Search, 100); err != nil {
			return out, err
		} else {
			and(`d.client_id = ANY(?)`, found)
		}
	}
	_, last, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	if last != nil {
		and(after, *last)
	}
	limit := listing.Limit(p.Limit)
	list, err := read(ctx, q, where+order+` LIMIT `+strconv.Itoa(limit+1), args...)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items, err = shown(ctx, q, list)
	return out, err
}

// Get gives one with all that happened to it.
func Get(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.PossibleDebtFull, err error) {
	d, err := one(ctx, q, id, "")
	if err != nil {
		return out, err
	}
	if d == nil {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, d.office); err != nil {
		return out, err
	}
	list, err := shown(ctx, q, []debt{*d})
	if err != nil {
		return out, err
	}
	out.Debt = list[0]
	c, err := organisation.Currency(ctx, q, d.currency)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `SELECT what, on_day, amount::numeric, open::numeric, ends_on, note FROM possible.step WHERE debt_id = $1 ORDER BY version DESC LIMIT 200`, id)
	if err != nil {
		return out, err
	}
	out.Steps, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (s coreapi.PossibleDebtStep, err error) {
		var amount *decimal.Decimal
		var left decimal.Decimal
		if err := r.Scan(&s.What, &s.On, &amount, &left, &s.EndsOn, &s.Note); err != nil {
			return s, err
		}
		if s.Left = left.StringFixed(int32(c.Decimals())); amount != nil {
			t := amount.StringFixed(int32(c.Decimals()))
			s.Amount = &t
		}
		return s, nil
	})
	return out, err
}

// Sum is what one kind could become.
type Sum struct {
	Kind             coreapi.PossibleDebtSumKind
	Count            int
	Amount, Security decimal.Decimal
}

// Sums tells how they stood at the end of a day. One whose last day passed
// counts until somebody ends it, because a claim may still be on its way.
func Sums(ctx context.Context, q database.Querier, currency string, offices []uuid.UUID, on day.Date) ([]Sum, error) {
	rows, err := q.Query(ctx, `
		SELECT d.kind, count(*), sum(s.open)::numeric, sum(s.security)::numeric
		FROM possible.debt d CROSS JOIN LATERAL (SELECT open, security, ends_on FROM possible.step WHERE debt_id = d.id AND on_day <= $3 ORDER BY version DESC LIMIT 1) s
		WHERE d.currency = $1 AND ($2::uuid[] IS NULL OR d.office_id = ANY($2)) AND s.open > 0 GROUP BY 1`, currency, offices, on)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s Sum, err error) {
		return s, r.Scan(&s.Kind, &s.Count, &s.Amount, &s.Security)
	})
}

// Of is what a client could still owe from one possible debt.
type Of struct {
	ID, Client uuid.UUID
	Currency   string
	Amount     decimal.Decimal
}

// Open gives what these clients could still owe, for the lending limits, or
// that of all clients when none is named.
func Open(ctx context.Context, q database.Querier, clients ...uuid.UUID) ([]Of, error) {
	rows, err := q.Query(ctx, `SELECT id, client_id, currency, (amount - used)::numeric FROM possible.debt WHERE closed_on IS NULL AND ($1::uuid[] IS NULL OR client_id = ANY($1)) ORDER BY id`, clients)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o Of, err error) {
		return o, r.Scan(&o.ID, &o.Client, &o.Currency, &o.Amount)
	})
}

// Names gives the numbers behind these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	list, err := read(ctx, q, `WHERE d.id = ANY($1)`, ids)
	out := map[uuid.UUID]string{}
	for _, d := range list {
		out[d.id] = kinds[d.kind] + " " + text(d.number)
	}
	return out, err
}
