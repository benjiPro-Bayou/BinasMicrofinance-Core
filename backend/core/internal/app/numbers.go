package app

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/reach"
)

func (a *App) ListNumberFormats(ctx context.Context, r coreapi.ListNumberFormatsRequestObject) (coreapi.ListNumberFormatsResponseObject, error) {
	q := current(ctx).Pool
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	found, err := numbers.List(ctx, q, today)
	if err != nil {
		return nil, err
	}
	return coreapi.ListNumberFormats200JSONResponse(found), nil
}

func (a *App) GetNumberFormat(ctx context.Context, r coreapi.GetNumberFormatRequestObject) (coreapi.GetNumberFormatResponseObject, error) {
	q := current(ctx).Pool
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	found, err := numbers.Read(ctx, q, r.Kind, today)
	if err != nil {
		return nil, err
	}
	return coreapi.GetNumberFormat200JSONResponse(found), nil
}

func (a *App) SaveNumberFormat(ctx context.Context, r coreapi.SaveNumberFormatRequestObject) (coreapi.SaveNumberFormatResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return numbers.Save(ctx, tx, c, r.Kind, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveNumberFormat200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) TryNumber(ctx context.Context, r coreapi.TryNumberRequestObject) (coreapi.TryNumberResponseObject, error) {
	q := current(ctx).Pool
	today, err := organisation.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	found, err := numbers.Try(ctx, q, r.Kind, r.Params.Number, today)
	if err != nil {
		return nil, err
	}
	return coreapi.TryNumber200JSONResponse(found), nil
}

func (a *App) ListOfficeNumberCodes(ctx context.Context, r coreapi.ListOfficeNumberCodesRequestObject) (coreapi.ListOfficeNumberCodesResponseObject, error) {
	if err := reach.Check(ctx, r.Id); err != nil {
		return nil, err
	}
	codes, err := numbers.Codes(ctx, current(ctx).Pool, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.ListOfficeNumberCodes200JSONResponse{Codes: codes}, nil
}

func (a *App) AddOfficeNumberCode(ctx context.Context, r coreapi.AddOfficeNumberCodeRequestObject) (coreapi.AddOfficeNumberCodeResponseObject, error) {
	now, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (out coreapi.OfficeNumberCodes, err error) {
		if err = reach.Check(ctx, r.Id); err != nil {
			return out, err
		}
		if err = numbers.AddCode(ctx, tx, c, r.Id, r.Body.Code); err != nil {
			return out, err
		}
		out.Codes, err = numbers.Codes(ctx, tx, r.Id)
		return out, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddOfficeNumberCode200JSONResponse(now), nil
}
