package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// interest is a step like those of the later stages: it books 1.00 on every
// client account, one part for each office.
func (b books) interest(before func(n int64, ids []uuid.UUID) error) jobs.Step {
	var calls atomic.Int64
	return jobs.Step{Name: "interest", Text: "Interest",
		Parts: func(context.Context, pgx.Tx, day.Date) (list []jobs.Part, err error) {
			for n, o := range b.offices {
				list = append(list, jobs.Part{Name: "Office " + strconv.Itoa(n+1), About: o})
			}
			return list, nil
		},
		Next: func(ctx context.Context, tx pgx.Tx, _ day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
			rows, err := tx.Query(ctx, `SELECT id FROM ledger.customer_account WHERE office_id = $1 AND id > $2 ORDER BY id LIMIT $3`, p.About, after, limit)
			if err != nil {
				return nil, err
			}
			return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		},
		Do: func(ctx context.Context, tx pgx.Tx, c change.Record, ids []uuid.UUID) error {
			for _, id := range ids {
				if _, err := ledger.Post(ctx, tx, c, ledger.Entry{Source: "savings.interest", SourceID: id, Office: b.of(id), Lines: []ledger.Line{
					{Office: b.of(id), Account: b.cash, Debit: b.amount("1.00")}, {Office: b.of(id), Account: b.savings, Customer: id, Credit: b.amount("1.00")}}}); err != nil {
					return err
				}
			}
			// Last, so that a stop here must undo what was booked above.
			return before(calls.Add(1), ids)
		}}
}

// engine has the real steps of the day end with this one in its place.
func (b books) engine(now string, step jobs.Step) jobs.Engine {
	list := regularJobs(&accounts.Module{}, &shares.Module{}, &loans.Module{}, &phoneloans.Module{})
	for n := range list[0].Steps {
		if list[0].Steps[n].Name == step.Name {
			list[0].Steps[n] = step
		}
	}
	at, err := time.Parse(time.RFC3339, now)
	if err != nil {
		b.t.Fatal(err)
	}
	return jobs.Engine{Jobs: list, Now: func() time.Time { return at }, Log: slog.New(slog.DiscardHandler)}
}

func (s tester) businessDate() string {
	s.t.Helper()
	return s.read("/system")["business_date"].(string)
}

func (s tester) job(name string) object {
	s.t.Helper()
	for _, j := range s.items("/jobs") {
		if j := j.(object); j["job"] == name {
			return j
		}
	}
	s.t.Fatalf("no job %s", name)
	return nil
}

// The server stops in the middle, again and again. Another one goes on, and
// the result is the one of a night without trouble.
func TestDayEndGoesOnWhereItStopped(t *testing.T) {
	t.Parallel()
	b := openBooks(t, 2, 4200, 0)
	pool := b.in().Pool
	bad := b.clients[17]
	for stops := range int64(4) {
		short, stop := context.WithCancel(ctx)
		e := b.engine("2026-12-24T21:31:00Z", b.interest(func(n int64, ids []uuid.UUID) error {
			if n == stops+1 {
				stop()
				return errors.New("the server stopped")
			}
			if slices.Contains(ids, bad) {
				return errors.New("this account has no rate")
			}
			return nil
		}))
		e.Beside = 1
		if err := e.Work(short, pool); err != nil && short.Err() == nil {
			t.Fatal(err)
		}
		stop()
		if b.businessDate() != "2026-12-24" {
			t.Fatal("the date moved before the work was done")
		}
	}
	e := b.engine("2026-12-24T21:31:00Z", b.interest(func(_ int64, ids []uuid.UUID) error {
		if slices.Contains(ids, bad) {
			return errors.New("this account has no rate")
		}
		return nil
	}))
	// Two servers at the same time.
	done := make(chan error)
	for range 2 {
		go func() { done <- e.Work(ctx, pool) }()
	}
	if err := errors.Join(<-done, <-done); err != nil {
		t.Fatal(err)
	}
	if err := e.Work(ctx, pool); err != nil { // in case each waited for the other
		t.Fatal(err)
	}
	if got := b.businessDate(); got != "2026-12-25" {
		t.Errorf("business date %s", got)
	}
	if n := b.copy.db.Count(t, `SELECT count(*) FROM ledger.customer_account WHERE balance = 1001`); n != 4199 {
		t.Errorf("%d accounts have the interest once", n)
	}
	if got := b.has(bad); got != "1000.00" {
		t.Errorf("the account with a fault: %s", got)
	}
	b.booksFit()

	b.app.jobs = e
	run := b.read("/job-runs/" + b.job("day_end")["last_run"].(object)["id"].(string))
	if r := run["run"].(object); r["state"] != "done" || fmt.Sprint(r["troubles"]) != "1" {
		t.Errorf("run: %v", r)
	}
	records := 0
	for _, s := range run["steps"].([]any) {
		for _, p := range s.(object)["parts"].([]any) {
			n, _ := strconv.Atoi(fmt.Sprint(p.(object)["records"]))
			records += n
			for _, x := range p.(object)["troubles"].([]any) {
				if x := x.(object); x["record_id"] != bad.String() || x["error"] != "this account has no rate" {
					t.Errorf("trouble: %v", x)
				}
			}
		}
	}
	if records != 4200 {
		t.Errorf("%d records", records)
	}

	// What finished cannot happen again, whatever a program tries.
	for _, sql := range []string{`UPDATE jobs.part SET state = 'waiting'`, `UPDATE jobs.run SET state = 'running', ended_at = NULL`,
		`INSERT INTO jobs.run (job, business_date, by_hand, change_id) SELECT job, business_date, true, change_id FROM jobs.run`,
		`UPDATE organisation.business_date SET date = date + 2`, `UPDATE organisation.business_date SET date = date - 1`} {
		if _, err := pool.Exec(ctx, sql); database.Code(err) != "23514" && database.Code(err) != "23505" {
			t.Errorf("%s: %v", sql, err)
		}
	}
}

