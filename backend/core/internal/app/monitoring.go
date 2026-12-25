package app

import (
	"bytes"
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/monitoring"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
)

// looksEvery is the time between two looks at new payments.
var looksEvery = 20 * time.Second

// runMonitoring looks at new payments a few seconds after they were booked.
// It is apart, so that a payment never waits for it.
func (a *App) runMonitoring(ctx context.Context, i *program.Institution) {
	every := time.NewTicker(looksEvery)
	defer every.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-every.C:
		}
		if err := a.lookAtPayments(ctx, i, time.Now().Add(2*time.Minute)); err != nil && ctx.Err() == nil {
			a.log.Error("the rules did not look at new payments", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
		if err := a.lookAtAuthority(ctx, i); err != nil && ctx.Err() == nil {
			a.log.Error("nobody was reminded of reports for the authority", "alert", "work_failed", "institution", i.Code, "error", err.Error())
		}
	}
}

func (a *App) lookAtPayments(ctx context.Context, i *program.Institution, until time.Time) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	for more := true; more && err == nil && time.Now().Before(until); {
		err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) (err error) {
			more, err = a.monitoring.Look(ctx, tx)
			return err
		})
	}
	do := func(work func(context.Context, pgx.Tx, *personal.Keys) error) error {
		return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return work(ctx, tx, keys) })
	}
	return errors.Join(err, do(a.monitoring.Give), do(a.monitoring.Remind))
}

// forgetPayments removes sums of days that no rule looks at any more.
func forgetPayments(ctx context.Context, tx pgx.Tx, _ change.Record) error {
	for {
		if more, err := monitoring.Forget(ctx, tx); err != nil || !more {
			return err
		}
	}
}

