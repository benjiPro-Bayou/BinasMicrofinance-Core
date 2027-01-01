package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/aliases"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/authority"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/core/internal/devices"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/matching"
	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/paying"
	"binascore.local/backend/core/internal/payments"
	"binascore.local/backend/core/internal/phoneloans"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/core/internal/wallets"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/program"
)

// regularJobs is the order of the day end and what else runs every day. The
// order is part of the program: a wrong one would take wrong interest and
// penalties. The empty places are filled by the modules of the later stages.
func regularJobs(m *accounts.Module, s *shares.Module, l *loans.Module, p *phoneloans.Module) []jobs.Job {
	own := accountSteps(m)
	for _, x := range shareSteps(s) {
		own[x.Name] = x
	}
	for _, x := range append(loanSteps(l), provisionSteps()...) {
		own[x.Name] = x
	}
	return []jobs.Job{
		{Name: jobs.DayEnd, Text: "Day end", Steps: []jobs.Step{
			{Name: "cash", Text: "Check that all cash drawers are closed and counted", Whole: cash.EndDay},
			own["stops"],
			{Name: "partners", Text: "Take over the last payments of partners", Later: "Partners"},
			own["dividends"],
			own["dividends_out"],
			own["standing"],
			own["automatic"],
			advanceStep(p),
			own["charges"],
			own["late"],
			own["recovery"],
			own["portfolio"],
			own["missed"],
			own["interest"],
			own["interest_out"],
			own["deposits"],
			own["unused"],
			own["monthly"],
			own["provisions"],
			own["provisions_sums"],
			{Name: "savings_sums", Text: "Add up what came and went in savings and deposits", Whole: accounts.AddUpDay},
			{Name: "month", Text: "Revaluation of foreign currencies at the end of a month", Later: "Exchange of currencies"},
			{Name: "wallets", Text: "Compare the mobile wallets with the money that is held for them", Whole: wallets.EndDay},
			{Name: "statements", Text: "Match the statements of banks and partners with the books", Whole: matching.Night},
			{Name: "check", Text: "Check that the ledger is balanced and fits all accounts", Whole: checkLedger},
			{Name: "ratios", Text: "Keep the ratios that the authority limits", Whole: authority.KeepRatios},
			{Name: "date", Text: "Move to the next business date", Moves: true, Whole: organisation.NextBusinessDate},
		}},
		{Name: jobs.CleanUp, Text: "Make room and remove old records", Steps: []jobs.Step{
			{Name: "add", Text: "Make room for the next weeks", Whole: addParts},
			{Name: "remove", Text: "Remove what is older than it must be kept", Whole: removeParts},
			{Name: "imports", Text: "Remove the rows of old import files", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return imports.Forget(ctx, tx) }},
			{Name: "forms", Text: "Remove saved forms that nobody went on with", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return approvals.ForgetDrafts(ctx, tx) }},
			{Name: "phones", Text: "End what clients did not finish with a phone, and delete phones that nobody uses", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return devices.Forget(ctx, tx) }},
			{Name: "mini_apps", Text: "Remove old tickets of mini apps", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return miniapps.Forget(ctx, tx) }},
			{Name: "aliases", Text: "Remove old searches for aliases", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return aliases.Forget(ctx, tx) }},
			{Name: "paying", Text: "Remove what clients asked about payments and did not pay", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return paying.Forget(ctx, tx) }},
			{Name: "payments", Text: "Remove old sums of payments", Whole: forgetPayments},
			{Name: "watch", Text: "Remove files of watch lists that nobody used", Whole: func(ctx context.Context, tx pgx.Tx, _ change.Record) error { return watch.Forget(ctx, tx) }},
		}},
		provisionsAgain(),
	}
}

// checkLedger stops the day end when the books do not fit.
func checkLedger(ctx context.Context, tx pgx.Tx, _ change.Record) error {
	list, err := ledger.Check(ctx, tx)
	if err != nil {
		return err
	}
	sent, err := remittances.Check(ctx, tx)
	if err != nil {
		return err
	}
	going, err := payments.Check(ctx, tx)
	if err != nil {
		return err
	}
	if list = append(append(list, sent...), going...); len(list) == 0 {
		return nil
	}
	var texts []string
	for _, d := range list[:min(len(list), 5)] {
		texts = append(texts, fmt.Sprintf("%s %s: %s and %s", d.What, d.About, d.Left, d.Right))
	}
	return fmt.Errorf("the books do not fit in %d places: %s", len(list), strings.Join(texts, "; "))
}

func addParts(ctx context.Context, tx pgx.Tx, _ change.Record) error {
	_, err := tx.Exec(ctx, `SELECT platform.add_parts(120)`)
	return err
}

func removeParts(ctx context.Context, tx pgx.Tx, _ change.Record) error {
	_, err := tx.Exec(ctx, `SELECT platform.remove_old_parts()`)
	return err
}

// runJobs brings the jobs further every few seconds. It is apart, because a
// day end can take hours.
func (a *App) runJobs(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(3 * time.Second)
	defer every.Stop()
	e := a.jobs
	e.Log = a.log.With("institution", i.Code)
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		if err := e.Work(ctx, i.Pool); err != nil && ctx.Err() == nil {
			a.log.Error("the jobs did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
	}
}

// tellFailures sends an alert for each part of a job that waits for a person.
func (a *App) tellFailures(ctx context.Context, i *program.Institution) error {
	list, err := jobs.Failures(ctx, i.Pool)
	if err != nil {
		return err
	}
	for _, f := range list {
		if err := a.access.JobFailed(ctx, i, fmt.Sprintf("%s %d", f.Part, f.Repeated), time.Now()); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) ListJobs(ctx context.Context, _ coreapi.ListJobsRequestObject) (coreapi.ListJobsResponseObject, error) {
	list, err := a.jobs.List(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListJobs200JSONResponse(list), nil
}

func (a *App) SaveJob(ctx context.Context, r coreapi.SaveJobRequestObject) (coreapi.SaveJobResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.jobs.Save(ctx, tx, c, r.Job, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveJob200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) RunJob(ctx context.Context, r coreapi.RunJobRequestObject) (coreapi.RunJobResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return a.jobs.Start(ctx, tx, c, r.Job) })
	if err != nil {
		return nil, err
	}
	return coreapi.RunJob200JSONResponse(d), nil
}

func (a *App) ListJobRuns(ctx context.Context, r coreapi.ListJobRunsRequestObject) (coreapi.ListJobRunsResponseObject, error) {
	list, err := a.jobs.Runs(ctx, current(ctx).Pool, r.Job, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListJobRuns200JSONResponse(list), nil
}

func (a *App) GetJobRun(ctx context.Context, r coreapi.GetJobRunRequestObject) (coreapi.GetJobRunResponseObject, error) {
	found, err := a.jobs.Run(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetJobRun200JSONResponse(found), nil
}

func (a *App) RunJobPartAgain(ctx context.Context, r coreapi.RunJobPartAgainRequestObject) (coreapi.RunJobPartAgainResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return a.jobs.Again(ctx, tx, c, r.Id) })
	if err != nil {
		return nil, err
	}
	return coreapi.RunJobPartAgain200JSONResponse(d), nil
}
