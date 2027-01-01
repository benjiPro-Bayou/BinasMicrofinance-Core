package approvals

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Keep reminds, hands a request on to a higher office, and ends what nobody
// answered. Every worker calls it each minute; a request is held by one.
func (m *Module) Keep(ctx context.Context, i *program.Institution) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	for _, due := range []struct {
		where string
		do    func(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r request) error
	}{
		{`ends_at <= clock_timestamp()`, m.end},
		{`raise_at <= clock_timestamp()`, m.raise},
		{`remind_at <= clock_timestamp()`, m.remind},
	} {
		for {
			found := false
			err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `SELECT id FROM approvals.request WHERE state = 'waiting' AND `+due.where+` ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`)
				if err != nil {
					return err
				}
				ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				if err != nil || len(ids) == 0 {
					return err
				}
				found = true
				r, _, err := m.one(ctx, tx, ids[0])
				if err != nil {
					return err
				}
				return due.do(ctx, tx, keys, r)
			})
			if err != nil {
				return err
			}
			if !found {
				break
			}
		}
	}
	return nil
}

func (r request) values() map[string]string {
	return map[string]string{"number": numberText(r), "action": r.ActionText}
}

func (m *Module) end(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r request) error {
	date, err := organisation.HoldBusinessDate(ctx, tx)
	if err != nil {
		return err
	}
	c, err := change.OnServer(ctx, tx, answerAction, date, change.ServerWork)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE approvals.request SET state = 'ended', closed_at = clock_timestamp(), remind_at = NULL, raise_at = NULL WHERE id = $1`, r.Id); err != nil {
		return err
	}
	if err := step(ctx, tx, r.Id, "ended", nil, nil, ""); err != nil {
		return err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "approvals.request", ID: r.Id, Office: place(r.main),
		New: map[string]any{"number": r.Number, "answer": "ended without an answer", "action": r.name}}); err != nil {
		return err
	}
	if err := tellPages(ctx, tx, []uuid.UUID{r.maker}); err != nil {
		return err
	}
	return m.access.TellUsers(ctx, tx, keys, []uuid.UUID{r.maker}, over, r.values())
}

// A message to more people than this helps nobody.
const mostTold = 20

func (m *Module) raise(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r request) error {
	if _, err := tx.Exec(ctx, `UPDATE approvals.request SET raise_at = NULL, raised_at = clock_timestamp() WHERE id = $1`, r.Id); err != nil {
		return err
	}
	kind := raised
	if r.Afterwards {
		kind = unchecked
	} else if !r.thenHigher {
		return nil
	}
	if err := step(ctx, tx, r.Id, "raised", nil, nil, ""); err != nil {
		return err
	}
	all, err := m.access.WhoChecks(ctx, tx, r.name, r.offices, r.whole, r.amount(), r.maker)
	if err != nil {
		return err
	}
	var above []uuid.UUID
	for _, u := range all {
		c, err := m.access.Checker(ctx, tx, keys, u, nil)
		if err != nil {
			return err
		}
		if is, err := m.higher(ctx, tx, r, c); err != nil {
			return err
		} else if is {
			above = append(above, u)
		}
		if len(above) == mostTold {
			break
		}
	}
	if len(above) == 0 {
		above = all[:min(len(all), mostTold)]
	}
	if err := tellPages(ctx, tx, above); err != nil {
		return err
	}
	return m.access.TellUsers(ctx, tx, keys, above, kind, r.values())
}

func (m *Module) remind(ctx context.Context, tx pgx.Tx, keys *personal.Keys, r request) error {
	if _, err := tx.Exec(ctx, `UPDATE approvals.request SET remind_at = NULL WHERE id = $1`, r.Id); err != nil {
		return err
	}
	if err := step(ctx, tx, r.Id, "reminded", nil, nil, ""); err != nil {
		return err
	}
	all, err := m.access.WhoChecks(ctx, tx, r.name, r.offices, r.whole, r.amount(), r.maker)
	if err != nil {
		return err
	}
	maker, err := m.access.Checker(ctx, tx, keys, r.maker, nil)
	if err != nil {
		return err
	}
	var can []uuid.UUID
	for _, u := range all {
		p, err := m.person(ctx, tx, keys, u, nil)
		if err != nil {
			return err
		}
		if _, _, err := m.may(ctx, tx, keys, r, p, maker); err == nil {
			can = append(can, u)
		} else if _, no := isProblem(err); !no {
			return err
		}
		if len(can) == mostTold {
			break
		}
	}
	// Who stands in for somebody hears it too.
	today, _, err := access.Clock(ctx, tx)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT user_id FROM approvals.stand_in WHERE away_id = ANY($1) AND status = 'active' AND $2::date BETWEEN starts_on AND ends_on AND user_id <> $3`, all, today, r.maker)
	if err != nil {
		return err
	}
	others, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	return m.access.TellUsers(ctx, tx, keys, append(can, others...), reminder, r.values())
}
