package recovery

import (
	"bytes"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/complaints"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// Next gives the loans of an office that are late, and those that were.
func Next(ctx context.Context, tx pgx.Tx, office, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	ids, err := loans.LateAt(ctx, tx, office, after, limit)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT loan_id FROM recovery.late WHERE office_id = $1 AND over_on IS NULL AND loan_id > $2 ORDER BY loan_id LIMIT $3`, office, after, limit)
	if err != nil {
		return nil, err
	}
	known, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	ids = append(ids, known...)
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	ids = slices.Compact(ids)
	return ids[:min(len(ids), limit)], nil
}

// EndDay sees which promises were kept, begins and ends late loans, and works
// out the next step of each for the next morning. Messages that are due go out
// in the morning.
func EndDay(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
	morning := c.BusinessDate.Add(1)
	owed, err := loans.Owed(ctx, tx, ids)
	if err != nil {
		return err
	}
	list, err := read(ctx, tx, `WHERE loan_id = ANY($1) AND over_on IS NULL ORDER BY id FOR UPDATE`, ids)
	if err != nil {
		return err
	}
	known := map[uuid.UUID]bool{}
	for _, l := range list {
		known[l.loan] = true
	}
	list = slices.DeleteFunc(list, func(l *late) bool { return c.BusinessDate.Before(l.through) }) // seen this night
	for _, id := range ids {
		if o, there := owed[id]; there && !known[id] {
			l, err := begin(o, morning)
			if err != nil {
				return err
			}
			list = append(list, l)
		}
	}
	if len(list) == 0 {
		return nil
	}
	rule, err := Rule(ctx, tx)
	if err != nil {
		return err
	}
	var who, keys []uuid.UUID
	for _, l := range list {
		who, keys = append(who, l.client), append(keys, l.id)
	}
	complain, err := complaints.About(ctx, tx, who, coreapi.ComplaintLoan)
	if err != nil {
		return err
	}
	waiting, err := promises(ctx, tx, `WHERE late_id = ANY($1) AND state = 'waiting' FOR UPDATE`, keys)
	if err != nil {
		return err
	}
	of := map[uuid.UUID]*promise{}
	var since []loans.Since
	for n := range waiting {
		p := &waiting[n]
		of[p.late] = p
		since = append(since, loans.Since{Loan: p.Loan, After: p.Id})
	}
	paid, err := loans.PaidSince(ctx, tx, since)
	if err != nil {
		return err
	}
	type happened struct {
		l *late
		e event
	}
	var history []happened
	b := &pgx.Batch{}
	tell := func(l *late, kind string, fields map[string]string) {
		b.Queue(`INSERT INTO recovery.tell (client_id, kind, fields) VALUES ($1, $2, $3)`, l.client, kind, fields)
	}
	for _, l := range list {
		o, still := owed[l.loan]
		if l.version == 0 {
			history = append(history, happened{l, event{what: coreapi.LateBegan, on: morning}})
		}
		p := of[l.id]
		if p != nil {
			sum := paid[p.Loan]
			kept := !still || !sum.LessThan(p.sum)
			if kept || !c.BusinessDate.Before(p.PayOn) {
				state, what := coreapi.PromiseKept, coreapi.LatePromiseKept
				if !kept {
					state, what = coreapi.PromiseBroken, coreapi.LatePromiseBroken
					l.broken++
					l.brokenOn = &morning
				}
				b.Queue(`UPDATE recovery.promise SET state = $2, paid = $3, ended_on = $4 WHERE id = $1`, p.Id, state, sum, c.BusinessDate)
				history = append(history, happened{l, event{what: what}})
				p = nil
			} else if p.remind && !p.reminded && p.PayOn.Add(-1) == morning {
				b.Queue(`UPDATE recovery.promise SET reminded = true WHERE id = $1`, p.Id)
				tell(l, tomorrow, map[string]string{"loan": values(o, morning)["loan"], "amount": o.Words(p.sum), "date": p.PayOn.String()})
			}
		}
		if !still {
			l.step, l.over, l.through = nil, &c.BusinessDate, morning
			history = append(history, happened{l, event{what: coreapi.LateOver}})
			continue
		}
		l.plans(rule, o, morning, p.after())
		if s := l.step; s != nil && s.What == coreapi.StepMessage && !morning.Before(s.From) && !complain[l.client] {
			said := values(o, morning)
			tell(l, reminder, map[string]string{"loan": said["loan"], "amount": said["amount"]})
			history = append(history, happened{l, event{what: coreapi.LateMessage, on: morning}})
			l.done = l.days
			l.plans(rule, o, morning, p.after())
		}
	}
	if err := writes(ctx, tx, c, list...); err != nil {
		return err
	}
	for _, h := range history {
		if _, err := h.l.notes(ctx, tx, c, h.e); err != nil {
			return err
		}
	}
	return tx.SendBatch(ctx, b).Close()
}

// Tell hands over the next messages for clients. Each is sent once.
func Tell(ctx context.Context, tx pgx.Tx, limit int, send func(client uuid.UUID, kind string, fields map[string]string) error) (int, error) {
	rows, err := tx.Query(ctx, `DELETE FROM recovery.tell WHERE id IN (SELECT id FROM recovery.tell ORDER BY id LIMIT $1 FOR UPDATE SKIP LOCKED) RETURNING client_id, kind, fields`, limit)
	if err != nil {
		return 0, err
	}
	type message struct {
		client uuid.UUID
		kind   string
		fields map[string]string
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m message, err error) { return m, r.Scan(&m.client, &m.kind, &m.fields) })
	if err != nil {
		return 0, err
	}
	for _, m := range list {
		if err := send(m.client, m.kind, m.fields); err != nil {
			return 0, err
		}
	}
	return len(list), nil
}

// after is the day on which somebody goes on when a promise is over.
func (p *promise) after() *day.Date {
	if p == nil {
		return nil
	}
	return dayAfter(&p.PayOn)
}
