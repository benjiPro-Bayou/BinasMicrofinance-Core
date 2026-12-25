package reports

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

const (
	askLarge action.Name = "reports.large.ask"

	keptRecord = "reports.kept"
	keepDays   = 400 // a year and the time to look back at it
	mostTries  = 3
	mostOpen   = 10 // reports that one person waits for
	// patient is how long a report waits for the end of the day before, or for
	// a free place, before that counts as a try.
	patient = 3 * time.Hour
	// takenOver: a server that does not finish by then has stopped.
	takenOver = inside.ReportLimit + 5*time.Minute

	keptReady  = "reports.ready"
	keptFailed = "reports.not_ready"
)

// Messages never hold what a report says, only that it is there.
func Messages() []messages.Kind {
	report := []messages.Field{{Name: "report", Text: "Name of the report", Sample: "Trial balance"}}
	return []messages.Kind{
		{Kind: keptReady, Name: "Report is ready", Group: "Reports", Class: inside.ReminderClass, Fields: report, First: []string{inside.Email},
			Title: "Your report is ready", Body: "[report] is ready. Sign in to the portal and open it under Reports, Made for me."},
		{Kind: keptFailed, Name: "Report could not be made", Group: "Reports", Class: inside.ReminderClass, Fields: report, First: []string{inside.Email},
			Title: "Your report could not be made", Body: "[report] could not be made. The reason is in the portal, under Reports, Made for me."},
	}
}

// order finds the report and looks at the choices as if it ran now.
func (m Module) order(ctx context.Context, i *program.Institution, id uuid.UUID, choices coreapi.ReportChoices, form coreapi.ReportForm) (r run, err error) {
	r = run{action: see, choices: choices}
	if err := m.find(ctx, i, id, &r); err != nil {
		return r, err
	}
	if form != coreapi.FormScreen && !r.where.Exports {
		return r, errExports
	}
	if err := r.check(); err != nil {
		return r, err
	}
	_, err = r.offices(ctx, i.Pool)
	return r, err
}

// AskKept makes a report in the background for the one who asks.
func (m Module) AskKept(ctx context.Context, i *program.Institution, id uuid.UUID, in coreapi.KeptReportInput) (out coreapi.KeptReport, err error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	r, err := m.order(ctx, i, id, in.Choices, in.Form)
	if err != nil {
		return out, err
	}
	if _, err := r.facts(ctx, i.Pool); err != nil {
		return out, err
	}
	var open int
	if err := i.Pool.QueryRow(ctx, `SELECT count(*) FROM reports.kept WHERE user_id = $1 AND next_at IS NOT NULL AND schedule_id IS NULL`, me.ID).Scan(&open); err != nil {
		return out, err
	}
	if open >= mostOpen {
		return out, problem(http.StatusTooManyRequests, "reports_waiting", "wait until some of your reports are ready")
	}
	kept, err := insertOwn(ctx, i.Pool, m.now(), id, me.ID, in.Choices, in.Form, nil)
	if err != nil {
		return out, err
	}
	list, err := keptOf(ctx, i.Pool, `WHERE k.id = $1`, kept)
	if err != nil {
		return out, err
	}
	return list[0].shown(), nil
}

func insertOwn(ctx context.Context, q database.Querier, now time.Time, report, user uuid.UUID, choices coreapi.ReportChoices, form coreapi.ReportForm, large *uuid.UUID) (id uuid.UUID, err error) {
	return id, q.QueryRow(ctx, `INSERT INTO reports.kept (due_at, next_at, report_id, user_id, choices, form, large, change_id) VALUES ($1, $1, $2, $3, $4, $5, $6::uuid IS NOT NULL, $6) RETURNING id`,
		now, report, user, choices, form, large).Scan(&id)
}

