// Package jobs runs the regular work of the system, above all the day end. It
// knows no money: the steps are given to it. It takes care of the order, of
// the parts that run at the same time, and of going on where a stopped server
// left off.
package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

const (
	DayEnd  = "day_end"
	CleanUp = "clean_up"
	// Provisions only runs when somebody asks for it.
	Provisions = "provisions"
)

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "jobs.job.view", Kind: action.View, Text: "See the jobs and the day end"},
		{Name: "jobs.job.save", Kind: action.Change, Text: "Change when a job runs"},
		{Name: "jobs.job.run", Kind: action.Change, Text: "Start a job by hand"},
		{Name: "jobs.part.again", Kind: action.Change, Text: "Run a failed part of a job again"},
	}
}

// Part is a piece of a step that can run beside the others.
type Part struct {
	Name  string
	About uuid.UUID
}

// Step is one thing that a job does. It has either Whole, or Next and Do.
type Step struct {
	Name, Text string
	// Later names what a step waits for that is not built yet.
	Later string
	// Parts divides the step. Without it there is one part.
	Parts func(ctx context.Context, tx pgx.Tx, date day.Date) ([]Part, error)
	// Next gives the records after one, in the order of their keys.
	Next func(ctx context.Context, tx pgx.Tx, date day.Date, p Part, after uuid.UUID, limit int) ([]uuid.UUID, error)
	// Do works on some records at once. When it fails, it is tried for each of
	// them alone, so that one bad account stops nobody else.
	Do func(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error
	// Failed is told of a record that was left out, so that nobody goes on with
	// it before somebody looked.
	Failed func(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, why string) error
	// Whole does everything in one transaction.
	Whole func(ctx context.Context, tx pgx.Tx, c change.Record) error
	// Moves: the step itself moves the business date and must not hold it.
	Moves bool
}

type Job struct {
	Name, Text string
	Steps      []Step
}

const (
	// The accounts of one go are held until it is saved, and a client who pays
	// from one of them waits for that. So a go is as large as fits into holds.
	first, fewest, inOneGo = 50, 5, 1000
	holds                  = 150 * time.Millisecond

	mostTries   = 3
	mostTrouble = 100 // in one part; more is no matter of single accounts
)

// Engine runs jobs. The zero values of Beside and Speed are the usual ones.
type Engine struct {
	Jobs []Job
	// Beside is how many parts one server runs at the same time.
	Beside int
	// Speed is the brake: at most so many records a second on one server, so
	// that payments go on beside a day end.
	Speed int
	Log   *slog.Logger
	// AnyDay lets a person end a day before it is over. Never in a live copy.
	AnyDay bool
	// ByHand leaves the day end to a person, so that a copy can play old
	// weeks. Never in a live copy.
	ByHand bool
	// Now is the clock. Tests set their own.
	Now func() time.Time
}

func (e Engine) with() Engine {
	if e.Beside == 0 {
		e.Beside = 4
	}
	if e.Speed == 0 {
		e.Speed = 20_000
	}
	if e.Now == nil {
		e.Now = time.Now
	}
	return e
}

func (e Engine) job(name string) *Job {
	for n := range e.Jobs {
		if e.Jobs[n].Name == name {
			return &e.Jobs[n]
		}
	}
	return nil
}

type run struct {
	id   uuid.UUID
	job  string
	date day.Date
}

// Work starts what is due and brings everything that runs one step further.
// Every server of the heavy group calls it every few seconds.
func (e Engine) Work(ctx context.Context, pool *pgxpool.Pool) error {
	e = e.with()
	if err := e.startDue(ctx, pool); err != nil {
		return err
	}
	rows, err := pool.Query(ctx, `SELECT id, job, business_date FROM jobs.run WHERE state = 'running' ORDER BY id`)
	if err != nil {
		return err
	}
	open, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x run, err error) { return x, r.Scan(&x.id, &x.job, &x.date) })
	if err != nil {
		return err
	}
	for _, r := range open {
		if job := e.job(r.job); job != nil {
			err = errors.Join(err, e.advance(ctx, pool, *job, r))
		}
	}
	return err
}

