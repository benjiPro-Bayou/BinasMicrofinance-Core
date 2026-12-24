package app

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
)

func (a *App) ListReports(ctx context.Context, _ coreapi.ListReportsRequestObject) (coreapi.ListReportsResponseObject, error) {
	list, err := a.reports.List(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListReports200JSONResponse(list), nil
}

func (a *App) RunReport(ctx context.Context, r coreapi.RunReportRequestObject) (coreapi.RunReportResponseObject, error) {
	out, err := a.reports.Open(ctx, current(ctx), r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.RunReport200JSONResponse(out), nil
}

func (a *App) MakeReportFile(ctx context.Context, r coreapi.MakeReportFileRequestObject) (coreapi.MakeReportFileResponseObject, error) {
	out, err := a.reports.File(ctx, current(ctx), r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.MakeReportFile200JSONResponse(out), nil
}

func (a *App) TryReport(ctx context.Context, r coreapi.TryReportRequestObject) (coreapi.TryReportResponseObject, error) {
	out, err := a.reports.Try(ctx, current(ctx), *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryReport200JSONResponse(out), nil
}

func (a *App) ListReportDefinitions(ctx context.Context, _ coreapi.ListReportDefinitionsRequestObject) (coreapi.ListReportDefinitionsResponseObject, error) {
	list, err := a.reports.Definitions(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListReportDefinitions200JSONResponse(list), nil
}

func (a *App) GetReportDefinition(ctx context.Context, r coreapi.GetReportDefinitionRequestObject) (coreapi.GetReportDefinitionResponseObject, error) {
	found, err := a.reports.Definition(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetReportDefinition200JSONResponse(found), nil
}

func (a *App) SaveReportDefinition(ctx context.Context, r coreapi.SaveReportDefinitionRequestObject) (coreapi.SaveReportDefinitionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.reports.Save(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveReportDefinition200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListReportSources(ctx context.Context, _ coreapi.ListReportSourcesRequestObject) (coreapi.ListReportSourcesResponseObject, error) {
	list, err := a.reports.Sources(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.ListReportSources200JSONResponse(list), nil
}

func (a *App) ListReportRuns(ctx context.Context, r coreapi.ListReportRunsRequestObject) (coreapi.ListReportRunsResponseObject, error) {
	list, err := reports.Runs(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListReportRuns200JSONResponse(list), nil
}
