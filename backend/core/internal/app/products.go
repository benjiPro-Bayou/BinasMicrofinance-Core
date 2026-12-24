package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/reach"
)

// The four groups of settings have the same operations, so that each has its
// own right in the role matrix.

func (a *App) ListProductItems(ctx context.Context, r coreapi.ListProductItemsRequestObject) (coreapi.ListProductItemsResponseObject, error) {
	found, err := products.List(ctx, current(ctx).Pool, products.GroupProduct, r.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.ListProductItems200JSONResponse(found), nil
}

func (a *App) GetProductItem(ctx context.Context, r coreapi.GetProductItemRequestObject) (coreapi.GetProductItemResponseObject, error) {
	found, err := products.Read(ctx, current(ctx).Pool, products.GroupProduct, r.Kind, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetProductItem200JSONResponse(found), nil
}

func (a *App) TryProductItem(ctx context.Context, r coreapi.TryProductItemRequestObject) (coreapi.TryProductItemResponseObject, error) {
	found, err := products.Try(ctx, current(ctx).Pool, products.GroupProduct, r.Kind, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryProductItem200JSONResponse(found), nil
}

func (a *App) SaveProductItem(ctx context.Context, r coreapi.SaveProductItemRequestObject) (coreapi.SaveProductItemResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return products.Save(ctx, tx, c, products.GroupProduct, r.Kind, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveProductItem200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListPriceItems(ctx context.Context, r coreapi.ListPriceItemsRequestObject) (coreapi.ListPriceItemsResponseObject, error) {
	found, err := products.List(ctx, current(ctx).Pool, products.GroupPrice, r.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.ListPriceItems200JSONResponse(found), nil
}

func (a *App) GetPriceItem(ctx context.Context, r coreapi.GetPriceItemRequestObject) (coreapi.GetPriceItemResponseObject, error) {
	found, err := products.Read(ctx, current(ctx).Pool, products.GroupPrice, r.Kind, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetPriceItem200JSONResponse(found), nil
}

func (a *App) TryPriceItem(ctx context.Context, r coreapi.TryPriceItemRequestObject) (coreapi.TryPriceItemResponseObject, error) {
	found, err := products.Try(ctx, current(ctx).Pool, products.GroupPrice, r.Kind, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryPriceItem200JSONResponse(found), nil
}

func (a *App) SavePriceItem(ctx context.Context, r coreapi.SavePriceItemRequestObject) (coreapi.SavePriceItemResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return products.Save(ctx, tx, c, products.GroupPrice, r.Kind, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SavePriceItem200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListRiskItems(ctx context.Context, r coreapi.ListRiskItemsRequestObject) (coreapi.ListRiskItemsResponseObject, error) {
	found, err := products.List(ctx, current(ctx).Pool, products.GroupRisk, r.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.ListRiskItems200JSONResponse(found), nil
}

func (a *App) GetRiskItem(ctx context.Context, r coreapi.GetRiskItemRequestObject) (coreapi.GetRiskItemResponseObject, error) {
	found, err := products.Read(ctx, current(ctx).Pool, products.GroupRisk, r.Kind, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetRiskItem200JSONResponse(found), nil
}

func (a *App) TryRiskItem(ctx context.Context, r coreapi.TryRiskItemRequestObject) (coreapi.TryRiskItemResponseObject, error) {
	found, err := products.Try(ctx, current(ctx).Pool, products.GroupRisk, r.Kind, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryRiskItem200JSONResponse(found), nil
}

func (a *App) SaveRiskItem(ctx context.Context, r coreapi.SaveRiskItemRequestObject) (coreapi.SaveRiskItemResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return products.Save(ctx, tx, c, products.GroupRisk, r.Kind, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveRiskItem200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListFormItems(ctx context.Context, r coreapi.ListFormItemsRequestObject) (coreapi.ListFormItemsResponseObject, error) {
	found, err := products.List(ctx, current(ctx).Pool, products.GroupForm, r.Kind)
	if err != nil {
		return nil, err
	}
	return coreapi.ListFormItems200JSONResponse(found), nil
}

func (a *App) GetFormItem(ctx context.Context, r coreapi.GetFormItemRequestObject) (coreapi.GetFormItemResponseObject, error) {
	found, err := products.Read(ctx, current(ctx).Pool, products.GroupForm, r.Kind, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.GetFormItem200JSONResponse(found), nil
}

func (a *App) TryFormItem(ctx context.Context, r coreapi.TryFormItemRequestObject) (coreapi.TryFormItemResponseObject, error) {
	found, err := products.Try(ctx, current(ctx).Pool, products.GroupForm, r.Kind, *r.Body)
	if err != nil {
		return nil, err
	}
	return coreapi.TryFormItem200JSONResponse(found), nil
}

func (a *App) SaveFormItem(ctx context.Context, r coreapi.SaveFormItemRequestObject) (coreapi.SaveFormItemResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return products.Save(ctx, tx, c, products.GroupForm, r.Kind, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveFormItem200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListOfficeExtraFields(ctx context.Context, r coreapi.ListOfficeExtraFieldsRequestObject) (coreapi.ListOfficeExtraFieldsResponseObject, error) {
	if err := reach.Check(ctx, r.Id); err != nil {
		return nil, err
	}
	found, err := products.Extra(ctx, current(ctx).Pool, products.OfOffice, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.ListOfficeExtraFields200JSONResponse(found), nil
}

func (a *App) SaveOfficeExtraFields(ctx context.Context, r coreapi.SaveOfficeExtraFieldsRequestObject) (coreapi.SaveOfficeExtraFieldsResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		if err := reach.Check(ctx, r.Id); err != nil {
			return 0, err
		}
		if _, err := organisation.Office(ctx, tx, r.Id); err != nil {
			return 0, err
		}
		return products.SaveExtra(ctx, tx, c, products.OfOffice, r.Id, r.Id, r.Table, r.Row, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveOfficeExtraFields200JSONResponse{SavedJSONResponse: s}, nil
}

// employeeOffice says where an employee works, if the user may see them.
func (a *App) employeeOffice(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	keys, err := current(ctx).Keys(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	found, err := organisation.Employee(ctx, current(ctx).Pool, keys, id)
	if err != nil {
		return uuid.Nil, err
	}
	return found.Office.Id, reach.Check(ctx, found.Office.Id)
}

func (a *App) ListEmployeeExtraFields(ctx context.Context, r coreapi.ListEmployeeExtraFieldsRequestObject) (coreapi.ListEmployeeExtraFieldsResponseObject, error) {
	if _, err := a.employeeOffice(ctx, r.Id); err != nil {
		return nil, err
	}
	found, err := products.Extra(ctx, current(ctx).Pool, products.OfEmployee, r.Id)
	if err != nil {
		return nil, err
	}
	return coreapi.ListEmployeeExtraFields200JSONResponse(found), nil
}

func (a *App) SaveEmployeeExtraFields(ctx context.Context, r coreapi.SaveEmployeeExtraFieldsRequestObject) (coreapi.SaveEmployeeExtraFieldsResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		office, err := a.employeeOffice(ctx, r.Id)
		if err != nil {
			return 0, err
		}
		return products.SaveExtra(ctx, tx, c, products.OfEmployee, office, r.Id, r.Table, r.Row, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveEmployeeExtraFields200JSONResponse{SavedJSONResponse: s}, nil
}
