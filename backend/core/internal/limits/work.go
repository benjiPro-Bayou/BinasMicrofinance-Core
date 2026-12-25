package limits

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
)

// atOnce: so many clients hear of something in one go.
const atOnce = 100

// Tell tells clients that they are blocked or that a limit is there. It does
// one part and says whether there is more.
func (m *Module) Tell(ctx context.Context, tx pgx.Tx, keys *personal.Keys) (more bool, err error) {
	var id uuid.UUID
	var what string
	var after *uuid.UUID
	rows, err := tx.Query(ctx, `SELECT record_id, what, after_id FROM limits.telling WHERE NOT done AND starts_at <= clock_timestamp() ORDER BY starts_at LIMIT 1 FOR UPDATE SKIP LOCKED`)
	if err != nil {
		return false, err
	}
	if tag, err := pgx.ForEachRow(rows, []any{&id, &what, &after}, func() error { return nil }); err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	h, err := m.whoHears(ctx, tx, id, what, value(after))
	if err != nil {
		return false, err
	}
	told := 0
	for _, client := range h.who {
		if slices.Contains(h.but, client) {
			continue
		}
		sent, err := m.TellClient(ctx, tx, keys, client, h.kind, h.values)
		if err != nil {
			return false, err
		}
		if sent {
			told++
		}
	}
	if len(h.who) > 0 {
		after = &h.who[len(h.who)-1]
	}
	_, err = tx.Exec(ctx, `UPDATE limits.telling SET after_id = $2, told = told + $3, done = $4 WHERE record_id = $1`, id, after, told, len(h.who) == 0)
	return true, err
}

// tellBelow tells the branches of an office, where clients will ask.
func (m *Module) tellBelow(ctx context.Context, tx pgx.Tx, keys *personal.Keys, office uuid.UUID, kind string, values map[string]string) error {
	below, err := organisation.OfficesBelow(ctx, tx, office)
	if err != nil {
		return err
	}
	return m.TellStaff(ctx, tx, keys, askOnce, below, kind, values)
}

// hearing is one part of the clients who hear of something, and what.
type hearing struct {
	who, but []uuid.UUID
	kind     string
	values   func(language string) map[string]string
}

