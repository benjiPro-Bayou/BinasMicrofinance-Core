package loans

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/calculation"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/limits"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// Running gives the loans of an office that are not worked out for the next
// morning yet.
func Running(ctx context.Context, tx pgx.Tx, date day.Date, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM loans.account WHERE office_id = $1 AND status = 'active' AND id > $2 AND through <= $3 ORDER BY id LIMIT $4`, office, after, date, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// EndDay brings loans to the next morning: interest of the day, what is due
// then, late days and penalties. It works each loan out from its beginning, so
// a night that was left out is made good by the next one.
func EndDay(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	list, err := readLoans(ctx, tx, `WHERE a.id = ANY($1) AND a.status = 'active' AND a.through <= $2 ORDER BY a.id FOR UPDATE`, ids, c.BusinessDate)
	if err != nil || len(list) == 0 {
		return err
	}
	if err := whole(ctx, tx, list); err != nil {
		return err
	}
	if err := excuses(ctx, tx, c, list); err != nil {
		return err
	}
	type place struct {
		office   uuid.UUID
		currency string
	}
	morning := c.BusinessDate.Add(1)
	pool, one := map[place]books{}, map[place]*loan{}
	var order []place
	for _, l := range list {
		s, err := l.state(morning)
		if err != nil {
			return err
		}
		now, err := l.target(s)
		if err != nil {
			return err
		}
		diff := now.without(l.booked)
		held := l.held
		l.booked = now
		l.stands(s)
		if !diff[l.control].IsZero() || !held.Equal(l.held) {
			if err := l.applies(ctx, tx, c, s, diff, morning); err != nil {
				return err
			}
		} else if len(diff) > 0 {
			// The entries of many loans go into one, by account.
			at := place{l.office, l.currency.Code()}
			if pool[at] == nil {
				pool[at], one[at] = books{}, l
				order = append(order, at)
			}
			for id, d := range diff {
				pool[at][id] = pool[at][id].Add(d)
			}
		}
		if err := l.ends(ctx, tx, c, s); err != nil {
			return err
		}
		if l.status != coreapi.LoanRuns {
			l.version++
			if err := l.told(ctx, tx, c, "Paid back", nil); err != nil {
				return err
			}
		}
	}
	for _, at := range order {
		lines, err := one[at].lines(pool[at].without(nil))
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			continue
		}
		if _, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.day", SourceID: c.ID, Office: at.office, Comment: "Interest, fees and penalties of loans", Lines: lines}); err != nil {
			return err
		}
	}
	return write(ctx, tx, c, list...)
}

// applies books money that waited for its day.
func (l *loan) applies(ctx context.Context, tx pgx.Tx, c change.Record, s calculation.State, diff books, on day.Date) error {
	lines, err := l.lines(diff)
	if err != nil {
		return err
	}
	b, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "loan.applied", SourceID: l.id, Office: l.office, Lines: lines})
	if err != nil {
		return err
	}
	m := movement{entry: b.ID, kind: coreapi.LoanApplied, value: on}
	for _, p := range s.Payments {
		if p.Event == -1 && p.On == on {
			m.Amounts = m.Add(p.Paid)
			m.amount = m.amount.Add(p.Paid.Total())
		}
	}
	m.amount = decimal.Max(m.amount, decimal.Zero)
	return l.moved(ctx, tx, c, m)
}

// excuses lets the late days of a block with a pause of penalties not count.
func excuses(ctx context.Context, tx pgx.Tx, c change.Record, list []*loan) error {
	who := make([]limits.Borrower, len(list))
	for n, l := range list {
		who[n] = limits.Borrower{Client: l.client, Product: l.product}
	}
	paused, err := limits.Paused(ctx, tx, who)
	if err != nil {
		return err
	}
	for n, l := range list {
		if !paused[who[n]] {
			continue
		}
		if err := l.excuse(ctx, tx, c, c.BusinessDate, c.BusinessDate.Add(1)); err != nil {
			return err
		}
	}
	return nil
}

func (l *loan) excuse(ctx context.Context, tx pgx.Tx, c change.Record, from, until day.Date) error {
	for n := range l.events {
		if e := &l.events[n]; e.Kind == calculation.Excuse && !e.undone && e.Until == from {
			e.Until = until
			_, err := tx.Exec(ctx, `UPDATE loans.event SET until_on = $2 WHERE id = $1`, e.id, until)
			return err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	l.events = append(l.events, event{id: id, Event: calculation.Event{Date: from, Kind: calculation.Excuse, Until: until}})
	_, err = tx.Exec(ctx, `INSERT INTO loans.event (id, loan_id, on_day, kind, until_on, change_id) VALUES ($1, $2, $3, 'excuse', $4, $5)`, id, l.id, from, until, c.ID)
	return err
}
