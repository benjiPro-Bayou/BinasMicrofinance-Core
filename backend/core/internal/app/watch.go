package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// nameUser puts the name of a user in place of the key.
func nameUser(ctx context.Context, q database.Querier, texts ...*string) error {
	ids := []uuid.UUID{}
	for _, t := range texts {
		if id, err := uuid.Parse(*t); err == nil {
			ids = append(ids, id)
		}
	}
	names, err := access.Names(ctx, q, ids)
	for _, t := range texts {
		if id, wrong := uuid.Parse(*t); wrong == nil {
			*t = names[id]
		}
	}
	return err
}

func (a *App) ListWatchLists(ctx context.Context, _ coreapi.ListWatchListsRequestObject) (coreapi.ListWatchListsResponseObject, error) {
	q := current(ctx).Pool
	out, err := watch.Lists(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, l := range out.Items {
		ids[n] = l.Id
	}
	waits, err := approvals.Waiting(ctx, q, "watch.list", ids)
	if err != nil {
		return nil, err
	}
	for n, l := range out.Items {
		if w, there := waits[l.Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListWatchLists200JSONResponse(out), nil
}

func (a *App) SaveWatchList(ctx context.Context, r coreapi.SaveWatchListRequestObject) (coreapi.SaveWatchListResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return watch.SaveList(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveWatchList200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveWatchRules(ctx context.Context, r coreapi.SaveWatchRulesRequestObject) (coreapi.SaveWatchRulesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return watch.SaveRules(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveWatchRules200JSONResponse{SavedJSONResponse: s}, nil
}

// waitingLoads adds the name of who read a file, and the request to use it.
func waitingLoads(ctx context.Context, q database.Querier, list ...*coreapi.WatchLoad) error {
	ids, by := make([]uuid.UUID, len(list)), make([]*string, len(list))
	for n, l := range list {
		ids[n], by[n] = l.Id, &l.By
	}
	waits, err := approvals.Waiting(ctx, q, "watch.load", ids)
	if err != nil {
		return err
	}
	for _, l := range list {
		if w, there := waits[l.Id]; there {
			l.Waits = &w
		}
	}
	return nameUser(ctx, q, by...)
}

func (a *App) UploadWatchNames(ctx context.Context, r coreapi.UploadWatchNamesRequestObject) (coreapi.UploadWatchNamesResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	l, err := watch.Upload(ctx, current(ctx), me.Actor(), r.Id, r.Params.Name, r.Body)
	if err != nil {
		return nil, err
	}
	if err := waitingLoads(ctx, current(ctx).Pool, &l); err != nil {
		return nil, err
	}
	return coreapi.UploadWatchNames200JSONResponse(l), nil
}

func (a *App) ListWatchLoads(ctx context.Context, r coreapi.ListWatchLoadsRequestObject) (coreapi.ListWatchLoadsResponseObject, error) {
	out, err := watch.Loads(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	list := make([]*coreapi.WatchLoad, len(out.Items))
	for n := range out.Items {
		list[n] = &out.Items[n]
	}
	if err := waitingLoads(ctx, current(ctx).Pool, list...); err != nil {
		return nil, err
	}
	return coreapi.ListWatchLoads200JSONResponse(out), nil
}

func (a *App) GetWatchLoad(ctx context.Context, r coreapi.GetWatchLoadRequestObject) (coreapi.GetWatchLoadResponseObject, error) {
	out, err := watch.Load(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if err := waitingLoads(ctx, current(ctx).Pool, &out.Load); err != nil {
		return nil, err
	}
	return coreapi.GetWatchLoad200JSONResponse(out), nil
}

func (a *App) UseWatchLoad(ctx context.Context, r coreapi.UseWatchLoadRequestObject) (coreapi.UseWatchLoadResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return watch.Use(ctx, tx, c, r.Id) })
	if err != nil {
		return nil, err
	}
	return coreapi.UseWatchLoad200JSONResponse(d), nil
}

func (a *App) CheckWatchName(ctx context.Context, r coreapi.CheckWatchNameRequestObject) (coreapi.CheckWatchNameResponseObject, error) {
	out, err := watch.CheckName(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CheckWatchName200JSONResponse(out), nil
}

// nameClients says which client each name belongs to.
func nameClients(ctx context.Context, q database.Querier, list ...*coreapi.WatchHit) error {
	ids, hits := make([]uuid.UUID, len(list)), make([]uuid.UUID, len(list))
	for n, h := range list {
		ids[n], hits[n] = h.ClientId, h.Id
	}
	known, err := clients.Shorts(ctx, q, ids)
	if err != nil {
		return err
	}
	waits, err := approvals.Waiting(ctx, q, "watch.hit", hits)
	for _, h := range list {
		c, status := known[h.ClientId], string(known[h.ClientId].Status)
		h.Client, h.ClientNumber, h.ClientStatus = c.Name, &c.Number, &status
		if w, there := waits[h.Id]; there {
			h.Waits = &w
		}
	}
	return err
}

func (a *App) ListWatchHits(ctx context.Context, r coreapi.ListWatchHitsRequestObject) (coreapi.ListWatchHitsResponseObject, error) {
	out, err := watch.Hits(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	list := make([]*coreapi.WatchHit, len(out.Items))
	for n := range out.Items {
		list[n] = &out.Items[n]
	}
	if err := nameClients(ctx, current(ctx).Pool, list...); err != nil {
		return nil, err
	}
	return coreapi.ListWatchHits200JSONResponse(out), nil
}

func (a *App) GetWatchHit(ctx context.Context, r coreapi.GetWatchHitRequestObject) (coreapi.GetWatchHitResponseObject, error) {
	q := current(ctx).Pool
	out, err := watch.Hit(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	list := []*coreapi.WatchHit{&out.Hit}
	for n := range out.Others {
		list = append(list, &out.Others[n])
	}
	if err := nameClients(ctx, q, list...); err != nil {
		return nil, err
	}
	if out.DecidedBy != nil {
		if err := nameUser(ctx, q, out.DecidedBy); err != nil {
			return nil, err
		}
	}
	return coreapi.GetWatchHit200JSONResponse(out), nil
}

// DecideWatchHit keeps the decision and does with the client what follows.
func (a *App) DecideWatchHit(ctx context.Context, r coreapi.DecideWatchHitRequestObject) (coreapi.DecideWatchHitResponseObject, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return nil, err
	}
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		client, err := watch.Decided(ctx, tx, c, r.Id, *r.Body)
		if err != nil {
			return err
		}
		return clients.Settle(ctx, tx, keys, c, client)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecideWatchHit200JSONResponse(d), nil
}
