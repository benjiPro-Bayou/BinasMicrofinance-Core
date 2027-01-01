package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/collateral"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/surveys"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// waitsFor gives the first open request about a client of some kinds.
func waitsFor(ctx context.Context, q database.Querier, client uuid.UUID, records ...string) (*coreapi.Waits, error) {
	for _, record := range records {
		waits, err := approvals.Waiting(ctx, q, record, []uuid.UUID{client})
		if err != nil {
			return nil, err
		}
		if w, there := waits[client]; there {
			return &w, nil
		}
	}
	return nil, nil
}

func (a *App) ListCollateralTypes(ctx context.Context, _ coreapi.ListCollateralTypesRequestObject) (coreapi.ListCollateralTypesResponseObject, error) {
	out, err := collateral.Types(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCollateralTypes200JSONResponse(out), nil
}

func (a *App) ListClientCollateral(ctx context.Context, r coreapi.ListClientCollateralRequestObject) (coreapi.ListClientCollateralResponseObject, error) {
	i := current(ctx)
	out, err := collateral.List(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if out.Waits, err = waitsFor(ctx, i.Pool, r.Id, collateral.Record); err != nil {
		return nil, err
	}
	return coreapi.ListClientCollateral200JSONResponse(out), nil
}

func (a *App) SaveClientCollateral(ctx context.Context, r coreapi.SaveClientCollateralRequestObject) (coreapi.SaveClientCollateralResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		version, err := collateral.Save(ctx, tx, c, r.Id, r.Item, *r.Body)
		if err == nil && r.Body.Version > 0 {
			err = loans.SecurityStays(ctx, tx, r.Id, r.Item)
		}
		return version, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientCollateral200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListSurveys(ctx context.Context, _ coreapi.ListSurveysRequestObject) (coreapi.ListSurveysResponseObject, error) {
	out, err := surveys.All(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSurveys200JSONResponse(out), nil
}

func (a *App) ListClientSurveys(ctx context.Context, r coreapi.ListClientSurveysRequestObject) (coreapi.ListClientSurveysResponseObject, error) {
	i := current(ctx)
	out, err := surveys.List(ctx, i.Pool, r.Id, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	by := make([]*string, len(out.Items))
	for n := range out.Items {
		by[n] = &out.Items[n].By
	}
	if err := nameUser(ctx, i.Pool, by...); err != nil {
		return nil, err
	}
	for _, name := range by {
		byThemselves(name)
	}
	if out.Waits, err = waitsFor(ctx, i.Pool, r.Id, surveys.Record); err != nil {
		return nil, err
	}
	return coreapi.ListClientSurveys200JSONResponse(out), nil
}

func (a *App) GetClientSurvey(ctx context.Context, r coreapi.GetClientSurveyRequestObject) (coreapi.GetClientSurveyResponseObject, error) {
	i := current(ctx)
	out, err := surveys.Get(ctx, i.Pool, r.Id, r.Survey)
	if err != nil {
		return nil, err
	}
	if err := nameUser(ctx, i.Pool, &out.Survey.By); err != nil {
		return nil, err
	}
	byThemselves(&out.Survey.By)
	return coreapi.GetClientSurvey200JSONResponse(out), nil
}

func (a *App) TakeClientSurvey(ctx context.Context, r coreapi.TakeClientSurveyRequestObject) (coreapi.TakeClientSurveyResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return surveys.Take(ctx, tx, c, r.Id, r.Survey, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TakeClientSurvey200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) CrossOutClientSurvey(ctx context.Context, r coreapi.CrossOutClientSurveyRequestObject) (coreapi.CrossOutClientSurveyResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return surveys.CrossOut(ctx, tx, c, r.Id, r.Survey, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CrossOutClientSurvey200JSONResponse{SavedJSONResponse: s}, nil
}

// byThemselves names who answered without staff.
func byThemselves(name *string) {
	if *name == "" {
		*name = "The client, online"
	}
}
