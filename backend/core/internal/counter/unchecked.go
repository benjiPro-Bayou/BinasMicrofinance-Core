package counter

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const uncheckedAt = `p.office_id = $1 AND p.business_date = $2 AND p.unchecked`

// Unchecked gives the list of a day. A payment that was taken back stays on it.
func Unchecked(ctx context.Context, q database.Querier, me, office uuid.UUID, on *day.Date) (out coreapi.UncheckedDay, err error) {
	out.Items = []coreapi.UncheckedRow{}
	if err := reach.Check(ctx, office); err != nil {
		return out, err
	}
	names, err := organisation.OfficeNames(ctx, q, []uuid.UUID{office})
	if err != nil {
		return out, err
	}
	out.Office = coreapi.Named{Id: office, Name: names[office]}
	if out.Day, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	if on != nil {
		out.Day = *on
	}
	r, err := ruleAt(ctx, q, office)
	if err != nil {
		return out, err
	}
	if r.currency == "" {
		i, err := organisation.Institution(ctx, q)
		if err != nil {
			return out, err
		}
		r.currency = i.GroupCurrency
	}
	text, err := places(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := rows(ctx, q, uncheckedAt+` AND p.id >= $3 ORDER BY p.id`, office, out.Day, accounts.Since(out.Day))
	if err != nil {
		return out, err
	}
	shown, err := show(ctx, q, list)
	if err != nil {
		return out, err
	}
	total, taken := decimal.Zero, map[uuid.UUID]decimal.Decimal{}
	for n, x := range list {
		if x.UndoneBy == nil {
			total, taken[x.Client] = total.Add(x.Amount), taken[x.Client].Add(x.Amount)
		}
		out.Mine = out.Mine || x.User == me
		out.Items = append(out.Items, coreapi.UncheckedRow{Payment: shown[n], ClientDay: text(r.currency, taken[x.Client]), Left: text(r.currency, decimal.Max(r.alone.Sub(taken[x.Client]), decimal.Zero))})
	}
	out.Currency, out.Alone, out.Payments, out.Total = r.currency, text(r.currency, r.alone), len(list), text(r.currency, total)
	readings, err := readingsOf(ctx, q, office, []day.Date{out.Day})
	if err != nil {
		return out, err
	}
	if of := readings[out.Day]; len(of) > 0 {
		out.Readings, out.Read = &of, of[0].Payments == out.Payments
	}
	return out, nil
}

// readingsOf gives who read the lists of an office, the newest first.
func readingsOf(ctx context.Context, q database.Querier, office uuid.UUID, days []day.Date) (map[day.Date][]coreapi.UncheckedReading, error) {
	found, err := q.Query(ctx, `SELECT id, business_date, payments, user_id FROM counter.reading WHERE office_id = $1 AND business_date = ANY($2::date[]) ORDER BY id DESC`, office, days)
	if err != nil {
		return nil, err
	}
	type reading struct {
		ID       uuid.UUID
		Day      day.Date
		Payments int
		User     uuid.UUID
	}
	list, err := pgx.CollectRows(found, pgx.RowToStructByPos[reading])
	if err != nil {
		return nil, err
	}
	var users []uuid.UUID
	for _, r := range list {
		users = append(users, r.User)
	}
	names, err := access.Names(ctx, q, users)
	out := map[day.Date][]coreapi.UncheckedReading{}
	for _, r := range list {
		out[r.Day] = append(out[r.Day], coreapi.UncheckedReading{By: names[r.User], At: made(r.ID), Payments: r.Payments})
	}
	return out, err
}

// Read says that somebody read the whole list as it is now.
func Read(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.UncheckedRead) (int, error) {
	if err := reach.Check(ctx, in.OfficeId); err != nil {
		return 0, err
	}
	var payments int
	var total decimal.Decimal
	var own bool
	if err := tx.QueryRow(ctx, `SELECT count(*), coalesce(sum(amount) FILTER (WHERE NOT EXISTS (SELECT FROM counter.undone u WHERE u.payment_id = p.id)), 0)::numeric, coalesce(bool_or(user_id = $3), false)
		FROM counter.payment p WHERE `+uncheckedAt+` AND p.id >= $4`, in.OfficeId, in.Day, c.Actor.ID, accounts.Since(in.Day)).Scan(&payments, &total, &own); err != nil {
		return 0, err
	}
	switch {
	case own:
		return 0, errOwnList
	case payments != in.Payments:
		return 0, record.Changed
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `INSERT INTO counter.reading (office_id, business_date, payments, total, user_id, change_id) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		in.OfficeId, in.Day, payments, total, c.Actor.ID, c.ID).Scan(&id); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "reading_own" {
			err = errOwnList
		}
		return 0, err
	}
	names, err := organisation.OfficeNames(ctx, tx, []uuid.UUID{in.OfficeId})
	if err != nil {
		return 0, err
	}
	return 1, audit.Changed(ctx, tx, c, audit.Line{Record: readingRecord, ID: id, Office: in.OfficeId, New: map[string]any{"name": names[in.OfficeId] + ", " + in.Day.Words(), "payments": payments, "total": total.String()}})
}

// UncheckedDays gives the days that have such a list, the newest first.
func UncheckedDays(ctx context.Context, q database.Querier, p coreapi.ListUncheckedDaysParams) (out coreapi.UncheckedDays, err error) {
	if err := reach.Check(ctx, p.Office); err != nil {
		return out, err
	}
	before, _, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	i, err := organisation.Institution(ctx, q)
	if err != nil {
		return out, err
	}
	text, err := places(ctx, q)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	found, err := q.Query(ctx, `SELECT business_date, count(*)::integer, coalesce(sum(amount) FILTER (WHERE NOT EXISTS (SELECT FROM counter.undone u WHERE u.payment_id = p.id)), 0)::numeric
		FROM counter.payment p WHERE office_id = $1 AND unchecked AND ($2 = '' OR business_date < nullif($2, '')::date) GROUP BY business_date ORDER BY business_date DESC LIMIT $3`, p.Office, before, limit+1)
	if err != nil {
		return out, err
	}
	type of struct {
		Day      day.Date
		Payments int
		Total    decimal.Decimal
	}
	list, err := pgx.CollectRows(found, pgx.RowToStructByPos[of])
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{Sort: list[limit-1].Day.String(), ID: p.Office}.Text()
	}
	days := make([]day.Date, len(list))
	for n, d := range list {
		days[n] = d.Day
	}
	readings, err := readingsOf(ctx, q, p.Office, days)
	if err != nil {
		return out, err
	}
	out.Items = make([]coreapi.UncheckedOne, len(list))
	for n, d := range list {
		x := coreapi.UncheckedOne{Day: d.Day, Payments: d.Payments, Total: text(i.GroupCurrency, d.Total)}
		if r := readings[d.Day]; len(r) > 0 {
			x.Reading, x.Read = &r[0], r[0].Payments == d.Payments
		}
		out.Items[n] = x
	}
	return out, nil
}
