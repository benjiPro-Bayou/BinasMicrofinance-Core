package jobs

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/record"
)

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

// setting is a job with its last run.
type setting struct {
	name, runsAt string
	active       bool
	version      int
	last         uuid.UUID
	open         bool
	started      time.Time
}

func states(ctx context.Context, q database.Querier) ([]setting, error) {
	rows, err := q.Query(ctx, `
		SELECT j.name, to_char(j.runs_at, 'HH24:MI'), j.active, j.version, coalesce(r.id, '00000000-0000-0000-0000-000000000000'), coalesce(r.state <> 'done', false), coalesce(r.started_at, 'epoch')
		FROM jobs.job j LEFT JOIN LATERAL (SELECT id, state, started_at FROM jobs.run WHERE job = j.name ORDER BY id DESC LIMIT 1) r ON true
		ORDER BY j.name = $1 DESC, j.name`, DayEnd)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s setting, err error) {
		return s, r.Scan(&s.name, &s.runsAt, &s.active, &s.version, &s.last, &s.open, &s.started)
	})
}

// next says when a job runs by itself. The day end runs in the night after
// its business date, so nights that were missed follow one after the other.
// The others run once a day.
func (s setting) next(date day.Date, zone *time.Location) time.Time {
	if s.name != DayEnd {
		if s.last == uuid.Nil {
			return s.started
		}
		date = today(s.started, zone)
	}
	at, _ := time.ParseInLocation(time.DateOnly+" 15:04", date.Add(1).String()+" "+s.runsAt, zone)
	return at
}

func today(now time.Time, zone *time.Location) day.Date {
	d, _ := day.Parse(now.In(zone).Format(time.DateOnly))
	return d
}

// mayRun says why a job cannot start by hand now.
func (e Engine) mayRun(s setting, date day.Date, zone *time.Location) error {
	switch now := today(e.Now(), zone); {
	case s.open:
		return problem("job_runs", "this job runs already")
	case s.name != DayEnd:
		return nil
	case !e.AnyDay && !date.Before(now):
		return problem("day_not_over", "a day can end when it is over")
	case !date.Before(now.Add(daysAhead)):
		return problem("too_far_ahead", "the business date is too far ahead of today")
	}
	return nil
}

// daysAhead: the ledger takes no date more than a week ahead of today.
const daysAhead = 6

func (e Engine) List(ctx context.Context, q database.Querier) (out coreapi.JobList, err error) {
	e = e.with()
	date, zone, err := place(ctx, q)
	if err != nil {
		return out, err
	}
	list, err := states(ctx, q)
	if err != nil {
		return out, err
	}
	out = coreapi.JobList{Items: []coreapi.Job{}, BusinessDate: date, Today: today(e.Now(), zone)}
	for _, s := range list {
		job := e.job(s.name)
		if job == nil {
			continue
		}
		j := coreapi.Job{Job: s.name, Name: job.Text, RunsAt: s.runsAt, Active: s.active, Version: s.version, MayRun: e.mayRun(s, date, zone) == nil}
		for _, step := range job.Steps {
			j.Steps = append(j.Steps, coreapi.JobStep{Text: step.Text, Later: text(step.Later)})
		}
		if e.alone(s) && !s.open {
			next := s.next(date, zone)
			if next.Before(e.Now()) {
				next = e.Now()
			}
			j.NextRun = &next
		}
		if s.last != uuid.Nil {
			runs, err := readRuns(ctx, q, `r.id = $1`, 1, s.last)
			if err != nil {
				return out, err
			}
			j.LastRun = &runs[0]
		}
		out.Items = append(out.Items, j)
	}
	return out, nil
}

func text(t string) *string {
	if t == "" {
		return nil
	}
	return &t
}

