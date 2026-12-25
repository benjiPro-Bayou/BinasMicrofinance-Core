package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/possible"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/reach"
)

func (a *App) ListPossibleDebts(ctx context.Context, r coreapi.ListPossibleDebtsRequestObject) (coreapi.ListPossibleDebtsResponseObject, error) {
	q := current(ctx).Pool
	out, err := possible.List(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, q, possible.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListPossibleDebts200JSONResponse(out), nil
}

func (a *App) GetPossibleDebt(ctx context.Context, r coreapi.GetPossibleDebtRequestObject) (coreapi.GetPossibleDebtResponseObject, error) {
	q := current(ctx).Pool
	out, err := possible.Get(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	if out.Debt.Waits, err = waitsFor(ctx, q, r.Id, possible.Record); err != nil {
		return nil, err
	}
	return coreapi.GetPossibleDebt200JSONResponse(out), nil
}

// SumPossibleDebts adds the parts of loans that are not paid out yet.
func (a *App) SumPossibleDebts(ctx context.Context, r coreapi.SumPossibleDebtsRequestObject) (coreapi.SumPossibleDebtsResponseObject, error) {
	q, p := current(ctx).Pool, r.Params
	c, err := organisation.Currency(ctx, q, p.Currency)
	if err != nil {
		return nil, err
	}
	offices := reach.List(ctx)
	if p.Below != nil {
		below, err := organisation.OfficesBelow(ctx, q, *p.Below)
		if err != nil {
			return nil, err
		}
		offices = reach.Both(offices, append([]uuid.UUID{}, below...))
	}
	read := func(on day.Date) (map[coreapi.PossibleDebtSumKind]possible.Sum, error) {
		list, err := possible.Sums(ctx, q, c.Code(), offices, on)
		if err != nil {
			return nil, err
		}
		out := map[coreapi.PossibleDebtSumKind]possible.Sum{}
		for _, s := range list {
			out[s.Kind] = s
		}
		parts := possible.Sum{Kind: coreapi.PossibleSumLoanParts}
		parts.Count, parts.Amount, err = loans.NotPaidOut(ctx, q, c.Code(), offices, on)
		out[parts.Kind] = parts
		return out, err
	}
	now, err := read(p.Until)
	if err != nil {
		return nil, err
	}
	var before map[coreapi.PossibleDebtSumKind]possible.Sum
	if p.CompareUntil != nil {
		if before, err = read(*p.CompareUntil); err != nil {
			return nil, err
		}
	}
	fixed := func(d decimal.Decimal) *string { s := d.StringFixed(int32(c.Decimals())); return &s }
	out := coreapi.PossibleDebtSums{Items: []coreapi.PossibleDebtSum{}}
	var total, old decimal.Decimal
	for _, kind := range []coreapi.PossibleDebtSumKind{coreapi.PossibleSumGuarantee, coreapi.PossibleSumLetter, coreapi.PossibleSumLine, coreapi.PossibleSumLoanParts} {
		s, was := now[kind], before[kind]
		total, old = total.Add(s.Amount), old.Add(was.Amount)
		x := coreapi.PossibleDebtSum{Kind: kind, Count: s.Count, Amount: *fixed(s.Amount)}
		if kind != coreapi.PossibleSumLoanParts {
			x.Security = fixed(s.Security)
		}
		if before != nil {
			x.Before = fixed(was.Amount)
		}
		out.Items = append(out.Items, x)
	}
	if out.Total = *fixed(total); before != nil {
		out.Before = fixed(old)
	}
	return coreapi.SumPossibleDebts200JSONResponse(out), nil
}

func (a *App) SavePossibleDebt(ctx context.Context, r coreapi.SavePossibleDebtRequestObject) (coreapi.SavePossibleDebtResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		version, err := possible.Save(ctx, tx, c, r.Id, *r.Body)
		if err != nil {
			return 0, err
		}
		return version, loans.CheckClient(ctx, tx, r.Body.ClientId, r.Body.Currency)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePossibleDebt200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) UsePossibleDebt(ctx context.Context, r coreapi.UsePossibleDebtRequestObject) (coreapi.UsePossibleDebtResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return possible.Use(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UsePossibleDebt200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndPossibleDebt(ctx context.Context, r coreapi.EndPossibleDebtRequestObject) (coreapi.EndPossibleDebtResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return possible.End(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndPossibleDebt200JSONResponse{SavedJSONResponse: s}, nil
}
