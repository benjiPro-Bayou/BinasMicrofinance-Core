package app

import (
	"bytes"
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/approvals"
	"binascore.local/backend/core/internal/authority"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

func (a *App) CountAuthority(ctx context.Context, _ coreapi.CountAuthorityRequestObject) (coreapi.CountAuthorityResponseObject, error) {
	out, err := authority.Numbers(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.CountAuthority200JSONResponse(out), nil
}

// lookAtAuthority reminds people of reports, and tells them about ratios.
func (a *App) lookAtAuthority(ctx context.Context, i *program.Institution) error {
	keys, err := i.Keys(ctx)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error { return a.authority.Remind(ctx, tx, keys) })
}

// withWaits puts the request that waits beside each record of a list.
func withWaits[T any](ctx context.Context, record string, list []T, of func(*T) (uuid.UUID, **coreapi.Waits)) error {
	ids := make([]uuid.UUID, len(list))
	for n := range list {
		ids[n], _ = of(&list[n])
	}
	waits, err := approvals.Waiting(ctx, current(ctx).Pool, record, ids)
	for n := range list {
		if w, there := waits[ids[n]]; there {
			_, at := of(&list[n])
			*at = &w
		}
	}
	return err
}

func (a *App) ListRatios(ctx context.Context, _ coreapi.ListRatiosRequestObject) (coreapi.ListRatiosResponseObject, error) {
	out, err := authority.Ratios(ctx, current(ctx).Pool)
	if err == nil {
		err = withWaits(ctx, authority.RatioRecord, out.Items, func(x *coreapi.Ratio) (uuid.UUID, **coreapi.Waits) { return x.Id, &x.Waits })
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListRatios200JSONResponse(out), nil
}

func (a *App) GetRatiosNow(ctx context.Context, _ coreapi.GetRatiosNowRequestObject) (coreapi.GetRatiosNowResponseObject, error) {
	out, err := authority.RatiosNow(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetRatiosNow200JSONResponse(out), nil
}

func (a *App) ListRatioDays(ctx context.Context, r coreapi.ListRatioDaysRequestObject) (coreapi.ListRatioDaysResponseObject, error) {
	out, err := authority.RatioDays(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.ListRatioDays200JSONResponse(out), nil
}

func (a *App) ListAuthorityForms(ctx context.Context, _ coreapi.ListAuthorityFormsRequestObject) (coreapi.ListAuthorityFormsResponseObject, error) {
	out, err := authority.Forms(ctx, current(ctx).Pool)
	if err == nil {
		err = withWaits(ctx, authority.FormRecord, out.Items, func(x *coreapi.AuthorityForm) (uuid.UUID, **coreapi.Waits) { return x.Id, &x.Waits })
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListAuthorityForms200JSONResponse(out), nil
}

func (a *App) ListAuthorityReports(ctx context.Context, r coreapi.ListAuthorityReportsRequestObject) (coreapi.ListAuthorityReportsResponseObject, error) {
	out, err := authority.Reports(ctx, current(ctx).Pool, r.Params)
	if err == nil {
		err = withWaits(ctx, authority.ReportRecord, out.Items, reportWaits)
	}
	if err != nil {
		return nil, err
	}
	return coreapi.ListAuthorityReports200JSONResponse(out), nil
}

func reportWaits(x *coreapi.AuthorityReport) (uuid.UUID, **coreapi.Waits) { return x.Id, &x.Waits }

func (a *App) GetAuthorityReport(ctx context.Context, r coreapi.GetAuthorityReportRequestObject) (coreapi.GetAuthorityReportResponseObject, error) {
	out, err := a.authority.Report(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	one := []coreapi.AuthorityReport{out.Report}
	if err := withWaits(ctx, authority.ReportRecord, one, reportWaits); err != nil {
		return nil, err
	}
	out.Report = one[0]
	return coreapi.GetAuthorityReport200JSONResponse(out), nil
}

func (a *App) MakeAuthorityReport(ctx context.Context, r coreapi.MakeAuthorityReportRequestObject) (coreapi.MakeAuthorityReportResponseObject, error) {
	made, err := a.authority.Prepare(ctx, current(ctx), r.Id, *r.Body)
	if err != nil {
		return nil, err
	}
	s, err := sealedSave(ctx, a, func(ctx context.Context, tx pgx.Tx, k *personal.Keys, c change.Record) (int, error) {
		return authority.Keep(ctx, tx, k, c, r.Id, *r.Body, made)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.MakeAuthorityReport200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetAuthorityFile(ctx context.Context, r coreapi.GetAuthorityFileRequestObject) (coreapi.GetAuthorityFileResponseObject, error) {
	i := current(ctx)
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, err
	}
	_, content, about, err := authority.Kept(ctx, i.Pool, keys, r.Id, r.Number)
	if err != nil {
		return nil, err
	}
	if err := noted(ctx, i, "authority.report.file", about); err != nil {
		return nil, err
	}
	return coreapi.GetAuthorityFile200ApplicationoctetStreamResponse{Body: bytes.NewReader(content), ContentLength: int64(len(content))}, nil
}

func (a *App) SaveRatio(ctx context.Context, r coreapi.SaveRatioRequestObject) (coreapi.SaveRatioResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return authority.SaveRatio(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveRatio200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) SaveAuthorityForm(ctx context.Context, r coreapi.SaveAuthorityFormRequestObject) (coreapi.SaveAuthorityFormResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return authority.SaveForm(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveAuthorityForm200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ApproveAuthorityReport(ctx context.Context, r coreapi.ApproveAuthorityReportRequestObject) (coreapi.ApproveAuthorityReportResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return authority.Approve(ctx, tx, c, r.Id, r.Number, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ApproveAuthorityReport200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) KeepAuthorityReceipt(ctx context.Context, r coreapi.KeepAuthorityReceiptRequestObject) (coreapi.KeepAuthorityReceiptResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return authority.KeepReceipt(ctx, tx, c, r.Id, r.Number, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.KeepAuthorityReceipt200JSONResponse{SavedJSONResponse: s}, nil
}