// lock lets one server at a time start runs and close steps.
func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310034)`)
	return err
}

// alone says that a job starts without a person.
func (e Engine) alone(s setting) bool { return s.active && !(e.ByHand && s.name == DayEnd) }

func (e Engine) startDue(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := states(ctx, pool)
	if err != nil {
		return err
	}
	for _, s := range list {
		// The run before this one may have moved the date.
		date, zone, err := place(ctx, pool)
		if err != nil {
			return err
		}
		if next := s.next(date, zone); !e.alone(s) || s.open || e.job(s.name) == nil || e.Now().Before(next) {
			continue
		}
		if err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if err := lock(ctx, tx); err != nil {
				return err
			}
			// Another server may have started it in between.
			again, err := states(ctx, tx)
			if err != nil {
				return err
			}
			for _, now := range again {
				if now.name == s.name && (now.open || now.last != s.last) {
					return nil
				}
			}
			c, err := change.OnServer(ctx, tx, "jobs.job.start", date, change.ServerWork)
			if err != nil {
				return err
			}
			_, err = e.start(ctx, tx, c, s.name, date, false)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (e Engine) start(ctx context.Context, tx pgx.Tx, c change.Record, job string, date day.Date, byHand bool) (id uuid.UUID, err error) {
	if err = tx.QueryRow(ctx, `INSERT INTO jobs.run (job, business_date, by_hand, change_id) VALUES ($1, $2, $3, $4) RETURNING id`, job, date, byHand, c.ID).Scan(&id); err != nil {
		return id, err
	}
	return id, audit.Changed(ctx, tx, c, audit.Line{Record: "jobs.run", ID: id, New: map[string]any{"name": e.job(job).Text, "business_date": date}})
}

// place gives the business date and the time zone of the head office.
func place(ctx context.Context, q database.Querier) (day.Date, *time.Location, error) {
	date, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return date, nil, err
	}
	_, _, name, err := organisation.Languages(ctx, q)
	if err != nil {
		return date, nil, err
	}
	zone, err := time.LoadLocation(name)
	return date, zone, err
}

// advance runs the steps of a job in their order. It returns when the job is
// done, when a part failed, or when another server still has a part.
func (e Engine) advance(ctx context.Context, pool *pgxpool.Pool, job Job, r run) error {
	for _, s := range job.Steps {
		if s.Later != "" {
			continue
		}
		if err := e.plan(ctx, pool, s, r); err != nil {
			return fmt.Errorf("%s, %s: %w", job.Name, s.Name, err)
		}
		if err := e.runParts(ctx, pool, s, r); err != nil {
			return fmt.Errorf("%s, %s: %w", job.Name, s.Name, err)
		}
		finished, err := closeStep(ctx, pool, s, r)
		if err != nil || !finished {
			return err
		}
	}
	_, err := pool.Exec(ctx, `UPDATE jobs.run SET state = 'done', ended_at = clock_timestamp() WHERE id = $1 AND state = 'running'`, r.id)
	if err == nil {
		e.Log.Info("job done", "job", job.Name, "business_date", r.date.String())
	}
	return err
}

// plan makes the parts of a step, once.
func (e Engine) plan(ctx context.Context, pool *pgxpool.Pool, s Step, r run) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx); err != nil {
			return err
		}
		added, err := tx.Exec(ctx, `INSERT INTO jobs.step (run_id, name) VALUES ($1, $2) ON CONFLICT DO NOTHING`, r.id, s.Name)
		if err != nil || added.RowsAffected() == 0 {
			return err
		}
		parts := []Part{{Name: "All"}}
		if s.Parts != nil {
			if parts, err = s.Parts(ctx, tx, r.date); err != nil {
				return err
			}
		}
		for _, p := range parts {
			var about *uuid.UUID
			if p.About != uuid.Nil {
				about = &p.About
			}
			if _, err := tx.Exec(ctx, `INSERT INTO jobs.part (run_id, step, name, about) VALUES ($1, $2, $3, $4)`, r.id, s.Name, p.Name, about); err != nil {
				return err
			}
		}
		return nil
	})
}

// closeStep says whether all parts are done. A part that failed for good stops
// the job until somebody runs it again.
func closeStep(ctx context.Context, pool *pgxpool.Pool, s Step, r run) (finished bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx); err != nil {
			return err
		}
		var waiting, failed int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE state = 'waiting'), count(*) FILTER (WHERE state = 'failed') FROM jobs.part WHERE run_id = $1 AND step = $2`, r.id, s.Name).
			Scan(&waiting, &failed); err != nil {
			return err
		}
		finished = waiting+failed == 0
		if finished {
			_, err := tx.Exec(ctx, `UPDATE jobs.step SET ended_at = coalesce(ended_at, clock_timestamp()) WHERE run_id = $1 AND name = $2`, r.id, s.Name)
			return err
		}
		if waiting == 0 {
			_, err := tx.Exec(ctx, `UPDATE jobs.run SET state = 'failed' WHERE id = $1 AND state = 'running'`, r.id)
			return err
		}
		return nil
	})
	return finished, err
}