func TestDayEndStopsWhenTheBooksDoNotFit(t *testing.T) {
	t.Parallel()
	b := openBooks(t, 1, 3, 0)
	pool := b.in().Pool
	e := b.engine("2026-12-24T21:31:00Z", jobs.Step{})
	b.app.jobs = e
	wrong := func(by string) {
		b.copy.db.Exec(t, `ALTER TABLE ledger.customer_account DISABLE TRIGGER USER`)
		b.copy.db.Exec(t, `UPDATE ledger.customer_account SET balance = balance `+by+` WHERE id = $1`, b.clients[0])
		b.copy.db.Exec(t, `ALTER TABLE ledger.customer_account ENABLE TRIGGER USER`)
	}
	wrong("+ 5")
	for range 4 {
		if err := e.Work(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	job := b.job("day_end")
	last := job["last_run"].(object)
	if b.businessDate() != "2026-12-24" || last["state"] != "failed" || !strings.Contains(fmt.Sprint(last["error"]), "client account") || job["may_run"] != false {
		t.Errorf("%s %v", b.businessDate(), job)
	}
	for range 2 { // one alert, not one for each look
		if err := b.app.tellFailures(ctx, b.in()); err != nil {
			t.Fatal(err)
		}
	}
	if n := b.copy.db.Count(t, `SELECT count(*) FROM access.alert_sent WHERE about LIKE 'job %'`); n != 1 {
		t.Errorf("%d alerts", n)
	}
	failed := ""
	for _, s := range b.read("/job-runs/" + last["id"].(string))["steps"].([]any) {
		for _, p := range s.(object)["parts"].([]any) {
			if p := p.(object); p["state"] == "failed" {
				failed = p["id"].(string)
			}
		}
	}
	b.does("/jobs/day_end/run", nil, "job_runs")
	wrong("- 5")
	b.does("/job-parts/"+failed+"/again", nil, "") // a second person agrees
	b.does("/job-parts/"+failed+"/again", nil, "part_not_failed")
	b.does("/job-parts/"+newID()+"/again", nil, "not_found")
	if err := e.Work(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if b.businessDate() != "2026-12-25" {
		t.Error("the day did not end")
	}
}

func TestWhenJobsRun(t *testing.T) {
	t.Parallel()
	s := signedIn(t, "2026-12-21")
	pool := s.in().Pool
	at := func(now string) {
		t.Helper()
		e := books{tester: s}.engine(now, jobs.Step{})
		s.app.jobs = e
		if err := e.Work(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	// 00:30 in Addis Ababa is 21:30 of the day before.
	at("2026-12-21T21:29:00Z")
	if got := s.businessDate(); got != "2026-12-21" {
		t.Errorf("too early: %s", got)
	}
	if s.job("clean_up")["last_run"].(object)["state"] != "done" {
		t.Error("the clean up did not run")
	}
	// Three nights without a server follow one after the other.
	for _, want := range []string{"2026-12-22", "2026-12-23", "2026-12-24", "2026-12-24"} {
		at("2026-12-23T22:00:00Z")
		if got := s.businessDate(); got != want {
			t.Errorf("%s, expected %s", got, want)
		}
	}
	if n := len(s.items("/jobs/day_end/runs?limit=2")); n != 2 {
		t.Errorf("%d runs", n)
	}
	list := s.read("/jobs/day_end/runs?limit=2")
	if rest := s.items("/jobs/day_end/runs?cursor=" + list["next"].(string)); len(rest) != 1 {
		t.Errorf("%d older runs", len(rest))
	}

	form := object{"runs_at": "02:00", "active": true, "version": 1}
	s.put("/jobs/day_end", with(form, object{"runs_at": "08:00"}), "night_only")
	s.put("/jobs/day_end", with(form, object{"active": false}), "day_end_stays")
	s.put("/jobs/day_end", form, "")
	s.put("/jobs/day_end", form, "changed_meanwhile")
	s.put("/jobs/nothing", form, "not_found")
	if got := s.job("day_end")["next_run"]; got != "2026-12-25T02:00:00+03:00" {
		t.Errorf("next run %v", got)
	}

	// By hand: after a second person, and in a live copy only when the day is over.
	s.does("/jobs/day_end/run", nil, "day_not_over")
	s.app.jobs.AnyDay = true
	s.waits("POST", "/jobs/clean_up/run", nil)
	s.does("/jobs/day_end/run", nil, "")
	at("2026-12-23T22:00:00Z")
	if got := s.businessDate(); got != "2026-12-25" {
		t.Errorf("by hand: %s", got)
	}
	s.moveBusinessDate("2026-12-31")
	s.app.jobs.AnyDay = true
	s.does("/jobs/day_end/run", nil, "too_far_ahead")

	// A copy that plays old weeks waits for a person, however late it is.
	e := books{tester: s}.engine("2027-01-05T12:00:00Z", jobs.Step{})
	e.ByHand = true
	s.app.jobs = e
	if err := e.Work(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if got := s.businessDate(); got != "2026-12-31" || s.job("day_end")["next_run"] != nil {
		t.Errorf("nights by hand: %s, next %v", got, s.job("day_end")["next_run"])
	}
}

// TestPaymentsBesideTheDayEnd measures how fast clients pay while the day
// ends. BINAS_LOAD=clients runs it.
func TestPaymentsBesideTheDayEnd(t *testing.T) {
	clients, _ := strconv.Atoi(os.Getenv("BINAS_LOAD"))
	if clients == 0 {
		t.Skip("set BINAS_LOAD")
	}
	b := openBooks(t, 8, clients, 0)
	pay := func(until func() bool) (n int, slowest time.Duration, rate int) {
		began := time.Now()
		var all, longest atomic.Int64
		finished := make(chan struct{})
		for w := range 8 {
			go func() {
				defer func() { finished <- struct{}{} }()
				for k := w; until(); k += 8 {
					one := time.Now()
					if err := b.pay(b.clients[k%clients], b.clients[(k*7+1)%clients], "0.01"); err != nil && !errors.Is(err, ledger.ErrNotEnough) {
						t.Error(err)
						return
					}
					all.Add(1)
					for took := int64(time.Since(one)); ; {
						old := longest.Load()
						if took <= old || longest.CompareAndSwap(old, took) {
							break
						}
					}
				}
			}()
		}
		for range 8 {
			<-finished
		}
		return int(all.Load()), time.Duration(longest.Load()), int(all.Load() * int64(time.Second) / int64(time.Since(began)))
	}
	end := time.Now().Add(10 * time.Second)
	n, slowest, rate := pay(func() bool { return time.Now().Before(end) })
	t.Logf("alone: %d payments, %d a second, slowest %s", n, rate, slowest)
	var over atomic.Bool
	began := time.Now()
	go func() {
		defer over.Store(true)
		if err := b.engine("2026-12-24T21:31:00Z", b.interest(func(int64, []uuid.UUID) error { return nil })).Work(ctx, b.in().Pool); err != nil {
			t.Error(err)
		}
	}()
	n, slowest, rate = pay(func() bool { return !over.Load() })
	t.Logf("beside the day end of %d accounts in %s: %d payments, %d a second, slowest %s", clients, time.Since(began), n, rate, slowest)
	if b.businessDate() != "2026-12-25" {
		t.Error("the day did not end")
	}
	b.booksFit()
}
