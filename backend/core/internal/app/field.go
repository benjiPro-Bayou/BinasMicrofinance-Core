package app

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/access"
	"binascore.local/backend/core/internal/field"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/record"
)

// fieldToken is the header with the session of the field app.
const fieldToken = "Field-Token"

type fieldKey struct{}

func fromField(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), fieldKey{}, true)))
	})
}

// inField says what the field app may do. The right of the person counts as
// well. Settings, users, the books and all cash of the branch stay inside.
func inField(d action.Definition) bool {
	switch d.Name.Module() {
	case "field", "files", "approvals":
		return true
	case "access":
		return d.Kind == action.Own || d.Kind == action.Guest
	case "clients", "groups", "loans", "accounts", "shares", "collateral", "surveys", "recovery":
		return d.Kind != action.Money
	case "organisation", "products", "collections", "reports", "limits":
		return d.Kind == action.View
	}
	return slices.Contains([]action.Name{"products.calculator.view"}, d.Name)
}

func (a *App) GetFieldChallenge(ctx context.Context, _ coreapi.GetFieldChallengeRequestObject) (coreapi.GetFieldChallengeResponseObject, error) {
	out, err := field.Challenge(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.GetFieldChallenge200JSONResponse(out), nil
}

func (a *App) EnterField(ctx context.Context, r coreapi.EnterFieldRequestObject) (coreapi.EnterFieldResponseObject, error) {
	v := visitOf(ctx)
	opened, err := a.field.Enter(ctx, current(ctx), v.Visitor, *r.Body)
	if err != nil {
		return nil, err
	}
	v.keep(opened)
	return coreapi.EnterField200JSONResponse(isDone), nil
}

func (a *App) GetFieldOwn(ctx context.Context, _ coreapi.GetFieldOwnRequestObject) (coreapi.GetFieldOwnResponseObject, error) {
	out, err := field.Own(ctx, current(ctx))
	if err != nil {
		return nil, err
	}
	return coreapi.GetFieldOwn200JSONResponse(out), nil
}

func (a *App) AddFieldPhone(ctx context.Context, r coreapi.AddFieldPhoneRequestObject) (coreapi.AddFieldPhoneResponseObject, error) {
	in := current(ctx)
	k, err := in.Keys(ctx)
	if err != nil {
		return nil, err
	}
	d, err := act(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) error {
		return field.Add(ctx, tx, k, c, in.Code, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.AddFieldPhone200JSONResponse(d), nil
}

func (a *App) ListOwnFieldCollections(ctx context.Context, r coreapi.ListOwnFieldCollectionsRequestObject) (coreapi.ListOwnFieldCollectionsResponseObject, error) {
	me, err := access.Asks(ctx)
	if err != nil {
		return nil, err
	}
	out, err := field.Collections(ctx, current(ctx).Pool, &me.ID, coreapi.ListFieldCollectionsParams{Cursor: r.Params.Cursor, Limit: r.Params.Limit})
	if err != nil {
		return nil, err
	}
	return coreapi.ListOwnFieldCollections200JSONResponse(out), nil
}

func (a *App) ListFieldPhones(ctx context.Context, r coreapi.ListFieldPhonesRequestObject) (coreapi.ListFieldPhonesResponseObject, error) {
	out, err := field.Phones(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListFieldPhones200JSONResponse(out), nil
}

func (a *App) ApproveFieldPhone(ctx context.Context, r coreapi.ApproveFieldPhoneRequestObject) (coreapi.ApproveFieldPhoneResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return field.Approve(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.ApproveFieldPhone200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) BlockFieldPhone(ctx context.Context, r coreapi.BlockFieldPhoneRequestObject) (coreapi.BlockFieldPhoneResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return field.Block(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.BlockFieldPhone200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) GetFieldRule(ctx context.Context, _ coreapi.GetFieldRuleRequestObject) (coreapi.GetFieldRuleResponseObject, error) {
	out, err := field.Rule(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.GetFieldRule200JSONResponse(out), nil
}

func (a *App) SaveFieldRule(ctx context.Context, r coreapi.SaveFieldRuleRequestObject) (coreapi.SaveFieldRuleResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return field.SaveRule(ctx, tx, c, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveFieldRule200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListFieldCash(ctx context.Context, _ coreapi.ListFieldCashRequestObject) (coreapi.ListFieldCashResponseObject, error) {
	out, err := field.Cash(ctx, current(ctx).Pool)
	if err != nil {
		return nil, err
	}
	return coreapi.ListFieldCash200JSONResponse(out), nil
}

func (a *App) ListFieldCollections(ctx context.Context, r coreapi.ListFieldCollectionsRequestObject) (coreapi.ListFieldCollectionsResponseObject, error) {
	out, err := field.Collections(ctx, current(ctx).Pool, nil, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListFieldCollections200JSONResponse(out), nil
}

func (a *App) SaveFieldCollection(ctx context.Context, r coreapi.SaveFieldCollectionRequestObject) (coreapi.SaveFieldCollectionResponseObject, error) {
	var there int
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (version int, err error) {
		version, err = field.Collect(ctx, tx, c, r.Id, *r.Body)
		there = version
		return version, err
	})
	// The phone sent it again because it heard no answer.
	if errors.Is(err, record.Same) {
		s.Version, err = there, nil
	}
	if err != nil {
		return nil, err
	}
	return coreapi.SaveFieldCollection200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) CorrectFieldCollection(ctx context.Context, r coreapi.CorrectFieldCollectionRequestObject) (coreapi.CorrectFieldCollectionResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return field.Correct(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.CorrectFieldCollection200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) HandOverField(ctx context.Context, r coreapi.HandOverFieldRequestObject) (coreapi.HandOverFieldResponseObject, error) {
	out, err := changed(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (coreapi.FieldHandedOver, error) {
		id, err := field.HandOver(ctx, tx, c, *r.Body)
		return coreapi.FieldHandedOver{SheetId: id}, err
	})
	if err != nil {
		return nil, err
	}
	return coreapi.HandOverField200JSONResponse(out), nil
}

func (a *App) PayOutField(ctx context.Context, r coreapi.PayOutFieldRequestObject) (coreapi.PayOutFieldResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return a.field.PayOut(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.PayOutField200JSONResponse{SavedJSONResponse: s}, nil
}

func (a *App) ListFieldVisits(ctx context.Context, r coreapi.ListFieldVisitsRequestObject) (coreapi.ListFieldVisitsResponseObject, error) {
	out, err := field.Visits(ctx, current(ctx).Pool, r.Params)
	if err != nil {
		return nil, err
	}
	return coreapi.ListFieldVisits200JSONResponse(out), nil
}

func (a *App) SaveFieldVisit(ctx context.Context, r coreapi.SaveFieldVisitRequestObject) (coreapi.SaveFieldVisitResponseObject, error) {
	s, err := save(ctx, a, func(ctx context.Context, tx pgx.Tx, c change.Record) (int, error) {
		return field.SaveVisit(ctx, tx, c, r.Id, *r.Body)
	})
	if err != nil {
		return nil, err
	}
	return coreapi.SaveFieldVisit200JSONResponse{SavedJSONResponse: s}, nil
}