func readRuns(ctx context.Context, q database.Querier, which string, limit int, args ...any) ([]coreapi.JobRun, error) {
	rows, err := q.Query(ctx, `
		SELECT r.id, r.job, r.business_date, r.by_hand, r.state, r.started_at, r.ended_at,
			(SELECT p.error FROM jobs.part p WHERE p.run_id = r.id AND p.error IS NOT NULL ORDER BY p.id LIMIT 1),
			(SELECT count(*) FROM jobs.trouble t JOIN jobs.part p ON p.id = t.part_id WHERE p.run_id = r.id)
		FROM jobs.run r WHERE `+which+` ORDER BY r.id DESC LIMIT $`+[]string{"1", "2", "3"}[len(args)], append(args, limit)...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (r coreapi.JobRun, err error) {
		return r, row.Scan(&r.Id, &r.Job, &r.BusinessDate, &r.ByHand, &r.State, &r.StartedAt, &r.EndedAt, &r.Error, &r.Troubles)
	})
}

func (e Engine) Runs(ctx context.Context, q database.Querier, job string, p coreapi.ListJobRunsParams) (out coreapi.JobRunList, err error) {
	if e.job(job) == nil {
		return out, record.NotFound
	}
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	out.Items, err = readRuns(ctx, q, `r.job = $1 AND ($2::uuid IS NULL OR r.id < $2)`, limit+1, job, after)
	if err == nil && len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, err
}

// Run gives one run with all steps of the job, also those that did not begin.
func (e Engine) Run(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.JobRunFull, err error) {
	runs, err := readRuns(ctx, q, `r.id = $1`, 1, id)
	if err != nil {
		return out, err
	}
	if len(runs) == 0 || e.job(runs[0].Job) == nil {
		return out, record.NotFound
	}
	job := e.job(runs[0].Job)
	out.Run, out.Name = runs[0], job.Text

	troubles := map[uuid.UUID][]coreapi.JobTrouble{}
	rows, err := q.Query(ctx, `SELECT t.part_id, t.record_id, t.error FROM jobs.trouble t JOIN jobs.part p ON p.id = t.part_id WHERE p.run_id = $1 ORDER BY t.id LIMIT 1000`, id)
	if err != nil {
		return out, err
	}
	var part uuid.UUID
	var t coreapi.JobTrouble
	if _, err := pgx.ForEachRow(rows, []any{&part, &t.RecordId, &t.Error}, func() error {
		troubles[part] = append(troubles[part], t)
		return nil
	}); err != nil {
		return out, err
	}
	parts := map[string][]coreapi.JobPart{}
	if rows, err = q.Query(ctx, `
		SELECT step, id, name, CASE WHEN state = 'waiting' AND started_at IS NOT NULL THEN 'running' ELSE state END, records, tries, repeated, error, started_at, ended_at
		FROM jobs.part WHERE run_id = $1 ORDER BY id`, id); err != nil {
		return out, err
	}
	var step string
	var p coreapi.JobPart
	if _, err := pgx.ForEachRow(rows, []any{&step, &p.Id, &p.Name, &p.State, &p.Records, &p.Tries, &p.Repeated, &p.Error, &p.StartedAt, &p.EndedAt}, func() error {
		one := p
		one.Troubles = troubles[p.Id]
		if one.Troubles == nil {
			one.Troubles = []coreapi.JobTrouble{}
		}
		parts[step] = append(parts[step], one)
		return nil
	}); err != nil {
		return out, err
	}
	ended := map[string]bool{}
	if rows, err = q.Query(ctx, `SELECT name, ended_at IS NOT NULL FROM jobs.step WHERE run_id = $1`, id); err != nil {
		return out, err
	}
	var done bool
	if _, err := pgx.ForEachRow(rows, []any{&step, &done}, func() error { ended[step] = done; return nil }); err != nil {
		return out, err
	}
	for _, s := range job.Steps {
		one := coreapi.JobRunStep{Text: s.Text, Later: text(s.Later), State: coreapi.JobWaiting, Parts: parts[s.Name]}
		if one.Parts == nil {
			one.Parts = []coreapi.JobPart{}
		}
		if done, begun := ended[s.Name]; begun {
			one.State = coreapi.JobRunning
			if done {
				one.State = coreapi.JobDone
			}
		}
		for _, p := range one.Parts {
			if p.State == coreapi.JobFailed {
				one.State = coreapi.JobFailed
			}
		}
		out.Steps = append(out.Steps, one)
	}
	return out, nil
}