// runParts takes the waiting parts that no other server has, some at a time.
func (e Engine) runParts(ctx context.Context, pool *pgxpool.Pool, s Step, r run) error {
	rows, err := pool.Query(ctx, `SELECT id FROM jobs.part WHERE run_id = $1 AND step = $2 AND state = 'waiting' ORDER BY id`, r.id, s.Name)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	todo := make(chan uuid.UUID, len(ids))
	for _, id := range ids {
		todo <- id
	}
	close(todo)
	var all sync.WaitGroup
	errs := make([]error, min(e.Beside, len(ids)))
	for n := range errs {
		all.Go(func() {
			for id := range todo {
				errs[n] = errors.Join(errs[n], e.runPart(ctx, pool, s, r, id))
			}
		})
	}
	all.Wait()
	return errors.Join(errs...)
}

func (e Engine) runPart(ctx context.Context, pool *pgxpool.Pool, s Step, r run, id uuid.UUID) error {
	size := first
	for {
		began := time.Now()
		n, more, err := oneGo(ctx, pool, s, r, id, size)
		took := time.Since(began)
		switch {
		case ctx.Err() != nil:
			return nil // the server stops; another one goes on
		case database.Code(err) == database.CodeLockTimeout:
			e.Log.Warn("a part of a job waits for a lock", "job", r.job, "step", s.Name)
			return nil // the next round tries again
		case err != nil:
			return e.failed(ctx, pool, s, r, id, err)
		case !more:
			return nil
		}
		size = int(min(max(int64(size)*int64(holds)/int64(max(took, 1)), int64(size)/2, fewest), int64(size)*2, inOneGo))
		// The brake.
		least := time.Duration(n) * time.Second * time.Duration(e.Beside) / time.Duration(e.Speed)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(least - took):
		}
	}
}

// failed keeps why, and gives up after some tries.
func (e Engine) failed(ctx context.Context, pool *pgxpool.Pool, s Step, r run, id uuid.UUID, why error) error {
	e.Log.Error("a part of a job failed", "alert", "job_failed", "job", r.job, "step", s.Name, "part", id, "error", why.Error())
	text := []rune(why.Error())
	_, err := pool.Exec(ctx, `UPDATE jobs.part SET tries = tries + 1, error = $2, state = CASE WHEN tries + 1 >= $3 THEN 'failed' ELSE state END WHERE id = $1 AND state = 'waiting'`,
		id, string(text[:min(len(text), 1000)]), mostTries)
	return err
}

