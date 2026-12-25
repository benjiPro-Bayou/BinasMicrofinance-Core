package cash

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

// fullTurns adds the cash and the names to open or closed drawers.
func fullTurns(ctx context.Context, q database.Querier, list []turn) ([]coreapi.CashTurn, error) {
	out, ids, users, offices := []coreapi.CashTurn{}, []uuid.UUID{}, []uuid.UUID{}, []uuid.UUID{}
	for _, t := range list {
		ids, users, offices = append(ids, t.ID), append(users, t.User), append(offices, t.Office)
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, err
	}
	places, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	k, _, err := currencies(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `
		SELECT b.place_id, b.currency, b.amount::text, b.held::text, l.came, l.went, l.difference
		FROM cash.balance b CROSS JOIN LATERAL (
			SELECT coalesce(sum(amount) FILTER (WHERE amount > 0 AND kind <> 'difference'), 0)::text AS came,
				coalesce(-sum(amount) FILTER (WHERE amount < 0 AND kind <> 'difference'), 0)::text AS went,
				coalesce(sum(amount) FILTER (WHERE kind = 'difference'), 0)::text AS difference
			FROM cash.line WHERE place_id = b.place_id AND currency = b.currency) l
		WHERE b.place_id = ANY($1) ORDER BY b.currency`, ids)
	if err != nil {
		return nil, err
	}
	cash := map[uuid.UUID][]coreapi.CashAmount{}
	var id uuid.UUID
	var a coreapi.CashAmount
	if _, err := pgx.ForEachRow(rows, []any{&id, &a.Currency, &a.Amount, &a.Held, &a.In, &a.Out, &a.Difference}, func() error {
		a.Start = "0"
		cash[id] = append(cash[id], a)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, t := range list {
		x := coreapi.CashTurn{Id: t.ID, Drawer: coreapi.Named{Id: t.Drawer, Name: t.Name}, Office: coreapi.Named{Id: t.Office, Name: places[t.Office]}, Cashier: coreapi.Named{Id: t.User, Name: names[t.User]},
			Date: t.Date, Open: t.Open, OpenedAt: t.OpenedAt, ClosedAt: t.ClosedAt, Cash: []coreapi.CashAmount{}}
		for _, a := range cash[t.ID] {
			if err := k.write(a.Currency, &a.Amount, &a.Held, &a.Start, &a.In, &a.Out, &a.Difference); err != nil {
				return nil, err
			}
			if most, there := t.Most[a.Currency]; there {
				a.Most, a.Over = &most, decimal.RequireFromString(a.Amount).GreaterThan(decimal.RequireFromString(most))
			}
			x.Cash = append(x.Cash, a)
		}
		out = append(out, x)
	}
	return out, nil
}

// Mine gives what a cashier needs on the first page.
func Mine(ctx context.Context, q database.Querier, me uuid.UUID) (out coreapi.MyDrawer, err error) {
	out.Drawers, out.Others, out.Moves = []coreapi.Named{}, []coreapi.CashOther{}, []coreapi.CashMove{}
	if _, out.Currencies, err = currencies(ctx, q); err != nil {
		return out, err
	}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := turns(ctx, q, `t.user_id = $1 AND t.state = 'open'`, me)
	if err != nil {
		return out, err
	}
	if len(list) == 0 {
		given, err := drawers(ctx, q, `WHERE status = 'active' AND id IN (SELECT drawer_id FROM cash.cashier WHERE user_id = $1 AND $2::date BETWEEN starts_on AND ends_on) ORDER BY lower(name), id`, me, today)
		if err != nil {
			return out, err
		}
		closed := 0
		for _, d := range given {
			out.Drawers = append(out.Drawers, coreapi.Named{Id: d.ID, Name: d.Name})
			over, _, _, err := dayClosed(ctx, q, d.Office, today)
			if err != nil {
				return out, err
			}
			if over {
				closed++
			}
		}
		out.DayClosed = closed > 0 && closed == len(given)
		return out, nil
	}
	full, err := fullTurns(ctx, q, list)
	if err != nil {
		return out, err
	}
	out.Turn = &full[0]
	others, err := turns(ctx, q, `t.office_id = $1 AND t.state = 'open' AND t.id <> $2 ORDER BY lower(d.name), t.id`, list[0].Office, list[0].ID)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	for _, t := range others {
		users = append(users, t.User)
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	for _, t := range others {
		out.Others = append(out.Others, coreapi.CashOther{TurnId: t.ID, Name: t.Name, Cashier: names[t.User]})
	}
	way, err := readMoves(ctx, q, `(m.from_turn = $1 OR m.to_turn = $1) AND m.state = 'on_the_way' ORDER BY m.id`, list[0].ID)
	if err != nil {
		return out, err
	}
	out.Moves, err = fullMoves(ctx, q, way, me)
	return out, err
}

func dayClosed(ctx context.Context, q database.Querier, office uuid.UUID, today day.Date) (closed bool, by *uuid.UUID, at *time.Time, err error) {
	err = q.QueryRow(ctx, `
		SELECT coalesce(v.closed_day >= $2, false) OR (SELECT date >= $2 FROM cash.day_over), CASE WHEN v.closed_day >= $2 THEN v.closed_by END, CASE WHEN v.closed_day >= $2 THEN v.closed_at END
		FROM (SELECT $1::uuid AS id) o LEFT JOIN cash.vault v ON v.office_id = o.id`, office, today).Scan(&closed, &by, &at)
	return closed, by, at, err
}

func fullMoves(ctx context.Context, q database.Querier, list []move, me uuid.UUID) ([]coreapi.CashMove, error) {
	out, ids, users := []coreapi.CashMove{}, []uuid.UUID{}, []uuid.UUID{}
	bank := false
	for _, m := range list {
		for _, t := range []*uuid.UUID{m.From, m.To} {
			if t != nil {
				ids = append(ids, *t)
			}
		}
		users = append(users, m.By)
		if m.EndedBy != nil {
			users = append(users, *m.EndedBy)
		}
		bank = bank || m.Account != nil
	}
	known := map[uuid.UUID]turn{}
	some, err := turns(ctx, q, `t.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range some {
		known[t.ID], users = t, append(users, t.User)
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return nil, err
	}
	accounts := map[uuid.UUID]string{}
	if bank {
		var of []uuid.UUID
		for _, m := range list {
			if m.Account != nil {
				of = append(of, *m.Account)
			}
		}
		if accounts, err = ledger.Names(ctx, q, of); err != nil {
			return nil, err
		}
	}
	k, _, err := currencies(ctx, q)
	if err != nil {
		return nil, err
	}
	name := func(id *uuid.UUID) string {
		if id == nil {
			return "Vault"
		}
		return known[*id].Name + ", " + names[known[*id].User]
	}
	for _, m := range list {
		if err := k.write(m.Currency, &m.Amount); err != nil {
			return nil, err
		}
		x := coreapi.CashMove{Id: m.ID, At: made(m.ID), Date: m.Date, Kind: m.Kind, From: name(m.From), To: name(m.To), Currency: m.Currency, Amount: m.Amount, Notes: m.Notes, Note: m.Note, Slip: m.Slip,
			State: m.State, Reason: m.Reason, By: names[m.By], EndedAt: m.EndedAt, ToMe: m.State == coreapi.CashMoveOnTheWay && m.To != nil && known[*m.To].User == me}
		if m.Account != nil {
			if m.Kind == coreapi.CashMoveFromBank {
				x.From = accounts[*m.Account]
			} else {
				x.To = accounts[*m.Account]
			}
		}
		if m.EndedBy != nil {
			by := names[*m.EndedBy]
			x.EndedBy = &by
		}
		out = append(out, x)
	}
	return out, nil
}

// made is the time in a key of version 7.
func made(id uuid.UUID) time.Time {
	var ms int64
	for _, b := range id[:6] {
		ms = ms<<8 | int64(b)
	}
	return time.UnixMilli(ms).UTC()
}

func pageOf[T any](list []T, limit int, id func(T) uuid.UUID) ([]T, *string) {
	if len(list) <= limit {
		return list, nil
	}
	return list[:limit], listing.Cursor{ID: id(list[limit-1])}.Text()
}

// MyMoves gives cash that somebody asked for, gave or got.
func MyMoves(ctx context.Context, q database.Querier, me uuid.UUID, cursor *string, most *int) (coreapi.CashMoveList, error) {
	return listMoves(ctx, q, cursor, most, me, `(m.made_by = $1 OR m.from_turn IN (SELECT id FROM cash.turn WHERE user_id = $1) OR m.to_turn IN (SELECT id FROM cash.turn WHERE user_id = $1))`)
}

// Moves gives the cash that was moved in an office.
func Moves(ctx context.Context, q database.Querier, office uuid.UUID, cursor *string, most *int) (coreapi.CashMoveList, error) {
	if err := reach.Check(ctx, office); err != nil {
		return coreapi.CashMoveList{}, err
	}
	return listMoves(ctx, q, cursor, most, office, `m.office_id = $1`)
}

func listMoves(ctx context.Context, q database.Querier, cursor *string, most *int, of uuid.UUID, where string) (out coreapi.CashMoveList, err error) {
	_, before, err := listing.ReadCursor(cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(most)
	list, err := readMoves(ctx, q, where+` AND ($2::uuid IS NULL OR m.id < $2) ORDER BY m.id DESC LIMIT $3`, of, before, limit+1)
	if err != nil {
		return out, err
	}
	list, out.Next = pageOf(list, limit, func(m move) uuid.UUID { return m.ID })
	out.Items, err = fullMoves(ctx, q, list, uuid.Nil)
	return out, err
}

// MyLines gives what went in and out of the own open drawer.
func MyLines(ctx context.Context, q database.Querier, me uuid.UUID, cursor *string, most *int) (coreapi.CashLineList, error) {
	return listLines(ctx, q, cursor, most, me, `l.turn_id = (SELECT id FROM cash.turn WHERE user_id = $1 AND state = 'open')`)
}

// DrawerLines gives what went in and out of a drawer, whoever worked there.
func DrawerLines(ctx context.Context, q database.Querier, id uuid.UUID, cursor *string, most *int) (out coreapi.CashLineList, err error) {
	d, err := oneDrawer(ctx, q, id)
	if err != nil {
		return out, err
	}
	if d == nil {
		return out, record.NotFound
	}
	if err := reach.Check(ctx, d.Office); err != nil {
		return out, err
	}
	// The lines of a day lie together, so the latest days are enough to find.
	return listLines(ctx, q, cursor, most, id, `l.turn_id IN (SELECT id FROM cash.turn WHERE drawer_id = $1 ORDER BY id DESC LIMIT 100)`)
}

func listLines(ctx context.Context, q database.Querier, cursor *string, most *int, of uuid.UUID, where string) (out coreapi.CashLineList, err error) {
	out.Items = []coreapi.CashLine{}
	_, before, err := listing.ReadCursor(cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(most)
	k, _, err := currencies(ctx, q)
	if err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `
		SELECT l.id, l.kind, l.currency, l.amount::text, l.after::text, l.source, l.reference, l.user_id
		FROM cash.line l WHERE `+where+` AND ($2::uuid IS NULL OR l.id < $2) ORDER BY l.id DESC LIMIT $3`, of, before, limit+1)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (l coreapi.CashLine, err error) {
		var by uuid.UUID
		err = r.Scan(&l.Id, &l.Kind, &l.Currency, &l.Amount, &l.After, &l.Source, &l.Reference, &by)
		l.At, users = made(l.Id), append(users, by)
		return l, err
	})
	if err != nil {
		return out, err
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	for n := range list {
		list[n].By = names[users[n]]
		if err := k.write(list[n].Currency, &list[n].Amount, &list[n].After); err != nil {
			return out, err
		}
	}
	if len(list) > 0 {
		out.Items, out.Next = pageOf(list, limit, func(l coreapi.CashLine) uuid.UUID { return l.Id })
	}
	return out, nil
}

// Vault gives the cash of an office.
func Vault(ctx context.Context, q database.Querier, office uuid.UUID) (out coreapi.CashVault, err error) {
	out.Cash = []coreapi.VaultAmount{}
	if err := reach.Check(ctx, office); err != nil {
		return out, err
	}
	places, err := organisation.OfficeNames(ctx, q, []uuid.UUID{office})
	if err != nil {
		return out, err
	}
	if out.Office = (coreapi.Named{Id: office, Name: places[office]}); out.Office.Name == "" {
		return out, record.NotFound
	}
	if out.Date, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	closed, by, _, err := dayClosed(ctx, q, office, out.Date)
	if err != nil {
		return out, err
	}
	out.DayClosed = closed
	var users []uuid.UUID
	if by != nil {
		users = append(users, *by)
	}
	if err := q.QueryRow(ctx, `SELECT count(*) FROM cash.turn WHERE office_id = $1 AND state = 'open'`, office).Scan(&out.OpenDrawers); err != nil {
		return out, err
	}
	var k kinds
	if k, out.Currencies, err = currencies(ctx, q); err != nil {
		return out, err
	}
	rows, err := q.Query(ctx, `
		SELECT c.code, b.amount::text, coalesce(b.held, 0)::text,
			coalesce((SELECT sum(d.amount) FROM cash.balance d JOIN cash.turn t ON t.id = d.place_id WHERE t.office_id = $1 AND t.state = 'open' AND d.currency = c.code), 0)::text, n.id, n.user_id
		FROM unnest($2::text[]) c (code) LEFT JOIN cash.balance b ON b.place_id = $1 AND b.currency = c.code
		LEFT JOIN LATERAL (SELECT id, user_id FROM cash.count WHERE place_id = $1 AND currency = c.code ORDER BY id DESC LIMIT 1) n ON true ORDER BY c.code`, office, keysOf(k))
	if err != nil {
		return out, err
	}
	type row struct {
		Code         string
		Amount       *string
		Held, Others string
		Count, By    *uuid.UUID
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[row])
	if err != nil {
		return out, err
	}
	for _, r := range list {
		if r.By != nil {
			users = append(users, *r.By)
		}
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	if by != nil {
		name := names[*by]
		out.ClosedBy = &name
	}
	for _, r := range list {
		currency, err := k.of(r.Code)
		if err != nil {
			return out, err
		}
		b, err := inBooks(ctx, q, office, currency)
		if err != nil {
			return out, err
		}
		x := coreapi.VaultAmount{Currency: r.Code, Held: r.Held, WithDrawers: r.Others, Books: b.String()}
		if r.Amount != nil {
			x.Amount = *r.Amount
		} else if x.Amount = "0"; b.IsPositive() {
			x.Amount = x.Books
		}
		if err := k.write(r.Code, &x.Amount, &x.Held, &x.WithDrawers); err != nil {
			return out, err
		}
		if r.Count != nil {
			at, name := made(*r.Count), names[*r.By]
			x.CountedAt, x.CountedBy = &at, &name
		}
		if r.Amount != nil || !b.IsZero() || k[r.Code].Status == coreapi.CurrencyStatusActive {
			out.Cash = append(out.Cash, x)
		}
	}
	way, err := readMoves(ctx, q, `m.office_id = $1 AND m.state = 'on_the_way' ORDER BY m.id LIMIT 200`, office)
	if err != nil {
		return out, err
	}
	if out.Moves, err = fullMoves(ctx, q, way, uuid.Nil); err != nil {
		return out, err
	}
	out.Banks, err = banks(ctx, q)
	return out, err
}

func keysOf(k kinds) []string {
	out := []string{}
	for code := range k {
		out = append(out, code)
	}
	slices.Sort(out)
	return out
}

// mostDays of one cash book or list of counts.
const mostDays = 92

func period(from, until day.Date) error {
	if until.Before(from) {
		return httpapi.Wrong("until", "date_order", "the last day is before the first")
	}
	if from.DaysTo(until) >= mostDays {
		return httpapi.Wrong("until", "too_many_days", "choose at most 92 days")
	}
	return nil
}

// Book gives the cash book: the vault and each drawer, day by day.
func Book(ctx context.Context, q database.Querier, office uuid.UUID, p coreapi.GetCashBookParams) (out coreapi.CashBook, err error) {
	out.Currency, out.Items = p.Currency, []coreapi.CashBookRow{}
	if err := reach.Check(ctx, office); err != nil {
		return out, err
	}
	if err := period(p.From, p.Until); err != nil {
		return out, err
	}
	k, _, err := currencies(ctx, q)
	if err != nil {
		return out, err
	}
	// What the vault took over from the books counts as its start. What a
	// drawer brings to the vault at the end stands apart, so that start, in
	// and out give what should have been counted.
	rows, err := q.Query(ctx, `
		SELECT x.business_date, d.name, t.user_id, x.start::text, x.came::text, x.went::text, x.difference::text, x.returned::text, x.last::text,
			(SELECT n.counted::text FROM cash.count n WHERE n.place_id = x.place_id AND n.currency = $2 AND n.business_date = x.business_date AND n.kind = 'booked' ORDER BY n.id DESC LIMIT 1)
		FROM (
			SELECT business_date, place_id, turn_id,
				(array_agg(CASE WHEN kind = 'start' THEN after ELSE after - amount END ORDER BY number))[1] AS start,
				coalesce(sum(amount) FILTER (WHERE amount > 0 AND kind NOT IN ('start', 'difference')), 0) AS came,
				coalesce(-sum(amount) FILTER (WHERE amount < 0 AND kind <> 'difference' AND NOT (source = 'cash.close' AND turn_id IS NOT NULL)), 0) AS went,
				coalesce(sum(amount) FILTER (WHERE kind = 'difference'), 0) AS difference,
				coalesce(-sum(amount) FILTER (WHERE source = 'cash.close' AND turn_id IS NOT NULL), 0) AS returned,
				(array_agg(after ORDER BY number DESC))[1] AS last
			FROM cash.line WHERE office_id = $1 AND currency = $2 AND business_date BETWEEN $3 AND $4 GROUP BY 1, 2, 3
		) x LEFT JOIN cash.turn t ON t.id = x.turn_id LEFT JOIN cash.drawer d ON d.id = t.drawer_id
		ORDER BY x.business_date DESC, x.turn_id NULLS FIRST`, office, p.Currency, p.From, p.Until)
	if err != nil {
		return out, err
	}
	var users []*uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.CashBookRow, err error) {
		var name *string
		var user *uuid.UUID
		err = r.Scan(&x.Date, &name, &user, &x.Start, &x.In, &x.Out, &x.Difference, &x.Returned, &x.End, &x.Counted)
		if x.Place = "Vault"; name != nil {
			x.Place = *name
		}
		users = append(users, user)
		return x, err
	})
	if err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	for _, u := range users {
		if u != nil {
			ids = append(ids, *u)
		}
	}
	names, err := access.Names(ctx, q, ids)
	if err != nil {
		return out, err
	}
	for n := range list {
		x := &list[n]
		if users[n] != nil {
			name := names[*users[n]]
			x.Cashier = &name
		}
		texts := []*string{&x.Start, &x.In, &x.Out, &x.Difference, &x.Returned, &x.End}
		if x.Counted != nil {
			texts = append(texts, x.Counted)
		}
		if err := k.write(p.Currency, texts...); err != nil {
			return out, err
		}
		out.Items = append(out.Items, *x)
	}
	return out, nil
}

// Counts gives what was counted in an office.
func Counts(ctx context.Context, q database.Querier, office uuid.UUID, p coreapi.ListCashCountsParams) (out coreapi.CashCountList, err error) {
	out.Items = []coreapi.CashCount{}
	if err := reach.Check(ctx, office); err != nil {
		return out, err
	}
	if err := period(p.From, p.Until); err != nil {
		return out, err
	}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	k, _, err := currencies(ctx, q)
	if err != nil {
		return out, err
	}
	and := ""
	if p.OnlyWrong != nil && *p.OnlyWrong {
		and = ` AND n.kind = 'booked' AND n.counted <> n.expected`
	}
	rows, err := q.Query(ctx, `
		SELECT n.id, n.business_date, coalesce(d.name, 'Vault'), n.currency, n.counted::text, n.expected::text, (n.counted - n.expected)::text, n.kind = 'booked', n.notes, n.reason, n.user_id
		FROM cash.count n LEFT JOIN cash.turn t ON t.id = n.turn_id LEFT JOIN cash.drawer d ON d.id = t.drawer_id
		WHERE n.office_id = $1 AND n.business_date BETWEEN $2 AND $3`+and+` AND ($4::uuid IS NULL OR n.id < $4) ORDER BY n.id DESC LIMIT $5`, office, p.From, p.Until, before, limit+1)
	if err != nil {
		return out, err
	}
	var users []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x coreapi.CashCount, err error) {
		var by uuid.UUID
		err = r.Scan(&x.Id, &x.Date, &x.Place, &x.Currency, &x.Counted, &x.Expected, &x.Difference, &x.Booked, &x.Notes, &x.Reason, &by)
		x.At, users = made(x.Id), append(users, by)
		return x, err
	})
	if err != nil {
		return out, err
	}
	names, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	for n := range list {
		x := &list[n]
		x.By = names[users[n]]
		if err := k.write(x.Currency, &x.Counted, &x.Expected, &x.Difference); err != nil {
			return out, err
		}
	}
	if len(list) > 0 {
		out.Items, out.Next = pageOf(list, limit, func(x coreapi.CashCount) uuid.UUID { return x.Id })
	}
	return out, nil
}
