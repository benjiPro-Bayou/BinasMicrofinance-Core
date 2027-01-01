package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/miniapps"
	"binascore.local/backend/gen/clientapi"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
)

func (a *App) ListMiniApps(ctx context.Context, _ coreapi.ListMiniAppsRequestObject) (coreapi.ListMiniAppsResponseObject, error) {
	q := current(ctx).Pool
	list, err := miniapps.List(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, x := range list {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, miniapps.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return coreapi.ListMiniApps200JSONResponse{Items: list}, nil
}

func (a *App) SaveMiniApp(ctx context.Context, r coreapi.SaveMiniAppRequestObject) (coreapi.SaveMiniAppResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return miniapps.Save(ctx, tx, c, r.Id, *r.Body, a.cfg.Environment == "live")
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveMiniApp200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) StopMiniApp(ctx context.Context, r coreapi.StopMiniAppRequestObject) (coreapi.StopMiniAppResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return miniapps.Stop(ctx, tx, c, r.Id, r.Body.Reason)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.StopMiniApp200JSONResponse{SavedJSONResponse: done}, nil
}

// miniAppDoor is how clients open the apps of other companies.
func (a *App) miniAppDoor(d *inside.Door) {
	type speaks struct {
		Language string `json:"language"`
	}
	mine(a, d, "POST /phones/mini-apps", func(ctx context.Context, i *program.Institution, client uuid.UUID, in speaks) (clientapi.MiniApps, error) {
		return miniapps.Shown(ctx, i.Pool, client, in.Language)
	})
	type opening struct {
		ID       uuid.UUID               `json:"id"`
		Language string                  `json:"language"`
		Shares   *[]clientapi.MiniAppAsk `json:"shares"`
	}
	share := func(ctx context.Context, tx pgx.Tx, _ *personal.Keys, c change.Record, in opening) error {
		if in.Shares == nil {
			return nil
		}
		return miniapps.Share(ctx, tx, c, in.ID, *in.Shares)
	}
	opens(d, "POST /phones/mini-apps/open", func(ctx context.Context, i *program.Institution, in own[opening]) (out clientapi.MiniAppOpened, err error) {
		client, _, err := a.devices.Client(ctx, i, in.Token)
		if err != nil {
			return out, err
		}
		if in.In.Shares != nil {
			if err := a.devices.Changes(ctx, i, in.Token, nil, miniapps.Shares, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) error {
				return share(ctx, tx, k, c, in.In)
			}); err != nil {
				return out, err
			}
		}
		return miniapps.Begin(reach.Without(ctx), i.Pool, client, in.In.ID, in.In.Language)
	})
	does(a, d, "POST /phones/mini-apps/shares", miniapps.Shares, nil, share)
}