// AskLarge makes a file with more rows than one person takes out alone. It
// runs after a second person said yes.
func (m Module) AskLarge(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, id uuid.UUID, in coreapi.ReportFileInput) error {
	r, err := m.order(ctx, i, id, in.Choices, coreapi.ReportForm(in.Form))
	if err != nil {
		return err
	}
	facts, err := r.facts(ctx, tx)
	if err != nil {
		return err
	}
	me, err := access.Asks(ctx)
	if err != nil {
		return err
	}
	kept, err := insertOwn(ctx, tx, m.now(), id, me.ID, in.Choices, coreapi.ReportForm(in.Form), &c.ID)
	if err != nil {
		return err
	}
	line := audit.Line{Record: keptRecord, ID: kept, New: map[string]any{"report": r.report.Name, "choices": facts, "form": in.Form, "for": me.FirstName + " " + me.LastName, "rows_at_most": inside.RowsInLarge}}
	if in.Choices.OfficeId != nil {
		line.Office = *in.Choices.OfficeId
	} else if !r.where.Everywhere {
		line.Office = me.Office
	}
	return audit.Changed(ctx, tx, c, line)
}

// keptOne is one report for one person.
type keptOne struct {
	id, report, user uuid.UUID
	schedule         *uuid.UUID
	name             string
	dueAt, askedAt   time.Time
	choices          coreapi.ReportChoices
	form             coreapi.ReportForm
	large, digits    bool
	state            coreapi.KeptState
	tries            int
	run, file        *uuid.UUID
	readyAt          *time.Time
	problem          *string
	// Of its run.
	number, rows *int
	facts        []coreapi.ReportFact
	offices      []uuid.UUID
}

