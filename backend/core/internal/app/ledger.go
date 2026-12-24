package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

func (a *App) ListLedgerAccounts(ctx context.Context, r coreapi.ListLedgerAccountsRequestObject) (coreapi.ListLedgerAccountsResponseObject, error) {
	found, err := ledger.Accounts(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLedgerAccounts200JSONResponse{Items: found}, nil
}

func (a *App) GetLedgerAccount(ctx context.Context, r coreapi.GetLedgerAccountRequestObject) (coreapi.GetLedgerAccountResponseObject, error) {
	found, err := ledger.ReadAccount(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLedgerAccount200JSONResponse(found), nil
}

func (a *App) SaveLedgerAccount(ctx context.Context, r coreapi.SaveLedgerAccountRequestObject) (coreapi.SaveLedgerAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		version, err := ledger.SaveAccount(ctx, tx, c, r.Id, *r.Body)
		if err == nil && r.Body.Version > 0 {
			err = products.AccountFits(ctx, tx, r.Id)
		}
		return version, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLedgerAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DeleteLedgerAccount(ctx context.Context, r coreapi.DeleteLedgerAccountRequestObject) (coreapi.DeleteLedgerAccountResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return ledger.DeleteAccount(ctx, tx, c, r.Id, r.Body.Version)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DeleteLedgerAccount200JSONResponse(d), nil
}

func (a *App) ListLedgerLines(ctx context.Context, r coreapi.ListLedgerLinesRequestObject) (coreapi.ListLedgerLinesResponseObject, error) {
	found, err := ledger.Lines(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLedgerLines200JSONResponse(found), nil
}

func (a *App) ListLedgerActivities(ctx context.Context, r coreapi.ListLedgerActivitiesRequestObject) (coreapi.ListLedgerActivitiesResponseObject, error) {
	found, err := ledger.Activities(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLedgerActivities200JSONResponse{Items: found}, nil
}

func (a *App) SaveLedgerActivity(ctx context.Context, r coreapi.SaveLedgerActivityRequestObject) (coreapi.SaveLedgerActivityResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return ledger.SaveActivity(ctx, tx, c, r.Activity, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLedgerActivity200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListLedgerRules(ctx context.Context, r coreapi.ListLedgerRulesRequestObject) (coreapi.ListLedgerRulesResponseObject, error) {
	found, err := ledger.Rules(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLedgerRules200JSONResponse{Items: found}, nil
}

func (a *App) SaveLedgerRule(ctx context.Context, r coreapi.SaveLedgerRuleRequestObject) (coreapi.SaveLedgerRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return ledger.SaveRule(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLedgerRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) BookLedgerEntry(ctx context.Context, r coreapi.BookLedgerEntryRequestObject) (coreapi.BookLedgerEntryResponseObject, error) {
	b, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerBooked, error) {
		return ledger.Book(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BookLedgerEntry200JSONResponse(b), nil
}

func (a *App) ReverseLedgerEntry(ctx context.Context, r coreapi.ReverseLedgerEntryRequestObject) (coreapi.ReverseLedgerEntryResponseObject, error) {
	b, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerBooked, error) {
		return ledger.Reverse(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReverseLedgerEntry200JSONResponse(b), nil
}

func (a *App) BookOpeningBalances(ctx context.Context, r coreapi.BookOpeningBalancesRequestObject) (coreapi.BookOpeningBalancesResponseObject, error) {
	b, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerBooked, error) {
		return ledger.Open(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BookOpeningBalances200JSONResponse(b), nil
}

func (a *App) ListLedgerEntries(ctx context.Context, r coreapi.ListLedgerEntriesRequestObject) (coreapi.ListLedgerEntriesResponseObject, error) {
	found, err := ledger.List(ctx, current(ctx).Pool, r.Params)
	if err == nil {
		err = nameBookers(ctx, current(ctx).Pool, found.Items)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListLedgerEntries200JSONResponse(found), nil
}

func (a *App) GetLedgerEntry(ctx context.Context, r coreapi.GetLedgerEntryRequestObject) (coreapi.GetLedgerEntryResponseObject, error) {
	found, err := ledger.ReadEntry(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	list := []coreapi.LedgerEntry{found}
	if err := nameBookers(ctx, current(ctx).Pool, list); err != nil {
		return nil, err
	}
	return coreapi.GetLedgerEntry200JSONResponse(list[0]), nil
}

// nameBookers puts names in place of the keys of those who booked.
func nameBookers(ctx context.Context, q database.Querier, list []coreapi.LedgerEntry) error {
	var ids []uuid.UUID
	for _, e := range list {
		if e.By != ledger.BySystem {
			ids = append(ids, uuid.MustParse(e.By))
		}
	}
	names, err := access.Names(ctx, q, ids)
	if err != nil {
		return err
	}
	for n := range list {
		if e := &list[n]; e.By != ledger.BySystem {
			e.By = names[uuid.MustParse(e.By)]
		}
	}
	return nil
}
