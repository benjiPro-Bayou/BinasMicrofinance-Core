// Package organisation owns the institution, its offices, its currencies and
// the business date.
package organisation

import (
	"context"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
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
	c, err := change.OnServer(ctx, tx, "organisation.institution.install", d.BusinessDate, change.Installation)
	if err != nil {
		return err
	}
	if err := store.Install(ctx, tx, c.ID, d.BusinessDate, d.BaseCurrency, d.CurrencyName); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "organisation.institution", New: map[string]any{
		"business_date": d.BusinessDate.String(), "base_currency": d.BaseCurrency.Code(), "currency_name": d.CurrencyName,
		"decimals": d.BaseCurrency.Decimals(), "rounding": d.BaseCurrency.Rounding()}})
}
