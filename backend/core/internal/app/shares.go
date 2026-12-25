package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/shares"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
)

// shareSteps are the steps of the day end that pay dividends.
func shareSteps(m *shares.Module) []jobs.Step {
	return []jobs.Step{
		{Name: "dividends", Text: "Work out the dividends that were declared", Whole: m.Work},
		{Name: "dividends_out", Text: "Pay the dividends", Do: m.PayOut,
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, _ jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return shares.Payable(ctx, tx, date, after, limit)
			}},
	}
}

func (a *App) ListShareAccounts(ctx context.Context, r coreapi.ListShareAccountsRequestObject) (coreapi.ListShareAccountsResponseObject, error) {
	out, err := shares.List(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListShareAccounts200JSONResponse(out), nil
}

func (a *App) GetShareForm(ctx context.Context, r coreapi.GetShareFormRequestObject) (coreapi.GetShareFormResponseObject, error) {
	out, err := shares.Form(ctx, current(ctx).Pool, r.Params.Client)
	if err != nil {
		return nil, err
	}
	return coreapi.GetShareForm200JSONResponse(out), nil
}

func (a *App) GetShareAccount(ctx context.Context, r coreapi.GetShareAccountRequestObject) (coreapi.GetShareAccountResponseObject, error) {
	out, err := shares.Get(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := waitsFor(ctx, current(ctx).Pool, r.Id, shares.Record)
	if err != nil {
		return nil, err
	}
	if waits != nil {
		out.Waits = append(out.Waits, *waits)
	}
	return coreapi.GetShareAccount200JSONResponse(out), nil
}

func (a *App) ListShareMovements(ctx context.Context, r coreapi.ListShareMovementsRequestObject) (coreapi.ListShareMovementsResponseObject, error) {
	out, err := shares.Movements(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListShareMovements200JSONResponse(out), nil
}

func (a *App) ListDividends(ctx context.Context, r coreapi.ListDividendsRequestObject) (coreapi.ListDividendsResponseObject, error) {
	out, err := shares.Dividends(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListDividends200JSONResponse(out), nil
}

func (a *App) GetDividendFigures(ctx context.Context, r coreapi.GetDividendFiguresRequestObject) (coreapi.GetDividendFiguresResponseObject, error) {
	out, err := shares.Figures(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetDividendFigures200JSONResponse(out), nil
}

func (a *App) GetDividend(ctx context.Context, r coreapi.GetDividendRequestObject) (coreapi.GetDividendResponseObject, error) {
	out, err := shares.GetDividend(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if out.Waits, err = waitsFor(ctx, current(ctx).Pool, r.Id, shares.DividendRecord); err != nil {
		return nil, err
	}
	return coreapi.GetDividend200JSONResponse(out), nil
}

func (a *App) ListDividendPayouts(ctx context.Context, r coreapi.ListDividendPayoutsRequestObject) (coreapi.ListDividendPayoutsResponseObject, error) {
	out, err := shares.Payouts(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListDividendPayouts200JSONResponse(out), nil
}

func (a *App) OpenShareAccount(ctx context.Context, r coreapi.OpenShareAccountRequestObject) (coreapi.OpenShareAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		if err := a.limits.Opens(ctx, tx, r.Body.ClientId, r.Body.ProductId); err != nil {
			return 0, err
		}
		return a.shares.Open(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.OpenShareAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveShareAccount(ctx context.Context, r coreapi.SaveShareAccountRequestObject) (coreapi.SaveShareAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.shares.SetMoney(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveShareAccount200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DeclareDividend(ctx context.Context, r coreapi.DeclareDividendRequestObject) (coreapi.DeclareDividendResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.shares.Declare(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DeclareDividend200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndDividend(ctx context.Context, r coreapi.EndDividendRequestObject) (coreapi.EndDividendResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.shares.End(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndDividend200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) BuyShares(ctx context.Context, r coreapi.BuySharesRequestObject) (coreapi.BuySharesResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.ShareBooked, error) {
		return a.shares.Buy(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BuyShares200JSONResponse(out), nil
}

func (a *App) SellShares(ctx context.Context, r coreapi.SellSharesRequestObject) (coreapi.SellSharesResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.ShareBooked, error) {
		return a.shares.Sell(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SellShares200JSONResponse(out), nil
}

func (a *App) UndoShareMovement(ctx context.Context, r coreapi.UndoShareMovementRequestObject) (coreapi.UndoShareMovementResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.ShareBooked, error) {
		return a.shares.Undo(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UndoShareMovement200JSONResponse(out), nil
}
