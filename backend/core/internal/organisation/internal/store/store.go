// Package store holds the SQL of the organisation module.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

// businessDateLock is shared by every change and taken alone by the day end.
const businessDateLock = 7_310_010

func ShareBusinessDate(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, businessDateLock)
	return err
}

func BusinessDate(ctx context.Context, q database.Querier) (day.Date, error) {
	var d day.Date
	err := q.QueryRow(ctx, `SELECT date FROM organisation.business_date`).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, errors.New("the business date is not set")
	}
	return d, err
}

func Currency(ctx context.Context, q database.Querier, code string) (money.Currency, error) {
	var decimals int
	var rounding money.Rounding
	err := q.QueryRow(ctx, `SELECT decimals, rounding FROM organisation.currency WHERE code = $1`, code).
		Scan(&decimals, &rounding)
	if errors.Is(err, pgx.ErrNoRows) {
		return money.Currency{}, fmt.Errorf("%w: %s is not set up", money.ErrCurrency, code)
	}
	if err != nil {
		return money.Currency{}, err
	}
	return money.NewCurrency(code, decimals, rounding)
}

func Install(ctx context.Context, tx pgx.Tx, changeID uuid.UUID, date day.Date, c money.Currency, name string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO organisation.business_date (date, change_id) VALUES ($1, $2)`,
		date, changeID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO organisation.currency (code, name, decimals, rounding, change_id) VALUES ($1, $2, $3, $4, $5)`,
		c.Code(), name, c.Decimals(), c.Rounding(), changeID)
	return err
}
