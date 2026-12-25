package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/accounts"
	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// officeParts lets every office with clients go through the night on its own.
func officeParts(ctx context.Context, tx pgx.Tx, _ day.Date) (list []jobs.Part, err error) {
	ids, err := organisation.OpenOffices(ctx, tx)
	if err != nil {
		return nil, err
	}
	names, err := organisation.OfficeNames(ctx, tx, ids)
	for _, id := range ids {
		list = append(list, jobs.Part{Name: names[id], About: id})
	}
	return list, err
}

// accountSteps are the steps of the day end that work on savings and
// deposits, by their names.
func accountSteps() map[string]jobs.Step {
	return map[string]jobs.Step{
		"stops": {Name: "stops", Text: "End blocks and holds whose time is over", Do: accounts.EndStops,
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, _ jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Ending(ctx, tx, date, after, limit)
			}},
		"charges": {Name: "charges", Text: "Take the charges of accounts", Parts: officeParts, Do: accounts.Charges, Failed: accounts.Lock,
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Charged(ctx, tx, date, p.About, after, limit)
			}},
		"interest": {Name: "interest", Text: "Calculate and book interest with tax", Parts: officeParts, Do: accounts.Interest, Failed: accounts.Lock,
			Next: func(ctx context.Context, tx pgx.Tx, _ day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Earning(ctx, tx, p.About, after, limit)
			}},
		"unused": {Name: "unused", Text: "Mark accounts that nobody uses", Do: accounts.Rest,
			Parts: func(ctx context.Context, tx pgx.Tx, date day.Date) (list []jobs.Part, err error) {
				watched, err := accounts.Watched(ctx, tx, date)
				for _, t := range watched {
					list = append(list, jobs.Part{Name: t.Name, About: t.Product})
				}
				return list, err
			},
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return accounts.Unused(ctx, tx, date, p.About, after, limit)
			}},
	}
}

func (a *App) ListAccounts(ctx context.Context, r coreapi.ListAccountsRequestObject) (coreapi.ListAccountsResponseObject, error) {
	out, err := accounts.List(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListAccounts200JSONResponse(out), nil
}

func (a *App) GetAccountForm(ctx context.Context, r coreapi.GetAccountFormRequestObject) (coreapi.GetAccountFormResponseObject, error) {
	out, err := accounts.Form(ctx, current(ctx).Pool, r.Params.Client, r.Params.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.GetAccountForm200JSONResponse(out), nil
}

func (a *App) GetAccount(ctx context.Context, r coreapi.GetAccountRequestObject) (coreapi.GetAccountResponseObject, error) {
	i := current(ctx)
	out, err := accounts.Get(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := waitsFor(ctx, i.Pool, r.Id, accounts.Record)
	if err != nil {
		return nil, err
	}
	if waits != nil {
		out.Waits = append(out.Waits, *waits)
	}
	return coreapi.GetAccount200JSONResponse(out), nil
}

func (a *App) ListAccountMovements(ctx context.Context, r coreapi.ListAccountMovementsRequestObject) (coreapi.ListAccountMovementsResponseObject, error) {
	out, err := accounts.Movements(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListAccountMovements200JSONResponse(out), nil
}

func (a *App) OpenAccount(ctx context.Context, r coreapi.OpenAccountRequestObject) (coreapi.OpenAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Open(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) BlockAccount(ctx context.Context, r coreapi.BlockAccountRequestObject) (coreapi.BlockAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Stop(ctx, tx, c, r.Id, r.Item, coreapi.StopClient, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BlockAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountBlock(ctx context.Context, r coreapi.EndAccountBlockRequestObject) (coreapi.EndAccountBlockResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndStop(ctx, tx, c, r.Id, r.Item, false, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) OrderAccountBlock(ctx context.Context, r coreapi.OrderAccountBlockRequestObject) (coreapi.OrderAccountBlockResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Stop(ctx, tx, c, r.Id, r.Item, coreapi.StopOrder, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OrderAccountBlock200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountOrder(ctx context.Context, r coreapi.EndAccountOrderRequestObject) (coreapi.EndAccountOrderResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndStop(ctx, tx, c, r.Id, r.Item, true, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountOrder200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AddAccountCharge(ctx context.Context, r coreapi.AddAccountChargeRequestObject) (coreapi.AddAccountChargeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.AddCharge(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddAccountCharge200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndAccountCharge(ctx context.Context, r coreapi.EndAccountChargeRequestObject) (coreapi.EndAccountChargeResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.EndCharge(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndAccountCharge200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveAccountPeople(ctx context.Context, r coreapi.SaveAccountPeopleRequestObject) (coreapi.SaveAccountPeopleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.People(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAccountPeople200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveAccountOverdraft(ctx context.Context, r coreapi.SaveAccountOverdraftRequestObject) (coreapi.SaveAccountOverdraftResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Overdraft(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAccountOverdraft200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AssignAccount(ctx context.Context, r coreapi.AssignAccountRequestObject) (coreapi.AssignAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Assign(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AssignAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ChangeAccountStatus(ctx context.Context, r coreapi.ChangeAccountStatusRequestObject) (coreapi.ChangeAccountStatusResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.accounts.Status(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeAccountStatus200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DepositMoney(ctx context.Context, r coreapi.DepositMoneyRequestObject) (coreapi.DepositMoneyResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Deposit(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DepositMoney200JSONResponse(out), nil
}

func (a *App) WithdrawMoney(ctx context.Context, r coreapi.WithdrawMoneyRequestObject) (coreapi.WithdrawMoneyResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Withdraw(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.WithdrawMoney200JSONResponse(out), nil
}

func (a *App) TransferMoney(ctx context.Context, r coreapi.TransferMoneyRequestObject) (coreapi.TransferMoneyResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Transfer(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TransferMoney200JSONResponse(out), nil
}

func (a *App) UndoAccountEntry(ctx context.Context, r coreapi.UndoAccountEntryRequestObject) (coreapi.UndoAccountEntryResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.AccountBooked, error) {
		return a.accounts.Undo(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UndoAccountEntry200JSONResponse(out), nil
}