func keptOf(ctx context.Context, q database.Querier, rest string, args ...any) ([]keptOne, error) {
	rows, err := q.Query(ctx, `
		SELECT k.id, k.report_id, k.user_id, k.schedule_id, coalesce(x.name, r.name), k.due_at, coalesce(uuid_extract_timestamp(k.id), k.due_at), k.choices, k.form, k.large, k.digits, k.state, k.tries,
			k.run_id, k.file_id, k.ready_at, k.problem, x.number, x.rows, coalesce(x.choices, '[]'), x.offices
		FROM reports.kept k JOIN reports.report r ON r.id = k.report_id LEFT JOIN reports.run x ON x.id = k.run_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (k keptOne, err error) {
		var choices, facts []byte
		if err := r.Scan(&k.id, &k.report, &k.user, &k.schedule, &k.name, &k.dueAt, &k.askedAt, &choices, &k.form, &k.large, &k.digits, &k.state, &k.tries,
			&k.run, &k.file, &k.readyAt, &k.problem, &k.number, &k.rows, &facts, &k.offices); err != nil {
			return k, err
		}
		return k, errors.Join(json.Unmarshal(choices, &k.choices), json.Unmarshal(facts, &k.facts))
	})
}

func (k keptOne) shown() coreapi.KeptReport {
	out := coreapi.KeptReport{Id: k.id, Report: k.name, Number: k.number, Choices: k.facts, Form: k.form, State: k.state, ByTime: k.schedule != nil, AskedAt: k.askedAt,
		ReadyAt: k.readyAt, Rows: k.rows, Problem: k.problem}
	if k.readyAt != nil {
		until := k.readyAt.AddDate(0, 0, keepDays)
		out.Until = &until
	}
	if k.number != nil && k.form != coreapi.FormScreen {
		name, _ := fileName(k.name, *k.number, string(k.form))
		out.File = &name
	}
	return out
}

// Kept lists what was made for the one who asks.
func (m Module) Kept(ctx context.Context, q database.Querier, p coreapi.ListKeptReportsParams) (out coreapi.KeptReportList, err error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return out, err
	}
	_, before, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	list, err := keptOf(ctx, q, `WHERE k.user_id = $1 AND ($2::uuid IS NULL OR k.id < $2) AND NOT EXISTS (SELECT FROM unnest($3::text[]) w WHERE position(w IN lower(r.name)) = 0)
		ORDER BY k.id DESC LIMIT $4`, me.ID, before, listing.Words(p.Search), limit+1)
	if err != nil {
		return out, err
	}
	if len(list) > limit {
		list = list[:limit]
		out.Next = listing.Cursor{ID: list[limit-1].id}.Text()
	}
	out.Items = []coreapi.KeptReport{}
	for _, k := range list {
		out.Items = append(out.Items, k.shown())
	}
	return out, nil
}

// open lets a person read an own report again, but only while the roles still
// show all that is in it, and writes it down.
func (m Module) open(ctx context.Context, i *program.Institution, id uuid.UUID, screen bool) (*keptOne, io.Reader, int64, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, nil, 0, err
	}
	list, err := keptOf(ctx, i.Pool, `WHERE k.id = $1 AND k.user_id = $2 AND k.state = 'ready'`, id, me.ID)
	if err != nil {
		return nil, nil, 0, err
	}
	if len(list) == 0 || (list[0].form == coreapi.FormScreen) != screen {
		return nil, nil, 0, record.NotFound
	}
	k := &list[0]
	var r run
	if err := m.find(ctx, i, k.report, &r); err != nil {
		return nil, nil, 0, err
	}
	lost := problem(http.StatusForbidden, "report_not_yours", "your role does not see everything in this report any more")
	if !r.where.Everywhere && (k.offices == nil || slices.ContainsFunc(k.offices, func(o uuid.UUID) bool { return !r.where.Covers(o) })) {
		return nil, nil, 0, lost
	}
	if k.digits {
		if roles, err := m.Access.RolesOf(ctx, i, digits); err != nil || len(roles) == 0 {
			return nil, nil, 0, errors.Join(err, lost)
		}
	}
	what := coreapi.ReportSeen
	if !screen {
		if what = coreapi.ReportWhat(k.form); !r.where.Exports {
			return nil, nil, 0, errExports
		}
	}
	facts := append(slices.Clone(k.facts), coreapi.ReportFact{Name: "Kept report", Value: "RP-" + strconv.Itoa(*k.number)})
	var line uuid.UUID
	if err := i.Pool.QueryRow(ctx, `
		INSERT INTO reports.run (report_id, name, user_id, user_office_id, what, offices, choices) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
		k.report, k.name, me.ID, me.Office, what, k.offices, facts).Scan(&line); err != nil {
		return nil, nil, 0, err
	}
	if err := audit.Noted(ctx, i.Pool, audit.Look, see, me.Actor(), audit.Line{Record: "reports.run", ID: line, New: map[string]any{"report": k.name, "what": what, "kept": *k.number}}); err != nil {
		return nil, nil, 0, err
	}
	content, size, err := m.Files.Read(ctx, i, *k.file)
	why := ""
	if err != nil {
		why = "the file did not come"
	}
	if _, err2 := i.Pool.Exec(ctx, `UPDATE reports.run SET ended_at = clock_timestamp(), rows = $2, problem = nullif($3, '') WHERE id = $1`, line, k.rows, why); err2 != nil {
		err = errors.Join(err, err2)
	}
	if err == nil && !screen {
		err = m.Access.Exported(ctx, i, me.Actor(), *k.rows)
	}
	return k, content, size, err
}

func (m Module) OpenKept(ctx context.Context, i *program.Institution, id uuid.UUID) (out coreapi.ReportResult, err error) {
	_, content, _, err := m.open(ctx, i, id, true)
	if err != nil {
		return out, err
	}
	return out, json.NewDecoder(content).Decode(&out)
}

func (m Module) TakeKept(ctx context.Context, i *program.Institution, id uuid.UUID) (io.Reader, int64, error) {
	_, content, size, err := m.open(ctx, i, id, false)
	return content, size, err
}

