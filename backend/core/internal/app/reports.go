package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/reports"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/program"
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

// runReports makes reports by time and in the background. It is apart, because
// one report can take two minutes.
func (a *App) runReports(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(3 * time.Second)
	defer every.Stop()
	var forgot time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		err := a.reports.Work(ctx, i, time.Now().Add(time.Minute))
		if err == nil && time.Since(forgot) > time.Hour {
			err, forgot = a.reports.Forget(ctx, i), time.Now()
		}
		if err != nil && ctx.Err() == nil {
			a.log.Error("the reports by time did not go on", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
	}
}

func (a *App) AskKeptReport(ctx context.Context, r coreapi.AskKeptReportRequestObject) (coreapi.AskKeptReportResponseObject, error) {
	out, err := a.reports.AskKept(ctx, current(ctx), r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.AskKeptReport200JSONResponse(out), nil
}

func (a *App) AskLargeReport(ctx context.Context, r coreapi.AskLargeReportRequestObject) (coreapi.AskLargeReportResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return a.reports.AskLarge(ctx, tx, current(ctx), c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AskLargeReport200JSONResponse(d), nil
}

func (a *App) ListKeptReports(ctx context.Context, r coreapi.ListKeptReportsRequestObject) (coreapi.ListKeptReportsResponseObject, error) {
	list, err := a.reports.Kept(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListKeptReports200JSONResponse(list), nil
}

func (a *App) OpenKeptReport(ctx context.Context, r coreapi.OpenKeptReportRequestObject) (coreapi.OpenKeptReportResponseObject, error) {
	out, err := a.reports.OpenKept(ctx, current(ctx), r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.OpenKeptReport200JSONResponse(out), nil
}

func (a *App) TakeKeptReport(ctx context.Context, r coreapi.TakeKeptReportRequestObject) (coreapi.TakeKeptReportResponseObject, error) {
	content, size, err := a.reports.TakeKept(ctx, current(ctx), r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.TakeKeptReport200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) ListReportSchedules(ctx context.Context, r coreapi.ListReportSchedulesRequestObject) (coreapi.ListReportSchedulesResponseObject, error) {
	list, err := a.reports.Schedules(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListReportSchedules200JSONResponse(list), nil
}

func (a *App) GetReportSchedule(ctx context.Context, r coreapi.GetReportScheduleRequestObject) (coreapi.GetReportScheduleResponseObject, error) {
	found, err := a.reports.Schedule(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetReportSchedule200JSONResponse(found), nil
}

func (a *App) SaveReportSchedule(ctx context.Context, r coreapi.SaveReportScheduleRequestObject) (coreapi.SaveReportScheduleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.reports.SaveSchedule(ctx, tx, current(ctx), c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveReportSchedule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListReportsSent(ctx context.Context, r coreapi.ListReportsSentRequestObject) (coreapi.ListReportsSentResponseObject, error) {
	list, err := a.reports.Sent(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListReportsSent200JSONResponse(list), nil
}