func (a *App) CountMonitoring(ctx context.Context, _ coreapi.CountMonitoringRequestObject) (coreapi.CountMonitoringResponseObject, error) {
	out, err := monitoring.Numbers(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CountMonitoring200JSONResponse(out), nil
}

func (a *App) ListMonitoringPeople(ctx context.Context, r coreapi.ListMonitoringPeopleRequestObject) (coreapi.ListMonitoringPeopleResponseObject, error) {
	list, err := monitoring.People(ctx, current(ctx).Pool, r.Params.Office)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMonitoringPeople200JSONResponse{Items: list}, nil
}

func (a *App) ListMonitoringRules(ctx context.Context, _ coreapi.ListMonitoringRulesRequestObject) (coreapi.ListMonitoringRulesResponseObject, error) {
	out, err := monitoring.Rules(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMonitoringRules200JSONResponse(out), nil
}

func (a *App) SaveMonitoringRule(ctx context.Context, r coreapi.SaveMonitoringRuleRequestObject) (coreapi.SaveMonitoringRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return monitoring.SaveRule(ctx, tx, c, r.Rule, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMonitoringRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetMonitoringDays(ctx context.Context, _ coreapi.GetMonitoringDaysRequestObject) (coreapi.GetMonitoringDaysResponseObject, error) {
	out, err := monitoring.Days(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetMonitoringDays200JSONResponse(out), nil
}

func (a *App) SaveMonitoringDays(ctx context.Context, r coreapi.SaveMonitoringDaysRequestObject) (coreapi.SaveMonitoringDaysResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return monitoring.SaveDays(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMonitoringDays200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListAlerts(ctx context.Context, r coreapi.ListAlertsRequestObject) (coreapi.ListAlertsResponseObject, error) {
	q := current(ctx).Pool
	out, err := monitoring.Alerts(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, monitoring.AlertRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListAlerts200JSONResponse(out), nil
}

func (a *App) GetAlert(ctx context.Context, r coreapi.GetAlertRequestObject) (coreapi.GetAlertResponseObject, error) {
	q := current(ctx).Pool
	out, err := a.monitoring.Alert(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, q, monitoring.AlertRecord, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Alert.Waits = &w
	}
	return coreapi.GetAlert200JSONResponse(out), nil
}

func (a *App) PassAlert(ctx context.Context, r coreapi.PassAlertRequestObject) (coreapi.PassAlertResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.monitoring.PassAlert(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PassAlert200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DecideAlert(ctx context.Context, r coreapi.DecideAlertRequestObject) (coreapi.DecideAlertResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.monitoring.DecideAlert(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecideAlert200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListCases(ctx context.Context, r coreapi.ListCasesRequestObject) (coreapi.ListCasesResponseObject, error) {
	q := current(ctx).Pool
	out, err := monitoring.Cases(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, monitoring.CaseRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListCases200JSONResponse(out), nil
}

func (a *App) GetCase(ctx context.Context, r coreapi.GetCaseRequestObject) (coreapi.GetCaseResponseObject, error) {
	q := current(ctx).Pool
	out, err := a.monitoring.Case(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, q, monitoring.CaseRecord, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Case.Waits = &w
	}
	return coreapi.GetCase200JSONResponse(out), nil
}

func (a *App) GetCaseFile(ctx context.Context, r coreapi.GetCaseFileRequestObject) (coreapi.GetCaseFileResponseObject, error) {
	i := current(ctx)
	has, err := monitoring.HasFile(ctx, i.Pool, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, record.NotFound
	}
	content, size, err := a.files.Read(ctx, i, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetCaseFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) OpenCase(ctx context.Context, r coreapi.OpenCaseRequestObject) (coreapi.OpenCaseResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.monitoring.Open(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenCase200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AddCaseNote(ctx context.Context, r coreapi.AddCaseNoteRequestObject) (coreapi.AddCaseNoteResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.monitoring.AddNote(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddCaseNote200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) PassCase(ctx context.Context, r coreapi.PassCaseRequestObject) (coreapi.PassCaseResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.monitoring.PassCase(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PassCase200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DecideCase(ctx context.Context, r coreapi.DecideCaseRequestObject) (coreapi.DecideCaseResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.monitoring.DecideCase(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecideCase200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) KeepCaseReceipt(ctx context.Context, r coreapi.KeepCaseReceiptRequestObject) (coreapi.KeepCaseReceiptResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.monitoring.KeepReceipt(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.KeepCaseReceipt200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListHeldPayments(ctx context.Context, r coreapi.ListHeldPaymentsRequestObject) (coreapi.ListHeldPaymentsResponseObject, error) {
	q := current(ctx).Pool
	out, err := a.monitoring.Held(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, monitoring.HeldRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListHeldPayments200JSONResponse(out), nil
}

func (a *App) DecideHeldPayment(ctx context.Context, r coreapi.DecideHeldPaymentRequestObject) (coreapi.DecideHeldPaymentResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.monitoring.DecideHeld(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecideHeldPayment200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListLargeCash(ctx context.Context, r coreapi.ListLargeCashRequestObject) (coreapi.ListLargeCashResponseObject, error) {
	q := current(ctx).Pool
	out, err := monitoring.Larges(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, monitoring.LargeRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListLargeCash200JSONResponse(out), nil
}

func (a *App) GetLargeCash(ctx context.Context, r coreapi.GetLargeCashRequestObject) (coreapi.GetLargeCashResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := a.monitoring.Large(ctx, i.Pool, keys, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, i.Pool, monitoring.LargeRecord, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Large.Waits = &w
	}
	return coreapi.GetLargeCash200JSONResponse(out), nil
}

func (a *App) SaveLargeFacts(ctx context.Context, r coreapi.SaveLargeFactsRequestObject) (coreapi.SaveLargeFactsResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return monitoring.SaveFacts(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLargeFacts200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) KeepLargeReceipt(ctx context.Context, r coreapi.KeepLargeReceiptRequestObject) (coreapi.KeepLargeReceiptResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return monitoring.KeepLargeReceipt(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.KeepLargeReceipt200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLargeFile(ctx context.Context, r coreapi.GetLargeFileRequestObject) (coreapi.GetLargeFileResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	content, about, err := monitoring.LargeFile(ctx, i.Pool, keys, r.Id, r.Number)
	if err != nil {
		return nil, err
	}
	if err := noted(ctx, i, "monitoring.large.file", about); err != nil {
		return nil, err
	}
	return coreapi.GetLargeFile200TextcsvResponse{Body: bytes.NewReader(content), ContentLength: int64(len(content))}, nil
}
