package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/cash"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
)

func (a *App) GetMyDrawer(ctx context.Context, r coreapi.GetMyDrawerRequestObject) (coreapi.GetMyDrawerResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := cash.Mine(ctx, current(ctx).Pool, me.ID)
	if err != nil {
		return nil, err
	}
	return coreapi.GetMyDrawer200JSONResponse(out), nil
}

func (a *App) ListMyDrawerLines(ctx context.Context, r coreapi.ListMyDrawerLinesRequestObject) (coreapi.ListMyDrawerLinesResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := cash.MyLines(ctx, current(ctx).Pool, me.ID, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMyDrawerLines200JSONResponse(out), nil
}

func (a *App) ListMyCashMoves(ctx context.Context, r coreapi.ListMyCashMovesRequestObject) (coreapi.ListMyCashMovesResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := cash.MyMoves(ctx, current(ctx).Pool, me.ID, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	return coreapi.ListMyCashMoves200JSONResponse(out), nil
}

func (a *App) OpenMyDrawer(ctx context.Context, r coreapi.OpenMyDrawerRequestObject) (coreapi.OpenMyDrawerResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return cash.Open(ctx, tx, c, *r.Body) })
	if err != nil {
		return nil, err
	}
	return coreapi.OpenMyDrawer200JSONResponse(d), nil
}

func (a *App) AskVault(ctx context.Context, r coreapi.AskVaultRequestObject) (coreapi.AskVaultResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return cash.Ask(ctx, tx, c, *r.Body) })
	if err != nil {
		return nil, err
	}
	return coreapi.AskVault200JSONResponse(d), nil
}

func (a *App) ReturnToVault(ctx context.Context, r coreapi.ReturnToVaultRequestObject) (coreapi.ReturnToVaultResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return cash.Return(ctx, tx, c, *r.Body) })
	if err != nil {
		return nil, err
	}
	return coreapi.ReturnToVault200JSONResponse(d), nil
}

func (a *App) GiveToTeller(ctx context.Context, r coreapi.GiveToTellerRequestObject) (coreapi.GiveToTellerResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error { return cash.Pass(ctx, tx, c, *r.Body) })
	if err != nil {
		return nil, err
	}
	return coreapi.GiveToTeller200JSONResponse(d), nil
}