// oneGo does the next records of a part. The work, its audit line and the
// place where the part stands are saved together or not at all.
func oneGo(ctx context.Context, pool *pgxpool.Pool, s Step, r run, id uuid.UUID, size int) (n int, more bool, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '5s'`); err != nil {
			return err
		}
		var p Part
		var last, about *uuid.UUID
		var trouble int
		err := tx.QueryRow(ctx, `SELECT name, about, last_id, (SELECT count(*) FROM jobs.trouble t WHERE t.part_id = p.id) FROM jobs.part p WHERE id = $1 AND state = 'waiting' FOR UPDATE SKIP LOCKED`, id).
			Scan(&p.Name, &about, &last, &trouble)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // done, or another server has it
		}
		if err != nil {
			return err
		}
		if about != nil {
			p.About = *about
		}
		if !s.Moves {
			date, err := organisation.HoldBusinessDate(ctx, tx)
			if err != nil {
				return err
			}
			if r.job == DayEnd && date != r.date {
				return fmt.Errorf("the business date is %s and not %s", date, r.date)
			}
		}
		c, err := change.OnServer(ctx, tx, action.Name("jobs."+r.job+"."+s.Name), r.date, change.ServerWork)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		if s.Whole != nil {
			if err := s.Whole(ctx, tx, c); err != nil {
				return err
			}
		} else {
			after := uuid.Nil
			if last != nil {
				after = *last
			}
			if ids, err = s.Next(ctx, tx, r.date, p, after, size); err != nil {
				return err
			}
			if err := together(ctx, tx, c, s, id, ids, trouble); err != nil {
				return err
			}
		}
		n, more = len(ids), s.Whole == nil && len(ids) == size
		state := "done"
		if more {
			state = "waiting"
		}
		if n > 0 {
			last = &ids[n-1]
		}
		var records int64
		if err := tx.QueryRow(ctx, `UPDATE jobs.part SET state = $2, last_id = $3, records = records + $4, error = NULL, started_at = coalesce(started_at, transaction_timestamp()),
			ended_at = CASE WHEN $2 = 'done' THEN clock_timestamp() END WHERE id = $1 RETURNING records`, id, state, last, n).Scan(&records); err != nil {
			return err
		}
		return audit.Changed(ctx, tx, c, audit.Line{Record: "jobs.part", ID: id, New: map[string]any{"name": s.Text + ", " + p.Name, "state": state, "records": records}})
	})
	return n, more, err
}

// together does all records at once, or one by one when that fails.
func together(ctx context.Context, tx pgx.Tx, c change.Record, s Step, part uuid.UUID, ids []uuid.UUID, trouble int) error {
	if len(ids) == 0 {
		return nil
	}
	alone := func(ids []uuid.UUID) error {
		return pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error { return s.Do(ctx, tx, c, ids) })
	}
	err := alone(ids)
	if err == nil {
		return nil
	}
	if notItsFault(ctx, err) {
		return err
	}
	for _, id := range ids {
		err := alone([]uuid.UUID{id})
		if err == nil {
			continue
		}
		if notItsFault(ctx, err) {
			return err
		}
		if trouble++; trouble > mostTrouble {
			return fmt.Errorf("more than %d records failed, the last one because: %w", mostTrouble, err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO jobs.trouble (part_id, record_id, error) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, part, id, err.Error()); err != nil {
			return err
		}
		if s.Failed != nil {
			why := err.Error()
			if err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error { return s.Failed(ctx, tx, c, id, why) }); err != nil {
				return err
			}
		}
	}
	return nil
}

// notItsFault: the database or the server has a problem, not this record.
func notItsFault(ctx context.Context, err error) bool {
	var pg *pgconn.PgError
	if ctx.Err() != nil {
		return true
	}
	if !errors.As(err, &pg) {
		return false
	}
	switch pg.Code[:2] {
	case "08", "25", "40", "53", "54", "55", "57", "58", "XX":
		return true
	}
	return false
}