// MakeNext makes the next report that waits, and says whether there was one.
// What a person waits for now goes before what is sent by time.
func (m Module) MakeNext(ctx context.Context, i *program.Institution) (bool, error) {
	now := m.now()
	var id uuid.UUID
	err := i.Pool.QueryRow(ctx, `
		UPDATE reports.kept SET state = 'running', tries = tries + 1, next_at = $2 WHERE id = (
			SELECT id FROM reports.kept WHERE next_at <= $1 ORDER BY schedule_id IS NOT NULL, next_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id`, now, now.Add(takenOver)).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	list, err := keptOf(ctx, i.Pool, `WHERE k.id = $1`, id)
	if err != nil {
		return true, err
	}
	k := list[0]
	if k.tries > mostTries { // each server that tried it has stopped
		return true, m.over(ctx, i, k, coreapi.KeptFailed, "the system stopped while it made this report")
	}
	err = m.make(ctx, i, &k)
	if err == nil || ctx.Err() != nil {
		return true, nil // after a stop, another server takes it over
	}
	return true, m.failed(ctx, i, k, err)
}

var (
	errDayOpen = errors.New("the business day before is not closed yet")
	errGone    = errors.New("the person does not work here now")
)

func (m Module) make(ctx context.Context, i *program.Institution, k *keptOne) error {
	as, works, err := m.Access.For(ctx, i, k.user)
	if err != nil {
		return err
	}
	if !works {
		return errGone
	}
	r := run{action: see, what: coreapi.ReportMade, choices: k.choices, rows: inside.RowsOnScreen, large: k.large, later: true, byTime: k.schedule != nil}
	if err := m.find(as, i, k.report, &r); err != nil {
		return err
	}
	if k.schedule != nil {
		if err := m.fillDays(ctx, i.Pool, k, r.report.Dates); err != nil {
			return err
		}
		r.choices = k.choices
	}
	// Who may not take files out reads it in the portal.
	if k.form != coreapi.FormScreen && !r.where.Exports {
		k.form, r.large = coreapi.FormScreen, false
	}
	if k.form != coreapi.FormScreen {
		r.file, r.rows = string(k.form), inside.RowsInFile
	}
	table, result, err := m.do(as, i, &r)
	if err != nil {
		return err
	}
	content := table.File
	if k.form == coreapi.FormScreen {
		if content, err = json.Marshal(result); err != nil {
			return err
		}
	}
	name, kind := fileName(r.report.Name, result.Number, string(k.form))
	file, err := m.Files.Keep(ctx, i, keptRecord, k.id, k.user, name, kind, content)
	if err != nil {
		return err
	}
	k.run, k.file, k.digits = &r.id, &file, r.digits
	return m.over(ctx, i, *k, coreapi.KeptReady, "")
}

// fillDays decides once which days a report by time is about, and waits until
// they are closed.
func (m Module) fillDays(ctx context.Context, q database.Querier, k *keptOne, dates coreapi.ReportDates) error {
	if dates == coreapi.DatesNone || k.choices.Day != nil || k.choices.To != nil {
		return nil
	}
	s, err := oneSchedule(ctx, q, *k.schedule)
	if err != nil {
		return err
	}
	_, zoneName, err := access.Clock(ctx, q)
	if err != nil {
		return err
	}
	zone, err := time.LoadLocation(zoneName)
	if err != nil {
		return err
	}
	due, err := day.Parse(k.dueAt.In(zone).Format(time.DateOnly))
	if err != nil {
		return err
	}
	date, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return err
	}
	if date.Before(due) {
		return errDayOpen
	}
	last := due.Add(-1)
	if due.Before(date) { // an evening after the day end
		last = due
	}
	days := s.when.covers(dates, last)
	k.choices.Day, k.choices.From, k.choices.To = days.Day, days.From, days.To
	_, err = q.Exec(ctx, `UPDATE reports.kept SET choices = $2 WHERE id = $1`, k.id, k.choices)
	return err
}