func (m *Module) whoHears(ctx context.Context, tx pgx.Tx, id uuid.UUID, what string, after uuid.UUID) (h hearing, err error) {
	if what == "limit" {
		return m.whoHearsLimit(ctx, tx, id, after)
	}
	list, err := blocks(ctx, tx, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 || list[0].state == coreapi.LimitEnded {
		return h, err
	}
	b := list[0]
	branches, err := branchesOf(ctx, tx, b.offices)
	if err != nil {
		return h, err
	}
	if h.who, err = b.clientsAfter(ctx, tx, branches, after, atOnce); err != nil || len(h.who) == 0 {
		return h, err
	}
	out, err := leftList(ctx, tx, id)
	if err != nil {
		return h, err
	}
	for _, x := range out {
		h.but = append(h.but, x.client)
	}
	write, err := m.reader(ctx, tx, b)
	h.kind, h.values = blockText, func(language string) map[string]string { return map[string]string{"text": write(language)} }
	return h, err
}

func (m *Module) whoHearsLimit(ctx context.Context, tx pgx.Tx, id uuid.UUID, after uuid.UUID) (h hearing, err error) {
	list, err := officeLimits(ctx, tx, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 || list[0].state == coreapi.LimitEnded {
		return h, err
	}
	l := list[0]
	l.officeDay = nil // what the branch pays out in all is not for clients
	money, err := moneyIn(ctx, tx, l.currency)
	if err != nil {
		return h, err
	}
	phone, err := help(ctx, tx)
	if err != nil {
		return h, err
	}
	fields := map[string]string{"amount": l.told(money), "phone": phone}
	if fields["amount"] == "" {
		return h, nil
	}
	branches, err := branchesOf(ctx, tx, l.offices)
	if err != nil {
		return h, err
	}
	h.kind, h.values = limitText, func(string) map[string]string { return fields }
	h.who, err = clients.Some{Offices: branches}.After(ctx, tx, after, atOnce)
	return h, err
}

// Remind tells the branch and the client that a permit ends soon, and head
// office that a limit waits for its review.
func (m *Module) Remind(ctx context.Context, tx pgx.Tx, keys *personal.Keys) error {
	today, _, err := today(ctx, tx)
	if err != nil {
		return err
	}
	list, err := specials(ctx, tx, `WHERE stopped_at IS NULL AND NOT reminded AND last_on >= $1 AND last_on <= $2 ORDER BY last_on LIMIT 100 FOR UPDATE SKIP LOCKED`, today, today.Add(permitNotice))
	if err != nil {
		return err
	}
	for _, s := range list {
		names, err := clients.Names(ctx, tx, []uuid.UUID{s.client})
		if err != nil {
			return err
		}
		if _, err := m.TellClient(ctx, tx, keys, s.client, permitEnds, func(string) map[string]string { return map[string]string{"until": s.lastOn.Words()} }); err != nil {
			return err
		}
		if err := m.TellStaff(ctx, tx, keys, askSpecial, []uuid.UUID{s.office}, staffPermit, map[string]string{"name": names[s.client], "until": s.lastOn.Words()}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE limits.special SET reminded = true WHERE id = $1`, s.id); err != nil {
			return err
		}
	}
	due, err := officeLimits(ctx, tx, `WHERE NOT temporary AND NOT reminded AND ends_at IS NULL AND review_on <= $1 ORDER BY review_on LIMIT 100 FOR UPDATE SKIP LOCKED`, today)
	if err != nil {
		return err
	}
	for _, l := range due {
		names, err := organisation.OfficeNames(ctx, tx, l.offices)
		if err != nil {
			return err
		}
		if err := m.TellStaff(ctx, tx, keys, saveLimit, nil, staffReview, map[string]string{"office": listed(names, l.offices), "until": l.review.Words()}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE limits.office_limit SET reminded = true WHERE id = $1`, l.id); err != nil {
			return err
		}
	}
	return nil
}

// Stopped gives the payments that were stopped, the newest first.
func (m *Module) Stopped(ctx context.Context, q database.Querier, p coreapi.ListStoppedPaymentsParams) (out coreapi.StoppedPaymentList, err error) {
	out.Items = []coreapi.StoppedPayment{}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	a := ask{}
	if err := a.whose(ctx, q, p.Below, nil, p.Search, `(home_id = ANY(?) OR office_id = ANY(?))`); err != nil {
		return out, err
	}
	if p.By != nil {
		a.and(`by_id = ?`, *p.By)
	}
	_, _, zone, err := organisation.Languages(ctx, q)
	if err != nil {
		return out, err
	}
	place, err := time.LoadLocation(zone)
	if err != nil {
		return out, err
	}
	begins := func(d day.Date) uuid.UUID {
		y, m, n := d.Parts()
		return keyAt(time.Date(y, time.Month(m), n, 0, 0, 0, 0, place))
	}
	if p.From != nil {
		a.and(`id >= ?`, begins(*p.From))
	}
	if p.Until != nil {
		a.and(`id < ?`, begins(p.Until.Add(1)))
	}
	if after != nil {
		a.and(`id < ?`, *after)
	}
	limit := listing.Limit(p.Limit)
	rows, err := q.Query(ctx, `SELECT id, uuid_extract_timestamp(id), client_id, account_id, office_id, channel, cash, currency, amount, possible, by_what, by_id, name, user_id FROM limits.stopped `+a.page(limit), a.args...)
	if err != nil {
		return out, err
	}
	type row struct {
		x              coreapi.StoppedPayment
		client, office uuid.UUID
		amount         decimal.Decimal
		possible       *decimal.Decimal
		user           *uuid.UUID
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (s row, err error) {
		return s, r.Scan(&s.x.Id, &s.x.At, &s.client, &s.x.AccountId, &s.office, &s.x.Channel, &s.x.Cash, &s.x.Currency, &s.amount, &s.possible, &s.x.By, &s.x.ById, &s.x.Name, &s.user)
	})
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].x.Id}.Text()
	}
	var who, offices, users []uuid.UUID
	for _, s := range list {
		who, offices = append(who, s.client), append(offices, s.office)
		if s.user != nil {
			users = append(users, *s.user)
		}
	}
	names, err := shorts(ctx, q, who)
	if err != nil {
		return out, err
	}
	where, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return out, err
	}
	staff, err := access.Names(ctx, q, users)
	if err != nil {
		return out, err
	}
	for _, s := range list {
		money, err := moneyIn(ctx, q, s.x.Currency)
		if err != nil {
			return out, err
		}
		s.x.Client, s.x.Office, s.x.Amount, s.x.Possible = names(s.client), coreapi.Named{Id: s.office, Name: where[s.office]}, money.text(s.amount), money.maybe(s.possible)
		if s.user != nil {
			name := staff[*s.user]
			s.x.Staff = &name
		}
		out.Items = append(out.Items, s.x)
	}
	return out, nil
}
