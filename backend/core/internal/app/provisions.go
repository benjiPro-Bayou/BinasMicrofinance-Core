package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/provisions"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// provisionSteps work provisions out in the day end of the last day of a
// month. On other days they have nothing to do.
func provisionSteps() []jobs.Step {
	return []jobs.Step{
		{Name: "provisions", Text: "Work out provisions for loans at the end of a month", Do: provisions.Take,
			Parts: func(ctx context.Context, tx pgx.Tx, date day.Date) ([]jobs.Part, error) {
				if ends, err := provisions.Ends(ctx, tx, date); err != nil || !ends {
					return nil, err
				}
				return officeParts(ctx, tx, date)
			},
			Next: func(ctx context.Context, tx pgx.Tx, _ day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return loans.Exposed(ctx, tx, p.About, after, limit)
			}},
		{Name: "provisions_sums", Text: "Add up the provisions of each office", Whole: provisions.Done},
	}
}

// provisionsAgain is a job that somebody starts for a month that is worked
// out already.
func provisionsAgain() jobs.Job {
	return jobs.Job{Name: jobs.Provisions, Text: "Work provisions out again", Steps: []jobs.Step{
		{Name: "loans", Text: "Work out each loan with the rules of today", Do: provisions.Redo,
			Next: func(ctx context.Context, tx pgx.Tx, _ day.Date, _ jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return provisions.Waiting(ctx, tx, after, limit)
			}},
		{Name: "sums", Text: "Add up the provisions of each office", Whole: provisions.Redone},
	}}
}

func (a *App) GetProvisionSetting(ctx context.Context, _ coreapi.GetProvisionSettingRequestObject) (coreapi.GetProvisionSettingResponseObject, error) {
	out, err := provisions.Setting(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetProvisionSetting200JSONResponse(out), nil
}

func (a *App) SaveProvisionSetting(ctx context.Context, r coreapi.SaveProvisionSettingRequestObject) (coreapi.SaveProvisionSettingResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return provisions.SaveSetting(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveProvisionSetting200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListProvisionMonths(ctx context.Context, r coreapi.ListProvisionMonthsRequestObject) (coreapi.ListProvisionMonthsResponseObject, error) {
	out, err := provisions.Months(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListProvisionMonths200JSONResponse(out), nil
}

func (a *App) GetProvisionMonth(ctx context.Context, r coreapi.GetProvisionMonthRequestObject) (coreapi.GetProvisionMonthResponseObject, error) {
	q := current(ctx).Pool
	out, err := provisions.Month(ctx, q, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	if out.Waits, err = waitsFor(ctx, q, r.Id, provisions.Record); err != nil {
		return nil, err
	}
	return coreapi.GetProvisionMonth200JSONResponse(out), nil
}

func (a *App) ListProvisionLoans(ctx context.Context, r coreapi.ListProvisionLoansRequestObject) (coreapi.ListProvisionLoansResponseObject, error) {
	out, err := provisions.Loans(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListProvisionLoans200JSONResponse(out), nil
}

func (a *App) WorkProvisionsOutAgain(ctx context.Context, r coreapi.WorkProvisionsOutAgainRequestObject) (coreapi.WorkProvisionsOutAgainResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		if err := provisions.Again(ctx, tx, c, r.Id, r.Body.Version); err != nil {
			return err
		}
		return a.jobs.Start(ctx, tx, c, jobs.Provisions)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.WorkProvisionsOutAgain200JSONResponse(d), nil
}

func (a *App) BookProvisions(ctx context.Context, r coreapi.BookProvisionsRequestObject) (coreapi.BookProvisionsResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return provisions.Book(ctx, tx, c, r.Id, r.Body.Version)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BookProvisions200JSONResponse(d), nil
}