func (a *App) CloseMyDrawer(ctx context.Context, r coreapi.CloseMyDrawerRequestObject) (coreapi.CloseMyDrawerResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.CloseMine(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CloseMyDrawer200JSONResponse(d), nil
}

func (a *App) CountMyDrawer(ctx context.Context, r coreapi.CountMyDrawerRequestObject) (coreapi.CountMyDrawerResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.CashCounted, error) {
		return cash.Look(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CountMyDrawer200JSONResponse(out), nil
}

// AcceptCash is the yes of the second of two people. Cash moves with it, so it
// needs the secrets vault like every other movement of money (rule R33).
func (a *App) AcceptCash(ctx context.Context, r coreapi.AcceptCashRequestObject) (coreapi.AcceptCashResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		if err := current(ctx).Vault.MoneyAllowed(); err != nil {
			return err
		}
		return cash.Accept(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AcceptCash200JSONResponse(d), nil
}

func (a *App) RefuseCash(ctx context.Context, r coreapi.RefuseCashRequestObject) (coreapi.RefuseCashResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.Refuse(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RefuseCash200JSONResponse(d), nil
}

func (a *App) ListDrawers(ctx context.Context, r coreapi.ListDrawersRequestObject) (coreapi.ListDrawersResponseObject, error) {
	out, err := cash.Drawers(ctx, current(ctx).Pool, r.Id)
	if err == nil {
		err = drawersWait(ctx, out.Items)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListDrawers200JSONResponse(out), nil
}

func (a *App) GetDrawer(ctx context.Context, r coreapi.GetDrawerRequestObject) (coreapi.GetDrawerResponseObject, error) {
	out, err := cash.Drawer(ctx, current(ctx).Pool, r.Id)
	list := []coreapi.CashDrawer{out}
	if err == nil {
		err = drawersWait(ctx, list)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.GetDrawer200JSONResponse(list[0]), nil
}

func drawersWait(ctx context.Context, list []coreapi.CashDrawer) error {
	ids := make([]uuid.UUID, len(list))
	for n, d := range list {
		ids[n] = d.Id
	}
	waiting, err := approvals.Waiting(ctx, current(ctx).Pool, cash.DrawerRecord, ids)
	for n := range list {
		if w, there := waiting[list[n].Id]; there {
			list[n].Waits = &w
		}
	}
	return err
}

// ChooseCashier gives users of the offices where the right counts.
func (a *App) ChooseCashier(ctx context.Context, r coreapi.ChooseCashierRequestObject) (coreapi.ChooseCashierResponseObject, error) {
	most, active := 20, coreapi.UserStateActive
	found, err := access.Users(ctx, current(ctx).Pool, coreapi.ListUsersParams{Search: r.Params.Search, Below: &r.Id, State: &active, Limit: &most})
	if err != nil {
		return nil, err
	}
	out := coreapi.CashierChoices{Items: []coreapi.Named{}, More: found.Next != nil}
	for _, u := range found.Items {
		out.Items = append(out.Items, coreapi.Named{Id: u.Id, Name: u.Name})
	}
	return coreapi.ChooseCashier200JSONResponse(out), nil
}

func (a *App) SaveDrawer(ctx context.Context, r coreapi.SaveDrawerRequestObject) (coreapi.SaveDrawerResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return cash.SaveDrawer(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveDrawer200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveCashier(ctx context.Context, r coreapi.SaveCashierRequestObject) (coreapi.SaveCashierResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return cash.Assign(ctx, tx, c, r.Id, r.Cashier, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCashier200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) CloseDrawer(ctx context.Context, r coreapi.CloseDrawerRequestObject) (coreapi.CloseDrawerResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.CloseOther(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CloseDrawer200JSONResponse(d), nil
}

func (a *App) ListDrawerLines(ctx context.Context, r coreapi.ListDrawerLinesRequestObject) (coreapi.ListDrawerLinesResponseObject, error) {
	out, err := cash.DrawerLines(ctx, current(ctx).Pool, r.Id, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	return coreapi.ListDrawerLines200JSONResponse(out), nil
}

func (a *App) GetCashVault(ctx context.Context, r coreapi.GetCashVaultRequestObject) (coreapi.GetCashVaultResponseObject, error) {
	out, err := cash.Vault(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	if out.Waits, err = waitsFor(ctx, current(ctx).Pool, r.Id, cash.VaultRecord); err != nil {
		return nil, err
	}
	return coreapi.GetCashVault200JSONResponse(out), nil
}

func (a *App) GiveFromVault(ctx context.Context, r coreapi.GiveFromVaultRequestObject) (coreapi.GiveFromVaultResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.Give(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.GiveFromVault200JSONResponse(d), nil
}

func (a *App) MoveWithBank(ctx context.Context, r coreapi.MoveWithBankRequestObject) (coreapi.MoveWithBankResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.Bank(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MoveWithBank200JSONResponse(d), nil
}

func (a *App) CountVault(ctx context.Context, r coreapi.CountVaultRequestObject) (coreapi.CountVaultResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.CountVault(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CountVault200JSONResponse(d), nil
}

func (a *App) CloseOfficeDay(ctx context.Context, r coreapi.CloseOfficeDayRequestObject) (coreapi.CloseOfficeDayResponseObject, error) {
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return cash.CloseDay(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CloseOfficeDay200JSONResponse(d), nil
}

func (a *App) ListCashMoves(ctx context.Context, r coreapi.ListCashMovesRequestObject) (coreapi.ListCashMovesResponseObject, error) {
	out, err := cash.Moves(ctx, current(ctx).Pool, r.Id, r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCashMoves200JSONResponse(out), nil
}

func (a *App) GetCashBook(ctx context.Context, r coreapi.GetCashBookRequestObject) (coreapi.GetCashBookResponseObject, error) {
	out, err := cash.Book(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.GetCashBook200JSONResponse(out), nil
}

func (a *App) ListCashCounts(ctx context.Context, r coreapi.ListCashCountsRequestObject) (coreapi.ListCashCountsResponseObject, error) {
	out, err := cash.Counts(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListCashCounts200JSONResponse(out), nil
}