// over ends the work on a report and tells the person. When another server
// took it over meanwhile, its result counts.
func (m Module) over(ctx context.Context, i *program.Institution, k keptOne, state coreapi.KeptState, why string) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, `
			UPDATE reports.kept SET state = $3, next_at = NULL, run_id = $4, file_id = $5, form = $6, digits = $7, ready_at = CASE WHEN $3 = 'ready' THEN $8::timestamptz END, problem = nullif($9, '')
			WHERE id = $1 AND tries = $2 AND state = 'running'`, k.id, k.tries, state, k.run, k.file, k.form, k.digits, m.now(), why)
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		kind := keptReady
		if state != coreapi.KeptReady {
			if k.schedule != nil {
				return nil // the administrators hear it, and the page of the sending shows it
			}
			kind = keptFailed
		}
		return m.Access.TellUsers(ctx, tx, keys, []uuid.UUID{k.user}, kind, map[string]string{"report": k.name})
	})
}

func (m Module) failed(ctx context.Context, i *program.Institution, k keptOne, why error) error {
	var p httpapi.Problem
	text, known := "something went wrong here", errors.As(why, &p)
	if known {
		text = p.Message
	}
	again := func(after time.Duration, tries int) error {
		_, err := i.Pool.Exec(ctx, `UPDATE reports.kept SET state = 'waiting', next_at = $3, tries = $4, problem = $5 WHERE id = $1 AND tries = $2 AND state = 'running'`,
			k.id, k.tries, m.now().Add(after), tries, text)
		return err
	}
	young := m.now().Before(k.dueAt.Add(patient))
	switch {
	case errors.Is(why, errGone):
		return m.over(ctx, i, k, coreapi.KeptStopped, errGone.Error())
	case known && (p.Status == http.StatusNotFound || p.Code == "not_allowed" || p.Code == "outside_office"):
		return m.over(ctx, i, k, coreapi.KeptStopped, "the person has no role that sees this report now")
	case errors.Is(why, errDayOpen):
		if text = errDayOpen.Error(); young {
			return again(5*time.Minute, k.tries-1)
		}
	case p.Code == "reports_busy" && young:
		return again(time.Minute, k.tries-1)
	case known && p.Status == http.StatusUnprocessableEntity && k.schedule == nil:
		// The same choices give the same answer, so the person hears it at once.
		return m.over(ctx, i, k, coreapi.KeptFailed, text)
	}
	if k.tries < mostTries {
		err := again(time.Duration(k.tries*k.tries)*5*time.Minute, k.tries)
		if !known && !errors.Is(why, errDayOpen) {
			err = errors.Join(why, err) // for the log
		}
		return err
	}
	if err := m.over(ctx, i, k, coreapi.KeptFailed, text); err != nil || k.schedule == nil {
		return err
	}
	return m.Access.ReportFailed(ctx, i, "report "+k.schedule.String()+" "+k.dueAt.UTC().Format(time.RFC3339), k.name, k.dueAt)
}

// Forget removes the content of reports that were kept long enough. That they
// were made stays in the lists.
func (m Module) Forget(ctx context.Context, i *program.Institution) error {
	for {
		rows, err := i.Pool.Query(ctx, `SELECT id FROM reports.kept WHERE state = 'ready' AND ready_at < $1 ORDER BY ready_at LIMIT 100`, m.now().AddDate(0, 0, -keepDays))
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil || len(ids) == 0 {
			return err
		}
		for _, id := range ids {
			// First the state, so that nobody opens a file that is half gone.
			if _, err := i.Pool.Exec(ctx, `UPDATE reports.kept SET state = 'removed' WHERE id = $1`, id); err != nil {
				return err
			}
			if err := m.Files.RemoveOf(ctx, i, keptRecord, id); err != nil {
				_, back := i.Pool.Exec(ctx, `UPDATE reports.kept SET state = 'ready' WHERE id = $1`, id)
				return errors.Join(err, back)
			}
		}
	}
}

// Work sends what is due and makes what waits, until a moment.
func (m Module) Work(ctx context.Context, i *program.Institution, until time.Time) error {
	if err := m.SendDue(ctx, i); err != nil {
		return err
	}
	for time.Now().Before(until) {
		if more, err := m.MakeNext(ctx, i); err != nil || !more {
			return err
		}
	}
	return nil
}
