package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/jobs"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// loanSteps are the steps of the day end that work on loans.
func loanSteps(m *loans.Module) []jobs.Step {
	return []jobs.Step{
		{Name: "automatic", Text: "Take loan payments from accounts", Parts: officeParts, Do: m.TakeDue,
			Next: func(ctx context.Context, tx pgx.Tx, _ day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return loans.Taking(ctx, tx, p.About, after, limit)
			}},
		{Name: "late", Text: "Count interest and late days of loans and add penalties", Parts: officeParts, Do: loans.EndDay,
			Next: func(ctx context.Context, tx pgx.Tx, date day.Date, p jobs.Part, after uuid.UUID, limit int) ([]uuid.UUID, error) {
				return loans.Running(ctx, tx, date, p.About, after, limit)
			}},
	}
}

func (a *App) GetLoanPayout(ctx context.Context, r coreapi.GetLoanPayoutRequestObject) (coreapi.GetLoanPayoutResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := loans.Payout(ctx, i.Pool, keys, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLoanPayout200JSONResponse(out), nil
}

func (a *App) PayOutLoans(ctx context.Context, r coreapi.PayOutLoansRequestObject) (coreapi.PayOutLoansResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.loans.PayOut(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayOutLoans200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListLoans(ctx context.Context, r coreapi.ListLoansRequestObject) (coreapi.ListLoansResponseObject, error) {
	out, err := loans.Loans(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLoans200JSONResponse(out), nil
}

func (a *App) GetLoan(ctx context.Context, r coreapi.GetLoanRequestObject) (coreapi.GetLoanResponseObject, error) {
	i := current(ctx)
	out, err := loans.Loan(ctx, i.Pool, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := waitsFor(ctx, i.Pool, r.Id, loans.AccountRecord)
	if err != nil {
		return nil, err
	}
	if waits != nil {
		out.Waits = append(out.Waits, *waits)
	}
	return coreapi.GetLoan200JSONResponse(out), nil
}

func (a *App) ListLoanMovements(ctx context.Context, r coreapi.ListLoanMovementsRequestObject) (coreapi.ListLoanMovementsResponseObject, error) {
	out, err := loans.LoanMovements(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLoanMovements200JSONResponse(out), nil
}

func (a *App) GetLoanFile(ctx context.Context, r coreapi.GetLoanFileRequestObject) (coreapi.GetLoanFileResponseObject, error) {
	i := current(ctx)
	has, err := loans.LoanHasFile(ctx, i.Pool, r.Id, r.File)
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
	return coreapi.GetLoanFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) PayLoanPart(ctx context.Context, r coreapi.PayLoanPartRequestObject) (coreapi.PayLoanPartResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.PayPart(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayLoanPart200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) CancelLoan(ctx context.Context, r coreapi.CancelLoanRequestObject) (coreapi.CancelLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.Cancel(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CancelLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) PreviewLoanPayment(ctx context.Context, r coreapi.PreviewLoanPaymentRequestObject) (coreapi.PreviewLoanPaymentResponseObject, error) {
	out, err := loans.Payment(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.PreviewLoanPayment200JSONResponse(out), nil
}

func (a *App) PayLoan(ctx context.Context, r coreapi.PayLoanRequestObject) (coreapi.PayLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.Pay(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) RelieveLoan(ctx context.Context, r coreapi.RelieveLoanRequestObject) (coreapi.RelieveLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.Relieve(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RelieveLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) RefundLoan(ctx context.Context, r coreapi.RefundLoanRequestObject) (coreapi.RefundLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.Refund(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.RefundLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) UndoLoanMovement(ctx context.Context, r coreapi.UndoLoanMovementRequestObject) (coreapi.UndoLoanMovementResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.Undo(ctx, tx, c, r.Id, r.Movement, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.UndoLoanMovement200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveLoanPaying(ctx context.Context, r coreapi.SaveLoanPayingRequestObject) (coreapi.SaveLoanPayingResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.loans.Paying(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLoanPaying200JSONResponse{SavedJSONResponse: s}, nil
}
