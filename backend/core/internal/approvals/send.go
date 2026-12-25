package approvals

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/live"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const contentPlace = "approvals.request.content"

// Asking is how the runner records that somebody asks a second person. The
// request number belongs to the first action also here.
func Asking(q change.Request) change.Request {
	q.Content = append([]byte(q.Action+"\n"), q.Content...)
	q.Action, q.Kind, q.Approval = sendAction, action.Change, change.Approval{NoReason: change.ApprovalStep}
	return q
}

// Send tries a change, undoes it, and keeps the request for a second person.
// c is the record of the asking itself.
func (m *Module) Send(ctx context.Context, tx pgx.Tx, keys *personal.Keys, c change.Record, q change.Request,
	work func(ctx context.Context, tx pgx.Tx, c change.Record) error) (coreapi.Waits, error) {

	var out coreapi.Waits
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	part, err := tx.Begin(ctx)
	if err != nil {
		return out, err
	}
	trial, err := change.Try(ctx, part, q, c.BusinessDate, id)
	if err != nil {
		return out, err
	}
	if err := work(ctx, part, trial); err != nil {
		return out, err
	}
	did, err := audit.Of(ctx, part, trial.ID)
	if err != nil {
		return out, err
	}
	above := map[uuid.UUID][]uuid.UUID{}
	for _, e := range did {
		if e.Office != nil {
			if above[*e.Office], err = organisation.OfficesAbove(ctx, part, *e.Office); err != nil {
				return out, err
			}
		}
	}
	if err := part.Rollback(ctx); err != nil {
		return out, err
	}
	// An office that is not there yet is looked after by the one above it.
	names, err := organisation.OfficeNames(ctx, tx, slices.Concat(slices.Collect(maps.Keys(above)), slices.Concat(slices.Collect(maps.Values(above))...)))
	if err != nil {
		return out, err
	}
	for n, e := range did {
		if e.Office == nil {
			continue
		}
		for _, o := range append([]uuid.UUID{*e.Office}, above[*e.Office]...) {
			if _, there := names[o]; there {
				did[n].Office = &o
				break
			}
		}
	}
	sealed, err := keys.Seal(contentPlace, id.String(), personal.New(string(q.Content)))
	if err != nil {
		return out, err
	}
	r := request{content: sealed}
	r.Id = id
	return m.keep(ctx, tx, c, q, r, did, trial, nil)
}

// Afterwards puts something that was stopped at once on the list of a checker.
func (m *Module) Afterwards(ctx context.Context, tx pgx.Tx, c change.Record, q change.Request) error {
	did, err := audit.Of(ctx, tx, c.ID)
	if err != nil {
		return err
	}
	asking, err := change.Direct(ctx, tx, sendAction, q.Actor, c.BusinessDate, change.ApprovalStep)
	if err != nil {
		return err
	}
	r := request{}
	r.Afterwards = true
	if r.Id, err = uuid.NewV7(); err != nil {
		return err
	}
	_, err = m.keep(ctx, tx, asking, q, r, did, c, &c.ID)
	return err
}

