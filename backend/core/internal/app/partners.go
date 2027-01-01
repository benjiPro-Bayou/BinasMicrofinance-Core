package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
)

func (a *App) ListPartners(ctx context.Context, _ coreapi.ListPartnersRequestObject) (coreapi.ListPartnersResponseObject, error) {
	q := current(ctx).Pool
	list, err := partners.List(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, p := range list {
		ids[n] = p.Id
	}
	for _, name := range []string{partners.SettingsRecord, partners.Record} {
		waits, err := approvals.Waiting(ctx, q, name, ids)
		if err != nil {
			return nil, err
		}
		for n := range list {
			if w, there := waits[list[n].Id]; there {
				list[n].Waits = &w
			}
		}
	}
	return coreapi.ListPartners200JSONResponse{Items: list}, nil
}

func (a *App) GetPartner(ctx context.Context, r coreapi.GetPartnerRequestObject) (coreapi.GetPartnerResponseObject, error) {
	q := current(ctx).Pool
	out, err := partners.Full(ctx, q, r.Id, r.Params.Settings)
	if err != nil {
		return nil, err
	}
	if out.Partner.Waits, err = waitsFor(ctx, q, r.Id, partners.Record, partners.SettingsRecord); err != nil {
		return nil, err
	}
	return coreapi.GetPartner200JSONResponse(out), nil
}

func (a *App) SavePartner(ctx context.Context, r coreapi.SavePartnerRequestObject) (coreapi.SavePartnerResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return partners.Save(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePartner200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) SavePartnerSettings(ctx context.Context, r coreapi.SavePartnerSettingsRequestObject) (coreapi.SavePartnerSettingsResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return partners.SaveSettings(ctx, tx, c, r.Id, *r.Body, a.cfg.Environment == "live")
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePartnerSettings200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) ListBanks(ctx context.Context, _ coreapi.ListBanksRequestObject) (coreapi.ListBanksResponseObject, error) {
	q := current(ctx).Pool
	list, err := partners.Banks(ctx, q)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for n, b := range list {
		ids[n] = b.Id
	}
	waits, err := approvals.Waiting(ctx, q, partners.BankRecord, ids)
	if err != nil {
		return nil, err
	}
	for n := range list {
		if w, there := waits[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return coreapi.ListBanks200JSONResponse{Items: list}, nil
}

func (a *App) SaveBank(ctx context.Context, r coreapi.SaveBankRequestObject) (coreapi.SaveBankResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return partners.SaveBank(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveBank200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) GetPartnerChoices(ctx context.Context, _ coreapi.GetPartnerChoicesRequestObject) (coreapi.GetPartnerChoicesResponseObject, error) {
	out, err := partners.Choices(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetPartnerChoices200JSONResponse(out), nil
}

func (a *App) SavePartnerChoices(ctx context.Context, r coreapi.SavePartnerChoicesRequestObject) (coreapi.SavePartnerChoicesResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return partners.SaveChoices(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePartnerChoices200JSONResponse{SavedJSONResponse: done}, nil
}
