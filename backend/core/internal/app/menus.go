package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/forms"
	"binascore.local/backend/core/internal/menus"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
)

func (a *App) ListMyMenus(ctx context.Context, _ coreapi.ListMyMenusRequestObject) (coreapi.ListMyMenusResponseObject, error) {
	out, err := menus.Mine(ctx, current(ctx), a.access)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMyMenus200JSONResponse(out), nil
}

func (a *App) ListMenus(ctx context.Context, _ coreapi.ListMenusRequestObject) (coreapi.ListMenusResponseObject, error) {
	q := current(ctx).Pool
	list, err := menus.List(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, m := range list {
		ids[n] = menus.ID(m.Menu)
	}
	waits, err := approvals.Waiting(ctx, q, menus.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if w, there := waits[ids[n]]; there {
			list[n].Waits = &w
		}
	}
	return coreapi.ListMenus200JSONResponse{Items: list}, nil
}

func (a *App) GetMenu(ctx context.Context, r coreapi.GetMenuRequestObject) (coreapi.GetMenuResponseObject, error) {
	q := current(ctx).Pool
	out, err := menus.Full(ctx, q, r.Menu, r.Params.Number)
	if err != nil {
		return nil, err
	}
	if out.Menu.Waits, err = waitsFor(ctx, q, menus.ID(r.Menu), menus.Record); err != nil {
		return nil, err
	}
	return coreapi.GetMenu200JSONResponse(out), nil
}

func (a *App) SaveMenu(ctx context.Context, r coreapi.SaveMenuRequestObject) (coreapi.SaveMenuResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return menus.Save(ctx, tx, c, r.Menu, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMenu200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) PreviewMenu(ctx context.Context, r coreapi.PreviewMenuRequestObject) (coreapi.PreviewMenuResponseObject, error) {
	out, err := menus.Preview(ctx, current(ctx).Pool, r.Menu, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.PreviewMenu200JSONResponse(out), nil
}

func (a *App) ListMenuForms(ctx context.Context, _ coreapi.ListMenuFormsRequestObject) (coreapi.ListMenuFormsResponseObject, error) {
	q := current(ctx).Pool
	list, err := forms.List(ctx, q)
	if err != nil {
		return nil, err
	}
	used, err := menus.Using(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, f := range list {
		ids[n] = f.Id
	}
	waits, err := approvals.Waiting(ctx, q, forms.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if u := used[list[n].Id]; u != nil {
			list[n].Used = u
		}
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return coreapi.ListMenuForms200JSONResponse{Items: list}, nil
}

func (a *App) GetMenuForm(ctx context.Context, r coreapi.GetMenuFormRequestObject) (coreapi.GetMenuFormResponseObject, error) {
	q := current(ctx).Pool
	out, err := forms.Get(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	used, err := menus.Using(ctx, q)
	if err != nil {
		return nil, err
	}
	if u := used[out.Id]; u != nil {
		out.Used = u
	}
	if out.Waits, err = waitsFor(ctx, q, r.Id, forms.Record); err != nil {
		return nil, err
	}
	return coreapi.GetMenuForm200JSONResponse(out), nil
}

func (a *App) SaveMenuForm(ctx context.Context, r coreapi.SaveMenuFormRequestObject) (coreapi.SaveMenuFormResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return forms.Save(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMenuForm200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) TryMenuForm(ctx context.Context, r coreapi.TryMenuFormRequestObject) (coreapi.TryMenuFormResponseObject, error) {
	out, err := forms.Try(ctx, current(ctx).Pool, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryMenuForm200JSONResponse(out), nil
}
