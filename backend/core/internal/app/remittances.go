package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/remittances"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
)

func (a *App) ListRemittances(ctx context.Context, r coreapi.ListRemittancesRequestObject) (coreapi.ListRemittancesResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := remittances.List(ctx, i.Pool, keys, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, i.Pool, remittances.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListRemittances200JSONResponse(out), nil
}

// FindRemittance keeps in the trail who looked, also when there is none, so
// that trying many references is seen.
func (a *App) FindRemittance(ctx context.Context, r coreapi.FindRemittanceRequestObject) (coreapi.FindRemittanceResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	x, err := remittances.Find(ctx, i.Pool, keys, r.Body.Reference)
	if err != nil {
		return nil, err
	}
	l := audit.Line{Record: remittances.Record, Office: me.Office, New: map[string]any{"name": "A reference that does not exist"}}
	if x != nil {
		l.ID, l.New = x.Id, map[string]any{"name": x.Sender.Name, "reference": x.Reference}
		waits, err := approvals.Waiting(ctx, i.Pool, remittances.Record, []uuid.UUID{x.Id})
		if err != nil {
			return nil, err
		}
		if w, there := waits[x.Id]; there {
			x.Waits = &w
		}
	}
	if err := noted(ctx, i, "remittances.remittance.view", l); err != nil {
		return nil, err
	}
	return coreapi.FindRemittance200JSONResponse{Item: x}, nil
}

func (a *App) GetRemittance(ctx context.Context, r coreapi.GetRemittanceRequestObject) (coreapi.GetRemittanceResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, whole, err := remittances.Get(ctx, i.Pool, keys, r.Id)
	if err != nil {
		return nil, err
	}
	if whole {
		if err := noted(ctx, i, "remittances.remittance.view", audit.Line{Record: remittances.Record, ID: r.Id, Office: out.Office.Id, New: map[string]any{"name": out.Sender.Name, "whole reference": true}}); err != nil {
			return nil, err
		}
	}
	waits, err := approvals.Waiting(ctx, i.Pool, remittances.Record, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Waits = &w
	}
	return coreapi.GetRemittance200JSONResponse(out), nil
}

// moved runs a change that moves the cash of a remittance.
func moved(ctx context.Context, a *App, work func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.RemittanceDone, error)) (coreapi.RemittanceDone, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return coreapi.RemittanceDone{}, err
	}
	return changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.RemittanceDone, error) {
		return work(ctx, tx, keys, c)
	})
}

func (a *App) SendRemittance(ctx context.Context, r coreapi.SendRemittanceRequestObject) (coreapi.SendRemittanceResponseObject, error) {
	out, err := moved(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.RemittanceDone, error) {
		return remittances.Send(ctx, tx, k, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SendRemittance200JSONResponse(out), nil
}

func (a *App) PayRemittance(ctx context.Context, r coreapi.PayRemittanceRequestObject) (coreapi.PayRemittanceResponseObject, error) {
	out, err := moved(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (coreapi.RemittanceDone, error) {
		done, err := remittances.Pay(ctx, tx, k, c, r.Id, *r.Body)
		if err != nil {
			return done, err
		}
		return done, a.monitoring.Paid(ctx, tx, c, r.Id)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayRemittance200JSONResponse(out), nil
}

func (a *App) ReturnRemittance(ctx context.Context, r coreapi.ReturnRemittanceRequestObject) (coreapi.ReturnRemittanceResponseObject, error) {
	out, err := moved(ctx, a, func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record) (coreapi.RemittanceDone, error) {
		return remittances.Return(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReturnRemittance200JSONResponse(out), nil
}

func (a *App) CorrectRemittance(ctx context.Context, r coreapi.CorrectRemittanceRequestObject) (coreapi.CorrectRemittanceResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return remittances.Correct(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CorrectRemittance200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ReleaseRemittance(ctx context.Context, r coreapi.ReleaseRemittanceRequestObject) (coreapi.ReleaseRemittanceResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return remittances.Release(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReleaseRemittance200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetRemittanceRules(ctx context.Context, r coreapi.GetRemittanceRulesRequestObject) (coreapi.GetRemittanceRulesResponseObject, error) {
	i := current(ctx)
	out, err := remittances.Rules(ctx, i.Pool, r.Params.Amount)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, i.Pool, remittances.RuleRecord, []uuid.UUID{uuid.Nil})
	if err != nil {
		return nil, err
	}
	if w, there := waits[uuid.Nil]; there {
		out.Waits = &w
	}
	return coreapi.GetRemittanceRules200JSONResponse(out), nil
}

func (a *App) SaveRemittanceRules(ctx context.Context, r coreapi.SaveRemittanceRulesRequestObject) (coreapi.SaveRemittanceRulesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return remittances.SaveRules(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveRemittanceRules200JSONResponse{SavedJSONResponse: s}, nil
}
