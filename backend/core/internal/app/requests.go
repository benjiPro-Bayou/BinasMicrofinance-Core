package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/requests"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
)

func (a *App) ListClientRequests(ctx context.Context, r coreapi.ListClientRequestsRequestObject) (coreapi.ListClientRequestsResponseObject, error) {
	q := current(ctx).Pool
	out, err := requests.List(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, requests.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListClientRequests200JSONResponse(out), nil
}

func (a *App) GetClientRequest(ctx context.Context, r coreapi.GetClientRequestRequestObject) (coreapi.GetClientRequestResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := requests.Get(ctx, i.Pool, keys, r.Id)
	if err == nil {
		out.Request.Waits, err = waitsFor(ctx, i.Pool, r.Id, requests.Record)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetClientRequest200JSONResponse(out), nil
}

func (a *App) StartLoanOfRequest(ctx context.Context, r coreapi.StartLoanOfRequestRequestObject) (coreapi.StartLoanOfRequestResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.requests.Loan(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StartLoanOfRequest200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AnswerClientRequest(ctx context.Context, r coreapi.AnswerClientRequestRequestObject) (coreapi.AnswerClientRequestResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.requests.Reply(ctx, tx, keys, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerClientRequest200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListClientPermissions(ctx context.Context, r coreapi.ListClientPermissionsRequestObject) (coreapi.ListClientPermissionsResponseObject, error) {
	q := current(ctx).Pool
	if _, err := clients.Place(ctx, q, r.Id); err != nil {
		return nil, err
	}
	list, err := clients.Permissions(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.ListClientPermissions200JSONResponse{Items: list}, nil
}
