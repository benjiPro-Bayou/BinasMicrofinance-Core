package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/recovery"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

func (a *App) ListLateLoans(ctx context.Context, r coreapi.ListLateLoansRequestObject) (coreapi.ListLateLoansResponseObject, error) {
	q := current(ctx).Pool
	out, err := recovery.List(ctx, q, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Loan.Id
	}
	waits, err := approvals.Waiting(ctx, q, recovery.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[ids[n]]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListLateLoans200JSONResponse(out), nil
}

func (a *App) CountLateLoans(ctx context.Context, _ coreapi.CountLateLoansRequestObject) (coreapi.CountLateLoansResponseObject, error) {
	out, err := recovery.Numbers(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CountLateLoans200JSONResponse(out), nil
}

func (a *App) ListPromises(ctx context.Context, r coreapi.ListPromisesRequestObject) (coreapi.ListPromisesResponseObject, error) {
	out, err := recovery.Promises(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListPromises200JSONResponse(out), nil
}

func (a *App) ListLateLetters(ctx context.Context, r coreapi.ListLateLettersRequestObject) (coreapi.ListLateLettersResponseObject, error) {
	out, err := recovery.Letters(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListLateLetters200JSONResponse(out), nil
}

func (a *App) GetLateLoanRule(ctx context.Context, _ coreapi.GetLateLoanRuleRequestObject) (coreapi.GetLateLoanRuleResponseObject, error) {
	out, err := recovery.Rule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLateLoanRule200JSONResponse(out), nil
}

func (a *App) SaveLateLoanRule(ctx context.Context, r coreapi.SaveLateLoanRuleRequestObject) (coreapi.SaveLateLoanRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return recovery.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLateLoanRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLateLoan(ctx context.Context, r coreapi.GetLateLoanRequestObject) (coreapi.GetLateLoanResponseObject, error) {
	q := current(ctx).Pool
	out, err := recovery.Get(ctx, q, r.Id)
	if err != nil {
		return nil, err
	}
	waits, err := approvals.Waiting(ctx, q, recovery.Record, []uuid.UUID{r.Id})
	if err != nil {
		return nil, err
	}
	if w, there := waits[r.Id]; there {
		out.Late.Waits = &w
	}
	return coreapi.GetLateLoan200JSONResponse(out), nil
}

func (a *App) GetLateLoanFile(ctx context.Context, r coreapi.GetLateLoanFileRequestObject) (coreapi.GetLateLoanFileResponseObject, error) {
	i := current(ctx)
	has, err := recovery.HasFile(ctx, i.Pool, r.Id, r.File)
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
	return coreapi.GetLateLoanFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) AddContact(ctx context.Context, r coreapi.AddContactRequestObject) (coreapi.AddContactResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return recovery.Contact(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddContact200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLateLetterText(ctx context.Context, r coreapi.GetLateLetterTextRequestObject) (coreapi.GetLateLetterTextResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	today, err := organisation.BusinessDate(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	out, err := a.recovery.LetterText(ctx, i.Pool, keys, r.Id, r.Params, today)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLateLetterText200JSONResponse(out), nil
}

func (a *App) MakeLateLetter(ctx context.Context, r coreapi.MakeLateLetterRequestObject) (coreapi.MakeLateLetterResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return a.recovery.Letter(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MakeLateLetter200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) DecideLateLoan(ctx context.Context, r coreapi.DecideLateLoanRequestObject) (coreapi.DecideLateLoanResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return recovery.Decide(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.DecideLateLoan200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveCourtCase(ctx context.Context, r coreapi.SaveCourtCaseRequestObject) (coreapi.SaveCourtCaseResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return recovery.SaveCourt(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveCourtCase200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) TakeSecurity(ctx context.Context, r coreapi.TakeSecurityRequestObject) (coreapi.TakeSecurityResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return recovery.Take(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.TakeSecurity200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ReturnSecurity(ctx context.Context, r coreapi.ReturnSecurityRequestObject) (coreapi.ReturnSecurityResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return recovery.Return(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ReturnSecurity200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) PreviewSecuritySale(ctx context.Context, r coreapi.PreviewSecuritySaleRequestObject) (coreapi.PreviewSecuritySaleResponseObject, error) {
	out, err := recovery.PreviewSale(ctx, current(ctx).Pool, r.Id, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.PreviewSecuritySale200JSONResponse(out), nil
}

func (a *App) SellSecurity(ctx context.Context, r coreapi.SellSecurityRequestObject) (coreapi.SellSecurityResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.recovery.Sell(ctx, tx, c, r.Id, r.Item, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SellSecurity200JSONResponse{SavedJSONResponse: s}, nil
}
