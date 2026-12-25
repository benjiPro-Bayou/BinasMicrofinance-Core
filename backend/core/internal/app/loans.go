package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/loans"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

func (a *App) ListLoanApplications(ctx context.Context, r coreapi.ListLoanApplicationsRequestObject) (coreapi.ListLoanApplicationsResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := loans.List(ctx, i.Pool, keys, r.Params)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(out.Items))
	for n, x := range out.Items {
		ids[n] = x.Id
	}
	waits, err := approvals.Waiting(ctx, i.Pool, loans.Record, ids)
	if err != nil {
		return nil, err
	}
	for n := range out.Items {
		if w, there := waits[out.Items[n].Id]; there {
			out.Items[n].Waits = &w
		}
	}
	return coreapi.ListLoanApplications200JSONResponse(out), nil
}

func (a *App) GetLoanApplicationForm(ctx context.Context, _ coreapi.GetLoanApplicationFormRequestObject) (coreapi.GetLoanApplicationFormResponseObject, error) {
	out, err := loans.Form(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLoanApplicationForm200JSONResponse(out), nil
}

func (a *App) GetLoanApplicationSummary(ctx context.Context, r coreapi.GetLoanApplicationSummaryRequestObject) (coreapi.GetLoanApplicationSummaryResponseObject, error) {
	out, err := loans.Summary(ctx, current(ctx).Pool, r.Params.Below)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLoanApplicationSummary200JSONResponse(out), nil
}

func (a *App) CheckLoanApplication(ctx context.Context, r coreapi.CheckLoanApplicationRequestObject) (coreapi.CheckLoanApplicationResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := loans.Check(ctx, i.Pool, keys, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.CheckLoanApplication200JSONResponse(out), nil
}

func (a *App) GetLoanApplication(ctx context.Context, r coreapi.GetLoanApplicationRequestObject) (coreapi.GetLoanApplicationResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := loans.Get(ctx, i.Pool, keys, r.Id)
	if err != nil {
		return nil, err
	}
	by := make([]*string, len(out.Steps))
	for n := range out.Steps {
		by[n] = &out.Steps[n].By
	}
	if err := nameUser(ctx, i.Pool, by...); err != nil {
		return nil, err
	}
	if out.Application.Waits, err = waitsFor(ctx, i.Pool, r.Id, loans.Record); err != nil {
		return nil, err
	}
	return coreapi.GetLoanApplication200JSONResponse(out), nil
}

func (a *App) SaveLoanApplication(ctx context.Context, r coreapi.SaveLoanApplicationRequestObject) (coreapi.SaveLoanApplicationResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		if r.Body.Version == 0 {
			if err := a.limits.Opens(ctx, tx, r.Body.ClientId, r.Body.ProductId); err != nil {
				return 0, err
			}
		}
		return loans.Save(ctx, tx, k, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLoanApplication200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) MoveLoanApplication(ctx context.Context, r coreapi.MoveLoanApplicationRequestObject) (coreapi.MoveLoanApplicationResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return loans.Move(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MoveLoanApplication200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ApproveLoanApplication(ctx context.Context, r coreapi.ApproveLoanApplicationRequestObject) (coreapi.ApproveLoanApplicationResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return loans.Approve(ctx, tx, k, c, r.Id, *r.Body, false)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ApproveLoanApplication200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ApproveLoanInCommittee(ctx context.Context, r coreapi.ApproveLoanInCommitteeRequestObject) (coreapi.ApproveLoanInCommitteeResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return loans.Approve(ctx, tx, k, c, r.Id, *r.Body, true)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ApproveLoanInCommittee200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) EndLoanApplication(ctx context.Context, r coreapi.EndLoanApplicationRequestObject) (coreapi.EndLoanApplicationResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return loans.End(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.EndLoanApplication200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLoanFacts(ctx context.Context, r coreapi.GetLoanFactsRequestObject) (coreapi.GetLoanFactsResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	out, err := loans.Facts(ctx, i.Pool, keys, r.Id, r.Client, r.Params.Language)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLoanFacts200JSONResponse(out), nil
}

func (a *App) AnswerLoanFacts(ctx context.Context, r coreapi.AnswerLoanFactsRequestObject) (coreapi.AnswerLoanFactsResponseObject, error) {
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return loans.Answer(ctx, tx, k, c, r.Id, r.Client, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AnswerLoanFacts200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLoanApplicationFile(ctx context.Context, r coreapi.GetLoanApplicationFileRequestObject) (coreapi.GetLoanApplicationFileResponseObject, error) {
	i := current(ctx)
	has, err := loans.HasFile(ctx, i.Pool, r.Id, r.File)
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
	return coreapi.GetLoanApplicationFile200ApplicationoctetStreamResponse{Body: content, ContentLength: size}, nil
}

func (a *App) GetLoanRules(ctx context.Context, _ coreapi.GetLoanRulesRequestObject) (coreapi.GetLoanRulesResponseObject, error) {
	out, err := loans.Rules(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLoanRules200JSONResponse(out), nil
}

func (a *App) SaveLoanRules(ctx context.Context, r coreapi.SaveLoanRulesRequestObject) (coreapi.SaveLoanRulesResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return loans.SaveRules(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveLoanRules200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetLoanLimits(ctx context.Context, _ coreapi.GetLoanLimitsRequestObject) (coreapi.GetLoanLimitsResponseObject, error) {
	out, err := loans.Limits(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetLoanLimits200JSONResponse(out), nil
}

func (a *App) ListClientConnections(ctx context.Context, r coreapi.ListClientConnectionsRequestObject) (coreapi.ListClientConnectionsResponseObject, error) {
	i, keys, date, err := today(ctx)
	if err != nil {
		return nil, err
	}
	full, err := clients.Get(ctx, i.Pool, keys, date, r.Id)
	if err != nil {
		return nil, err
	}
	out, err := loans.Connections(ctx, i.Pool, r.Id, full.Details.Person != nil && full.Details.Person.EmployeeId != nil)
	if err != nil {
		return nil, err
	}
	if out.Waits, err = waitsFor(ctx, i.Pool, r.Id, loans.ConnectionRecord); err != nil {
		return nil, err
	}
	return coreapi.ListClientConnections200JSONResponse(out), nil
}

func (a *App) SaveClientConnection(ctx context.Context, r coreapi.SaveClientConnectionRequestObject) (coreapi.SaveClientConnectionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return loans.SaveConnection(ctx, tx, c, r.Id, r.Connection, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveClientConnection200JSONResponse{SavedJSONResponse: s}, nil
}
