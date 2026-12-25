package recovery

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
)

const (
	// decideWithin is how many days a manager has after too many broken
	// promises.
	decideWithin = 5
	// lookAgain is how many days after a decision somebody looks again, when
	// no other step follows.
	lookAgain = 30
)

// late is one time that a loan is paid late.
type late struct {
	id, loan, client, office, officer uuid.UUID
	currency                          string
	began                             day.Date
	over                              *day.Date
	lost                              bool
	done                              int // the step of this late day was done
	broken                            int
	brokenOn, wait                    *day.Date
	step                              *coreapi.RecoveryStep
	days                              int // of the step
	through                           day.Date
	version                           int
	acted                             bool // a letter or a decision, so what others have sent does not fit any more
}

const columns = `id, loan_id, client_id, office_id, officer_id, currency, began_on, over_on, lost, done_days, broken, broken_on, wait_until, step, step_days, step_who, step_from, step_before, through, version`

func scan(r pgx.CollectableRow) (*late, error) {
	l := &late{}
	var what *coreapi.RecoveryStepWhat
	var who *coreapi.RecoveryStepWho
	var from, before *day.Date
	var days *int
	err := r.Scan(&l.id, &l.loan, &l.client, &l.office, &l.officer, &l.currency, &l.began, &l.over, &l.lost, &l.done, &l.broken, &l.brokenOn, &l.wait, &what, &days, &who, &from, &before, &l.through, &l.version)
	if err == nil && what != nil {
		l.step, l.days = &coreapi.RecoveryStep{What: *what, Who: *who, From: *from, Before: *before}, *days
	}
	return l, err
}

func read(ctx context.Context, q database.Querier, rest string, args ...any) ([]*late, error) {
	rows, err := q.Query(ctx, `SELECT `+columns+` FROM recovery.late `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

func begin(o loans.Owing, on day.Date) (*late, error) {
	id, err := uuid.NewV7()
	return &late{id: id, loan: o.ID, client: o.Client, office: o.Office, officer: o.Officer, currency: o.Currency.Code(), began: on}, err
}

// plans works out what comes next. The late days of the loan are those of the
// day on.
func (l *late) plans(r coreapi.LateLoanRule, o loans.Owing, on day.Date, promise *day.Date) {
	l.office, l.officer, l.lost, l.through, l.step, l.days = o.Office, o.Officer, o.Lost, on, nil, 0
	if o.Lost {
		return
	}
	if o.Days < l.done { // a part was paid, so the later steps come again
		done := 0
		for _, s := range r.Steps {
			if s.Days <= o.Days {
				done = s.Days
			}
		}
		l.done = done
	}
	next := func(days int, what coreapi.RecoveryStepWhat, who coreapi.RecoveryStepWho, from day.Date, within int) {
		for _, x := range []*day.Date{&l.began, l.wait, promise} {
			if x != nil && from.Before(*x) {
				from = *x
			}
		}
		l.days, l.step = days, &coreapi.RecoveryStep{What: what, Who: who, From: from, Before: from.Add(within)}
	}
	if l.broken >= r.Broken {
		next(l.done, coreapi.StepDecision, coreapi.ByTheManager, *l.brokenOn, decideWithin)
		return
	}
	var step *coreapi.LateStepRule
	for n, s := range r.Steps {
		if s.Days > l.done && (step == nil || s.Days <= o.Days) {
			step = &r.Steps[n]
		}
	}
	switch {
	case step != nil:
		next(step.Days, step.What, step.Who, on.Add(step.Days-o.Days), step.Within)
	case l.wait != nil:
		next(l.done, coreapi.StepDecision, coreapi.ByTheManager, *l.wait, decideWithin)
	}
}

// does ends the step that has come, when what somebody did is what it asks
// for.
func (l *late) does(today day.Date, fits ...coreapi.RecoveryStepWhat) {
	if l.step == nil || today.Before(l.step.From) {
		return
	}
	for _, f := range fits {
		if f == l.step.What {
			l.done = l.days
		}
	}
}

// writes keeps some of them. The night writes many at once.
func writes(ctx context.Context, tx pgx.Tx, c change.Record, list ...*late) error {
	b := &pgx.Batch{}
	for _, l := range list {
		// A call or a night changes nothing about a decision that waits for a second person.
		if l.acted || l.version == 0 {
			l.version++
		}
		var what *coreapi.RecoveryStepWhat
		var who *coreapi.RecoveryStepWho
		var from, before *day.Date
		var days *int
		if l.step != nil {
			what, who, from, before, days = &l.step.What, &l.step.Who, &l.step.From, &l.step.Before, &l.days
		}
		b.Queue(`
			INSERT INTO recovery.late (`+columns+`, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
			ON CONFLICT (id) DO UPDATE SET office_id = $4, officer_id = $5, over_on = $8, lost = $9, done_days = $10, broken = $11, broken_on = $12, wait_until = $13, step = $14, step_days = $15, step_who = $16,
				step_from = $17, step_before = $18, through = $19, version = $20, change_id = $21`,
			l.id, l.loan, l.client, l.office, l.officer, l.currency, l.began, l.over, l.lost, l.done, l.broken, l.brokenOn, l.wait, what, days, who, from, before, l.through, l.version, c.ID)
	}
	return tx.SendBatch(ctx, b).Close()
}

// told writes what somebody did into the audit trail.
func (l *late) told(ctx context.Context, tx pgx.Tx, c change.Record, o loans.Owing, what string, more map[string]any) error {
	names, err := clients.Names(ctx, tx, []uuid.UUID{l.client})
	if err != nil {
		return err
	}
	line := map[string]any{"name": names[l.client], "loan": o.Number, "what": what}
	for name, v := range more {
		line[name] = v
	}
	if err := audit.Changed(reach.Without(ctx), tx, c, audit.Line{Record: Record, ID: l.loan, Office: l.office, New: line}); err != nil {
		return err
	}
	return events.Append(ctx, tx, c, Record+".saved", 1, record.Event{ID: &l.loan, Version: l.version})
}

// event is one line of the history.
type event struct {
	id       uuid.UUID
	what     coreapi.LateEventWhat
	user     *uuid.UUID
	on       day.Date
	how      *coreapi.ContactHow
	time     *string
	outside  bool
	who      *coreapi.ContactWho
	reason   *coreapi.DelayReason
	letter   *coreapi.LateLetterKind
	way      *coreapi.LateLetterWay
	to       *uuid.UUID
	title    *string
	decision *coreapi.LateDecision
	until    *day.Date
	words    *string
	files    []uuid.UUID
}

func (l *late) notes(ctx context.Context, tx pgx.Tx, c change.Record, e event) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return id, err
	}
	if e.on.IsZero() {
		e.on = c.BusinessDate
	}
	if e.files == nil {
		e.files = []uuid.UUID{}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO recovery.event (id, late_id, loan_id, office_id, what, on_day, user_id, how, at_time, outside, who, reason, letter, way, to_id, title, decision, until, words, files, change_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::text::time, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)`,
		id, l.id, l.loan, l.office, e.what, e.on, e.user, e.how, e.time, e.outside, e.who, e.reason, e.letter, e.way, e.to, e.title, e.decision, e.until, e.words, e.files, c.ID)
	return id, err
}
