package app

import (
	"cmp"
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/reach"
)

// mostBranches: so many branches at most stand side by side.
const mostBranches = 200

func (a *App) GetBranchOverview(ctx context.Context, r coreapi.GetBranchOverviewRequestObject) (coreapi.GetBranchOverviewResponseObject, error) {
	q := current(ctx).Pool
	out := coreapi.BranchOverview{Items: []coreapi.BranchNumbers{}}
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return nil, err
	}
	currency, err := organisation.Currency(ctx, q, home.GroupCurrency)
	if err != nil {
		return nil, err
	}
	offices := reach.List(ctx)
	if r.Params.Below != nil || offices == nil {
		top, err := organisation.TopOffice(ctx, q)
		if err != nil {
			return nil, err
		}
		if r.Params.Below != nil {
			top = *r.Params.Below
		}
		below, err := organisation.OfficesBelow(ctx, q, top)
		if err != nil {
			return nil, err
		}
		offices = reach.Both(offices, below)
	}
	if offices, err = organisation.Branches(ctx, q, offices); err != nil {
		return nil, err
	}
	out.Currency, out.Offices = home.GroupCurrency, len(offices)
	names, err := organisation.OfficeNames(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	totals, err := clients.TotalsOf(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	controls, err := products.ControlAccounts(ctx, q)
	if err != nil {
		return nil, err
	}
	savings, err := ledger.HoldsAll(ctx, q, controls, offices, home.GroupCurrency)
	if err != nil {
		return nil, err
	}
	vault, err := ledger.Chosen(ctx, q, ledger.CashAtVault)
	if err != nil {
		return nil, err
	}
	tellers, err := ledger.Chosen(ctx, q, ledger.CashWithTellers)
	if err != nil {
		return nil, err
	}
	cash, err := ledger.HoldsAll(ctx, q, []uuid.UUID{vault, tellers}, offices, home.GroupCurrency)
	if err != nil {
		return nil, err
	}
	open, err := loans.OpenAt(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	lent, err := loans.StandAt(ctx, q, offices, home.GroupCurrency)
	if err != nil {
		return nil, err
	}
	queues, err := approvals.Queues(ctx, q, offices)
	if err != nil {
		return nil, err
	}
	text := func(d decimal.Decimal) string { return d.StringFixed(int32(currency.Decimals())) }
	var allSavings, allCash decimal.Decimal
	var allLent loans.Stand
	all := &out.Total
	for _, id := range offices {
		t, w := totals[id], queues[id]
		one := coreapi.BranchSums{Clients: t.Clients, Groups: t.Groups, Pending: t.Pending, Savings: text(savings[id]), Cash: text(cash[id].Neg()), Applications: open[id], Loans: lent[id].Sums(currency), Waiting: w.Requests, Oldest: w.Oldest}
		out.Items = append(out.Items, coreapi.BranchNumbers{Office: coreapi.Named{Id: id, Name: names[id]}, Numbers: one})
		allLent = allLent.With(lent[id])
		allSavings, allCash = allSavings.Add(savings[id]), allCash.Sub(cash[id])
		all.Clients, all.Groups, all.Pending = all.Clients+one.Clients, all.Groups+one.Groups, all.Pending+one.Pending
		all.Applications, all.Waiting = all.Applications+one.Applications, all.Waiting+one.Waiting
		if one.Oldest != nil && (all.Oldest == nil || one.Oldest.Before(*all.Oldest)) {
			all.Oldest = one.Oldest
		}
	}
	all.Savings, all.Cash, all.Loans = text(allSavings), text(allCash), allLent.Sums(currency)
	slices.SortFunc(out.Items, func(a, b coreapi.BranchNumbers) int {
		return cmp.Or(cmp.Compare(b.Numbers.Waiting, a.Numbers.Waiting), cmp.Compare(a.Office.Name, b.Office.Name))
	})
	out.Items = out.Items[:min(len(out.Items), mostBranches)]
	return coreapi.GetBranchOverview200JSONResponse(out), nil
}

func (a *App) ListOfficers(ctx context.Context, r coreapi.ListOfficersRequestObject) (coreapi.ListOfficersResponseObject, error) {
	q := current(ctx).Pool
	list, err := clients.Officers(ctx, q, r.Params.Office)
	if err != nil {
		return nil, err
	}
	open, err := loans.OpenWith(ctx, q, r.Params.Office)
	if err != nil {
		return nil, err
	}
	var lent map[uuid.UUID]loans.Stand
	home, err := organisation.Institution(ctx, q)
	if err != nil {
		return nil, err
	}
	currency, err := organisation.Currency(ctx, q, home.GroupCurrency)
	if err != nil {
		return nil, err
	}
	if lent, err = loans.StandWith(ctx, q, r.Params.Office, currency.Code()); err != nil {
		return nil, err
	}
	for n := range list {
		if list[n].Staff != nil {
			sums := lent[list[n].Staff.Id].Sums(currency)
			list[n].Applications, list[n].Loans = open[list[n].Staff.Id], &sums
		}
	}
	return coreapi.ListOfficers200JSONResponse{Items: list}, nil
}

func (a *App) ChangeOfficer(ctx context.Context, r coreapi.ChangeOfficerRequestObject) (coreapi.ChangeOfficerResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return 0, a.clients.AssignMany(ctx, tx, k, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ChangeOfficer200JSONResponse{SavedJSONResponse: s}, nil
}
