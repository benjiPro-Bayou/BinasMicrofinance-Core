package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/deaths"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

func (a *App) ListDeaths(ctx context.Context, r coreapi.ListDeathsRequestObject) (coreapi.ListDeathsResponseObject, error) {
	out, err := deaths.List(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListDeaths200JSONResponse(out), nil
}

func (a *App) GetDeath(ctx context.Context, r coreapi.GetDeathRequestObject) (coreapi.GetDeathResponseObject, error) {
	q := current(ctx).Pool
	out, err := a.deaths.Get(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, q, deaths.Record, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Waits = &w
	}
	return coreapi.GetDeath200JSONResponse(out), nil
}

func (a *App) GetDeathFile(ctx context.Context, r coreapi.GetDeathFileRequestObject) (coreapi.GetDeathFileResponseObject, error) {
	i := current(ctx)
	has, err := deaths.HasFile(ctx, i.Pool, r.Id, r.File)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, record.NotFound
	}
	content, size, err := a.files.Read(ctx, i, r.File)
	if err != nil {
		return nil, err
	}
	return coreapi.GetDeathFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) RecordDeath(ctx context.Context, r coreapi.RecordDeathRequestObject) (coreapi.RecordDeathResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.deaths.Write(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RecordDeath200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) WithdrawDeath(ctx context.Context, r coreapi.WithdrawDeathRequestObject) (coreapi.WithdrawDeathResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.deaths.Withdraw(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.WithdrawDeath200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndDeath(ctx context.Context, r coreapi.EndDeathRequestObject) (coreapi.EndDeathResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.deaths.End(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndDeath200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DecideDeathLoan(ctx context.Context, r coreapi.DecideDeathLoanRequestObject) (coreapi.DecideDeathLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.deaths.Decide(ctx, tx, c, r.Id, r.Loan, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecideDeathLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) AnswerDeathClaim(ctx context.Context, r coreapi.AnswerDeathClaimRequestObject) (coreapi.AnswerDeathClaimResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.deaths.Answer(ctx, tx, c, r.Id, r.Loan, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerDeathClaim200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) PayDeathLoan(ctx context.Context, r coreapi.PayDeathLoanRequestObject) (coreapi.PayDeathLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.deaths.PayLoan(ctx, tx, c, r.Id, r.Loan, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayDeathLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) PayDeathFamily(ctx context.Context, r coreapi.PayDeathFamilyRequestObject) (coreapi.PayDeathFamilyResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.deaths.PayFamily(ctx, tx, c, r.Id, r.Account, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayDeathFamily200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) KeepDeathAccount(ctx context.Context, r coreapi.KeepDeathAccountRequestObject) (coreapi.KeepDeathAccountResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.deaths.Keep(ctx, tx, c, r.Id, r.Account, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.KeepDeathAccount200JSONResponse{SavedJSONResponse: s}, nil
}
