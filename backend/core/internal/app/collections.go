package app

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/collections"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
)

func (a *App) ListCollectionSheets(ctx context.Context, r coreapi.ListCollectionSheetsRequestObject) (coreapi.ListCollectionSheetsResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := collections.List(ctx, current(ctx).Pool, me.ID, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCollectionSheets200JSONResponse(out), nil
}

func (a *App) StartCollectionSheet(ctx context.Context, r coreapi.StartCollectionSheetRequestObject) (coreapi.StartCollectionSheetResponseObject, error) {
	out, err := collections.Start(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.StartCollectionSheet200JSONResponse(out), nil
}

func (a *App) GetCollectionSheet(ctx context.Context, r coreapi.GetCollectionSheetRequestObject) (coreapi.GetCollectionSheetResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := collections.Get(ctx, current(ctx).Pool, me.ID, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetCollectionSheet200JSONResponse(out), nil
}

func (a *App) SaveCollectionSheet(ctx context.Context, r coreapi.SaveCollectionSheetRequestObject) (coreapi.SaveCollectionSheetResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return collections.Save(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCollectionSheet200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndCollectionSheet(ctx context.Context, r coreapi.EndCollectionSheetRequestObject) (coreapi.EndCollectionSheetResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.collections.End(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndCollectionSheet200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ReturnCollectionSheet(ctx context.Context, r coreapi.ReturnCollectionSheetRequestObject) (coreapi.ReturnCollectionSheetResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.collections.Return(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReturnCollectionSheet200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ReceiveCollectionSheet(ctx context.Context, r coreapi.ReceiveCollectionSheetRequestObject) (coreapi.ReceiveCollectionSheetResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.collections.Receive(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReceiveCollectionSheet200JSONResponse{SavedJSONResponse: s}, nil
}
