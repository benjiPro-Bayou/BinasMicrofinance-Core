package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/provisions"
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

func (a *App) ListLedgerClosings(ctx context.Context, r coreapi.ListLedgerClosingsRequestObject) (coreapi.ListLedgerClosingsResponseObject, error) {
	found, err := ledger.Closings(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	var by []**string
	for n := range found.Items {
		by = append(by, &found.Items[n].By)
	}
	if err := namePeople(ctx, current(ctx).Pool, by); err != nil {
		return nil, err
	}
	return coreapi.ListLedgerClosings200JSONResponse(found), nil
}

// namePeople puts names in place of the keys of those who did something.
func namePeople(ctx context.Context, q database.Querier, list []**string) error {
	var ids []uuid.UUID
	for _, by := range list {
		if *by != nil && **by != ledger.BySystem {
			ids = append(ids, uuid.MustParse(**by))
		}
	}
	names, err := access.Names(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, by := range list {
		if *by != nil && **by != ledger.BySystem {
			name := names[uuid.MustParse(**by)]
			*by = &name
		}
	}
	return nil
}

func (a *App) ListLedgerYears(ctx context.Context, _ coreapi.ListLedgerYearsRequestObject) (coreapi.ListLedgerYearsResponseObject, error) {
	found, err := ledger.Years(ctx, current(ctx).Pool, provisions.YearNeeds)
	if err != nil {
		return nil, err
	}
	var by []**string
	for n := range found.Items {
		by = append(by, &found.Items[n].By)
	}
	if err := namePeople(ctx, current(ctx).Pool, by); err != nil {
		return nil, err
	}
	return coreapi.ListLedgerYears200JSONResponse(found), nil
}

func (a *App) CloseLedgerPeriod(ctx context.Context, r coreapi.CloseLedgerPeriodRequestObject) (coreapi.CloseLedgerPeriodResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerClosingDone, error) {
		offices, err := ledger.Close(ctx, tx, c, *r.Body)
		return coreapi.LedgerClosingDone{Offices: offices}, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CloseLedgerPeriod200JSONResponse(done), nil
}

func (a *App) OpenLedgerPeriod(ctx context.Context, r coreapi.OpenLedgerPeriodRequestObject) (coreapi.OpenLedgerPeriodResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerClosingDone, error) {
		offices, err := ledger.OpenAgain(ctx, tx, c, *r.Body)
		return coreapi.LedgerClosingDone{Offices: offices}, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenLedgerPeriod200JSONResponse(done), nil
}

func (a *App) EndLedgerYear(ctx context.Context, r coreapi.EndLedgerYearRequestObject) (coreapi.EndLedgerYearResponseObject, error) {
	done, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return ledger.EndYear(ctx, tx, c, *r.Body, provisions.YearNeeds)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndLedgerYear200JSONResponse(done), nil
}

func (a *App) AddSuspense(ctx context.Context, r coreapi.AddSuspenseRequestObject) (coreapi.AddSuspenseResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.SuspenseBooked, error) {
		return ledger.PutAside(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddSuspense200JSONResponse(done), nil
}

func (a *App) SaveSuspense(ctx context.Context, r coreapi.SaveSuspenseRequestObject) (coreapi.SaveSuspenseResponseObject, error) {
	done, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return ledger.SaveSuspense(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveSuspense200JSONResponse{SavedJSONResponse: done}, nil
}

func (a *App) SolveSuspense(ctx context.Context, r coreapi.SolveSuspenseRequestObject) (coreapi.SolveSuspenseResponseObject, error) {
	done, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.LedgerBooked, error) {
		return ledger.Solve(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SolveSuspense200JSONResponse(done), nil
}

func (a *App) GetTrialBalance(ctx context.Context, r coreapi.GetTrialBalanceRequestObject) (coreapi.GetTrialBalanceResponseObject, error) {
	found, err := ledger.TrialBalance(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetTrialBalance200JSONResponse(found), nil
}

func (a *App) GetLedgerStatement(ctx context.Context, r coreapi.GetLedgerStatementRequestObject) (coreapi.GetLedgerStatementResponseObject, error) {
	found, err := ledger.Statement(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLedgerStatement200JSONResponse(found), nil
}

func (a *App) ListLedgerResults(ctx context.Context, r coreapi.ListLedgerResultsRequestObject) (coreapi.ListLedgerResultsResponseObject, error) {
	found, err := ledger.Results(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLedgerResults200JSONResponse(found), nil
}

func (a *App) ListBetweenOffices(ctx context.Context, r coreapi.ListBetweenOfficesRequestObject) (coreapi.ListBetweenOfficesResponseObject, error) {
	found, err := ledger.Between(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListBetweenOffices200JSONResponse(found), nil
}

func (a *App) ListSuspense(ctx context.Context, r coreapi.ListSuspenseRequestObject) (coreapi.ListSuspenseResponseObject, error) {
	found, err := ledger.SuspenseItems(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListSuspense200JSONResponse(found), nil
}

func (a *App) GetSuspense(ctx context.Context, r coreapi.GetSuspenseRequestObject) (coreapi.GetSuspenseResponseObject, error) {
	found, err := ledger.ReadSuspense(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetSuspense200JSONResponse(found), nil
}