func (m *Module) keep(ctx context.Context, tx pgx.Tx, c change.Record, q change.Request, r request, did []audit.Entry, about change.Record, done *uuid.UUID) (coreapi.Waits, error) {
	var out coreapi.Waits
	amount, asked := about.Amount(), about.Asked()
	if len(did) == 0 {
		return out, fmt.Errorf("approvals: %s tells nothing about what it changes", q.Action)
	}
	r.offices = []uuid.UUID{}
	for _, e := range did {
		r.lines = append(r.lines, line{Record: e.Record, ID: e.RecordID, Office: e.Office, Name: e.Name, Old: e.Old, New: e.New})
		switch {
		case e.Office == nil:
			r.whole = true
		case !slices.Contains(r.offices, *e.Office):
			r.offices = append(r.offices, *e.Office)
		}
		if r.main == nil {
			r.main = e.Office
		}
	}
	if r.whole {
		r.main = nil
	}
	places := r.offices // of the records, where the maker needs the right
	if asked != uuid.Nil {
		r.offices, r.main, r.whole = []uuid.UUID{asked}, &asked, false
	}
	if at := about.Served(); at != uuid.Nil {
		places = []uuid.UUID{at}
	}
	rule, err := m.effective(ctx, tx, q.Action, r.main, amount)
	if err != nil {
		return out, err
	}
	times, _, err := readTimes(ctx, tx)
	if err != nil {
		return out, err
	}
	if !amount.IsZero() && q.Actor.Kind == change.User {
		if err := m.access.MayMove(ctx, tx, q.Actor.ID, q.Action, places, amount); err != nil {
			return out, err
		}
	}
	checkers, err := m.access.WhoChecks(ctx, tx, q.Action, r.offices, r.whole, amount, q.Actor.ID)
	if err != nil {
		return out, err
	}
	if len(checkers) == 0 && !r.Afterwards {
		return out, errNobody
	}
	if q.Corrects != uuid.Nil {
		if err := m.corrected(ctx, tx, q.Corrects, q.Actor.ID); err != nil {
			return out, err
		}
	}
	var ends *time.Time
	remind, raise := time.Duration(times.RemindMinutes)*time.Minute, time.Duration(times.HigherMinutes)*time.Minute
	if r.Afterwards {
		raise = time.Duration(times.StopMinutes) * time.Minute
		remind = min(remind, raise/2)
	} else {
		at, err := lastMoment(ctx, tx, r.main, times.EndDays)
		if err != nil {
			return out, err
		}
		ends = &at
	}
	lines, err := json.Marshal(r.lines)
	if err != nil {
		return out, err
	}
	who, err := json.Marshal(rule.who)
	if err != nil {
		return out, err
	}
	var money *string
	if !amount.IsZero() {
		text := amount.String()
		money = &text
	}
	var corrects *uuid.UUID
	if q.Corrects != uuid.Nil {
		corrects = &q.Corrects
	}
	names, err := access.Names(ctx, tx, []uuid.UUID{q.Actor.ID})
	if err != nil {
		return out, err
	}
	first := did[0]
	out.RequestId = r.Id
	err = tx.QueryRow(ctx, `
		INSERT INTO approvals.request (id, action, maker_id, maker_name, origin, office_id, offices, whole, record_type, record_id, name, amount, note, content, lines, who,
			then_higher, afterwards, corrects_id, change_id, remind_at, raise_at, ends_at)
		VALUES ($1, $2, $3, $23, $4, $5, $6, $7, $8, $9, $10, $11::numeric, $12, $13, $14, $15, $16, $17, $18, $19,
			clock_timestamp() + make_interval(secs => $20), clock_timestamp() + make_interval(secs => $21), $22) RETURNING number`,
		r.Id, q.Action, q.Actor.ID, q.Actor.Origin, r.main, r.offices, r.whole, first.Record, first.RecordID, first.Name, money, q.Note, r.content, string(lines), string(who),
		rule.thenHigher, r.Afterwards, corrects, done, int(remind/time.Second), int(raise/time.Second), ends, names[q.Actor.ID]).Scan(&out.Number)
	if err != nil {
		return out, err
	}
	if err := step(ctx, tx, r.Id, "sent", &q.Actor.ID, nil, q.Note); err != nil {
		return out, err
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: "approvals.request", ID: r.Id, Office: place(r.main), New: map[string]any{
		"number": out.Number, "action": q.Action, "record": first.Record, "record_id": first.RecordID, "name": first.Name, "note": q.Note, "done_at_once": r.Afterwards}}); err != nil {
		return out, err
	}
	return out, tellPages(ctx, tx, checkers)
}

func place(office *uuid.UUID) uuid.UUID {
	if office == nil {
		return uuid.Nil
	}
	return *office
}

// tellPages makes the lists of open pages read again.
func tellPages(ctx context.Context, tx pgx.Tx, users []uuid.UUID) error {
	const most = 300 // the others see it when they look
	for _, u := range users[:min(len(users), most)] {
		if err := live.Tell(ctx, tx, u, "requests"); err != nil {
			return err
		}
	}
	return nil
}

func step(ctx context.Context, tx pgx.Tx, request uuid.UUID, what string, user, away *uuid.UUID, reason string) error {
	_, err := tx.Exec(ctx, `INSERT INTO approvals.step (request_id, what, user_id, for_id, reason) VALUES ($1, $2, $3, $4, $5)`, request, what, user, away, reason)
	return err
}

// corrected closes the request that was sent back.
func (m *Module) corrected(ctx context.Context, tx pgx.Tx, id, maker uuid.UUID) error {
	old, err := m.held(ctx, tx, id)
	if err != nil {
		return err
	}
	if old.maker != maker {
		return errMaker
	}
	if old.State != coreapi.ApprovalStateSentBack {
		return errOver
	}
	if _, err := tx.Exec(ctx, `UPDATE approvals.request SET state = 'corrected', closed_at = clock_timestamp() WHERE id = $1`, id); err != nil {
		return err
	}
	return step(ctx, tx, id, "corrected", &maker, nil, "")
}

// held reads a request and keeps every other answer waiting.
func (m *Module) held(ctx context.Context, tx pgx.Tx, id uuid.UUID) (request, error) {
	var found uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM approvals.request WHERE id = $1 FOR UPDATE`, id).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return request{}, record.NotFound
	}
	if err != nil {
		return request{}, err
	}
	r, _, err := m.one(ctx, tx, id)
	return r, err
}

// lastMoment is the end of the last working day on which a request is answered.
func lastMoment(ctx context.Context, q database.Querier, office *uuid.UUID, days int) (time.Time, error) {
	top := place(office)
	if office == nil {
		var err error
		if top, err = organisation.TopOffice(ctx, q); err != nil {
			return time.Time{}, err
		}
	}
	today, name, err := access.Clock(ctx, q)
	if err != nil {
		return time.Time{}, err
	}
	calendar, err := organisation.ReadCalendar(ctx, q, top, today)
	if err != nil {
		return time.Time{}, err
	}
	zone, err := time.LoadLocation(name)
	if err != nil {
		return time.Time{}, err
	}
	d := today
	for range 180 { // a calendar without working days must not hold this up
		if d = d.Add(1); calendar.Open(d) {
			if days--; days == 0 {
				break
			}
		}
	}
	return time.ParseInLocation(time.DateOnly, d.Add(1).String(), zone)
}
