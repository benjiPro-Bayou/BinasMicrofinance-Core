package clients

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
)

// Died writes down that a client died. Whatever asks for an active client
// refuses from now on, and no message goes out any more.
func (m *Module) Died(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID, on day.Date) (Short, error) {
	x, before, err := load(ctx, tx, r, id, anyVersion)
	switch {
	case err != nil:
		return Short{}, err
	case x.kind != coreapi.ClientPersonKind:
		return Short{}, httpapi.Wrong("client_id", "client_kind_wrong", "only a person dies")
	case x.status != coreapi.ClientActive:
		return Short{}, httpapi.Wrong("client_id", "client_not_active", "this client is not active")
	case r.BusinessDate.Before(on) || x.bornOn != nil && on.Before(*x.bornOn):
		return Short{}, httpapi.Wrong("died_on", "date_wrong", "this day is after the birthday and not after today")
	}
	x.status, x.details.DiedOn = coreapi.ClientDeceased, &on
	return Short{Name: x.name, Number: x.number, Kind: x.kind, Status: x.status, Office: x.office}, x.save(ctx, tx, r, k, &before)
}

// Lives takes that back.
func (m *Module) Lives(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID) error {
	x, before, err := load(ctx, tx, r, id, anyVersion)
	if err != nil {
		return err
	}
	if x.status != coreapi.ClientDeceased {
		return errOver
	}
	x.status, x.details.DiedOn = coreapi.ClientActive, nil
	return x.save(ctx, tx, r, k, &before)
}

// Buried closes a client who died and has nothing here any more.
func (m *Module) Buried(ctx context.Context, tx pgx.Tx, k *personal.Keys, r change.Record, id uuid.UUID) error {
	x, before, err := load(ctx, tx, r, id, anyVersion)
	if err != nil {
		return err
	}
	if x.status != coreapi.ClientDeceased {
		return errOver
	}
	if err := m.free(ctx, tx, id); err != nil {
		return err
	}
	reason := "Death"
	x.status, x.closedOn, x.reason = coreapi.ClientClosed, &r.BusinessDate, &reason
	if err := x.save(ctx, tx, r, k, &before); err != nil {
		return err
	}
	for _, closed := range m.Closed {
		if err := closed(ctx, tx, r, id); err != nil {
			return err
		}
	}
	return nil
}

// Left says what a client still has here.
func (m *Module) Left(ctx context.Context, q database.Querier, id uuid.UUID) ([]string, error) {
	all := []string{}
	for _, holds := range m.Holds {
		list, err := holds(ctx, q, id)
		if err != nil {
			return nil, err
		}
		all = append(all, list...)
	}
	return all, nil
}
