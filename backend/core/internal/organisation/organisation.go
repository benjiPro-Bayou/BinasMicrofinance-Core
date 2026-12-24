// Package organisation owns the institution, its offices, its currencies and
// the business date.
package organisation

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// Actions of this module for the role matrix. The first ones come with 1D.
func Actions() []action.Definition { return nil }

// BusinessDate reads the business date for display.
func BusinessDate(ctx context.Context, q database.Querier) (day.Date, error) {
	return store.BusinessDate(ctx, q)
}

// HoldBusinessDate reads the business date for a change and keeps it from
// moving until the transaction ends. Changes do not wait for each other; only
// the day end waits for them, and they wait for the day end.
func HoldBusinessDate(ctx context.Context, tx pgx.Tx) (day.Date, error) {
	if err := store.ShareBusinessDate(ctx, tx); err != nil {
		return day.Date{}, err
	}
	return store.BusinessDate(ctx, tx)
}

// Currency gives a currency with the decimals and rounding set in the portal.
func Currency(ctx context.Context, q database.Querier, code string) (money.Currency, error) {
	return store.Currency(ctx, q, code)
}

// InstallationData is what a new, empty database needs before the first start.
type InstallationData struct {
	BusinessDate day.Date
	BaseCurrency money.Currency
	CurrencyName string
}

// Install fills an empty database. It runs as the owner of the database, once.
func Install(ctx context.Context, tx pgx.Tx, d InstallationData) error {
	request, err := uuid.NewV7()
	if err != nil {
		return err
	}
	var id uuid.UUID
	if err := tx.QueryRow(ctx, `
		INSERT INTO platform.change (request_number, action, actor_kind, actor_id, business_date, no_approval_reason)
		VALUES ($1, 'organisation.institution.install', $2, $3, $4, $5) RETURNING id`,
		request, change.System, uuid.Nil, d.BusinessDate, change.Installation).Scan(&id); err != nil {
		return err
	}
	return store.Install(ctx, tx, id, d.BusinessDate, d.BaseCurrency, d.CurrencyName)
}