func (e Engine) Save(ctx context.Context, tx pgx.Tx, c change.Record, name string, in coreapi.JobInput) (int, error) {
	job := e.job(name)
	if job == nil {
		return 0, record.NotFound
	}
	if name == DayEnd && in.RunsAt >= "06:00" {
		return 0, httpapi.Wrong("runs_at", "night_only", "the day end starts between 00:00 and 05:59, when the day is over")
	}
	if name == DayEnd && !in.Active {
		return 0, httpapi.Wrong("active", "day_end_stays", "the day end cannot be switched off")
	}
	type shown struct {
		Name   string `json:"name"`
		RunsAt string `json:"runs_at"`
		Active bool   `json:"active"`
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "jobs.job"}, in.Version, nil,
		func() (*shown, error) {
			s := shown{Name: job.Text}
			return &s, tx.QueryRow(ctx, `SELECT to_char(runs_at, 'HH24:MI'), active FROM jobs.job WHERE name = $1`, name).Scan(&s.RunsAt, &s.Active)
		},
		func() error {
			done, err := tx.Exec(ctx, `UPDATE jobs.job SET runs_at = $2::text::time, active = $3, version = version + 1 WHERE name = $1 AND version = $4`, name, in.RunsAt, in.Active, in.Version)
			if err == nil && done.RowsAffected() == 0 {
				return record.ErrVersion
			}
			return err
		})
}

// Start starts a job by hand. The background program sees it and does it.
func (e Engine) Start(ctx context.Context, tx pgx.Tx, c change.Record, name string) error {
	e = e.with()
	if e.job(name) == nil {
		return record.NotFound
	}
	if err := lock(ctx, tx); err != nil {
		return err
	}
	date, zone, err := place(ctx, tx)
	if err != nil {
		return err
	}
	list, err := states(ctx, tx)
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.name == name {
			if err := e.mayRun(s, date, zone); err != nil {
				return err
			}
		}
	}
	_, err = e.start(ctx, tx, c, name, date, true)
	return err
}

// Again lets a failed part try again from where it stood.
func (e Engine) Again(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	var run uuid.UUID
	var step, name, job, why string
	var date day.Date
	err := tx.QueryRow(ctx, `SELECT p.run_id, p.step, p.name, r.job, r.business_date, coalesce(p.error, '') FROM jobs.part p JOIN jobs.run r ON r.id = p.run_id WHERE p.id = $1`, id).Scan(&run, &step, &name, &job, &date, &why)
	if errors.Is(err, pgx.ErrNoRows) {
		return record.NotFound
	}
	if err != nil {
		return err
	}
	done, err := tx.Exec(ctx, `UPDATE jobs.part SET state = 'waiting', tries = 0, repeated = repeated + 1 WHERE id = $1 AND state = 'failed'`, id)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return problem("part_not_failed", "only a part that failed runs again")
	}
	if _, err := tx.Exec(ctx, `UPDATE jobs.run SET state = 'running' WHERE id = $1`, run); err != nil {
		return err
	}
	if j := e.job(job); j != nil {
		job = j.Text
		for _, s := range j.Steps {
			if s.Name == step {
				step = s.Text
			}
		}
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "jobs.part", ID: id, Old: map[string]any{"state": "failed", "error": why},
		New: map[string]any{"name": job + ", " + step + ", " + name, "business_date": date, "state": "waiting"}})
}

// Failure is a part that waits for a person.
type Failure struct {
	Part uuid.UUID
	// Repeated says how often somebody ran it again before.
	Repeated int
}

func Failures(ctx context.Context, pool *pgxpool.Pool) ([]Failure, error) {
	rows, err := pool.Query(ctx, `SELECT p.id, p.repeated FROM jobs.part p JOIN jobs.run r ON r.id = p.run_id WHERE r.state <> 'done' AND p.state = 'failed'`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Failure])
}
