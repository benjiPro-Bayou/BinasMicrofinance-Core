package ledger

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/record"
)

// closings gives those of these offices that were closed at least once.
func closings(ctx context.Context, q database.Querier, offices []uuid.UUID) (map[uuid.UUID]coreapi.LedgerClosing, error) {
	rows, err := q.Query(ctx, `
		SELECT l.office_id, l.until, l.comment, c.actor_kind, c.actor_id, c.recorded_at
		FROM ledger.closed l JOIN platform.change c ON c.id = l.change_id WHERE l.office_id = ANY($1)`, offices)
	if err != nil {
		return nil, err
	}
	all := map[uuid.UUID]coreapi.LedgerClosing{}
	for rows.Next() {
		var c coreapi.LedgerClosing
		var by string
		var actor uuid.UUID
		if err := rows.Scan(&c.Office.Id, &c.Until, &c.Comment, &by, &actor, &c.At); err != nil {
			return nil, err
		}
		if by == "user" {
			by = actor.String()
		} else {
			by = BySystem
		}
		c.By = &by
		all[c.Office.Id] = c
	}
	return all, rows.Err()
}

// Closings lists the offices, each with the day until which it is closed.
func Closings(ctx context.Context, q database.Querier, p coreapi.ListLedgerClosingsParams) (coreapi.LedgerClosingList, error) {
	out := coreapi.LedgerClosingList{Items: []coreapi.LedgerClosing{}}
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	out.LastDay = today.Add(-1)
	if err := q.QueryRow(ctx, `SELECT max(ends_on) FROM ledger.year`).Scan(&out.YearUntil); err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	ask := coreapi.ListOfficesParams{Search: p.Search, Below: p.Below, Cursor: p.Cursor, Limit: &limit}
	// With "before", offices that are closed far enough are passed over, so it
	// may take more than one look to fill the page.
	for {
		found, err := organisation.Offices(ctx, q, ask)
		if err != nil {
			return out, err
		}
		ids := make([]uuid.UUID, len(found.Items))
		for n, o := range found.Items {
			ids[n] = o.Id
		}
		closed, err := closings(ctx, q, ids)
		if err != nil {
			return out, err
		}
		for _, o := range found.Items {
			c := closed[o.Id]
			c.Office = coreapi.Named{Id: o.Id, Name: o.Name}
			if p.Before != nil && c.Until != nil && !c.Until.Before(*p.Before) {
				continue
			}
			out.Items = append(out.Items, c)
		}
		out.Next = found.Next
		rest := limit - len(out.Items)
		if found.Next == nil || rest <= 0 {
			return out, nil
		}
		ask.Cursor, ask.Limit = found.Next, &rest
	}
}

func places(ctx context.Context, q database.Querier, office uuid.UUID, below bool) ([]uuid.UUID, error) {
	if !below {
		return []uuid.UUID{office}, nil
	}
	return organisation.OfficesBelow(ctx, q, office)
}

// Close closes the books of an office, or also of all below it, until a day.
// An office that is closed further already stays as it is.
func Close(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.LedgerClosingInput) (int, error) {
	if !in.Until.Before(c.BusinessDate) {
		return 0, byConstraint["close_later"]
	}
	return setClosed(ctx, tx, c, in.OfficeId, in.Below, in.Comment, &in.Until, func(now *day.Date) bool { return now == nil || now.Before(in.Until) },
		httpapi.Wrong("until", "closed_already", "these books are closed until this day already"))
}

// OpenAgain opens the days from one on, until today.
func OpenAgain(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.LedgerOpenAgainInput) (int, error) {
	until := in.From.Add(-1)
	return setClosed(ctx, tx, c, in.OfficeId, in.Below, in.Comment, &until, func(now *day.Date) bool { return now != nil && !now.Before(in.From) },
		httpapi.Wrong("from", "not_closed", "these books are open on this day already"))
}

func setClosed(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, below bool, comment string, until *day.Date, fits func(*day.Date) bool, none error) (int, error) {
	if err := record.Texts(map[string]*string{"comment": &comment}); err != nil {
		return 0, err
	}
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	all, err := places(ctx, tx, office, below)
	if err != nil {
		return 0, err
	}
	names, err := organisation.OfficeNames(ctx, tx, all)
	if err != nil {
		return 0, err
	}
	if names[office] == "" {
		return 0, httpapi.Wrong("office_id", "not_found", "this office does not exist")
	}
	before, err := closings(ctx, tx, all)
	if err != nil {
		return 0, err
	}
	var chosen []uuid.UUID
	for _, o := range all {
		if fits(before[o].Until) {
			chosen = append(chosen, o)
		}
	}
	if len(chosen) == 0 {
		return 0, none
	}
	if _, err := tx.Exec(ctx, `SELECT ledger.close_until($1, $2, $3, $4)`, chosen, until, comment, c.ID); err != nil {
		return 0, inWords(err)
	}
	for _, o := range chosen {
		line := audit.Line{Record: "ledger.closing", ID: o, Office: o, New: map[string]any{"name": names[o], "until": until, "comment": comment}}
		if b, known := before[o]; known {
			line.Old = map[string]any{"name": names[o], "until": b.Until, "comment": b.Comment}
		}
		if err := audit.Changed(ctx, tx, c, line); err != nil {
			return 0, err
		}
	}
	return len(chosen), nil
}

const mostNamed = 10

// stillOpen names the offices with entries that are not closed until a day,
// so whose figures can still change.
func stillOpen(ctx context.Context, q database.Querier, within []uuid.UUID, until day.Date) (coreapi.LedgerOpenOffices, error) {
	out := coreapi.LedgerOpenOffices{Names: []string{}}
	rows, err := q.Query(ctx, `
		SELECT o.office_id FROM (SELECT DISTINCT office_id FROM ledger.account_total UNION SELECT office_id FROM ledger.uncounted) o
			LEFT JOIN ledger.closed c ON c.office_id = o.office_id
		WHERE (c.until IS NULL OR c.until < $1) AND ($2::uuid[] IS NULL OR o.office_id = ANY($2)) ORDER BY 1`, until, within)
	if err != nil {
		return out, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return out, err
	}
	out.Count = len(ids)
	names, err := organisation.OfficeNames(ctx, q, ids[:min(len(ids), mostNamed)])
	for _, id := range ids[:min(len(ids), mostNamed)] {
		out.Names = append(out.Names, names[id])
	}
	return out, err
}
