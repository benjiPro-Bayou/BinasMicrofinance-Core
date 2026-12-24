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
	"binascore.local/backend/platform/record"
)

// businessDateLock is shared by every change and taken alone by the day end.
// structureLock is taken by every change of this module, so that for example
// an office cannot be closed while another one is opened below it.
const (
	businessDateLock = 7_310_010
	structureLock    = 7_310_011
)

func ShareBusinessDate(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock_shared($1)`, businessDateLock)
	return err
}

func HoldBusinessDateAlone(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, businessDateLock)
	return err
}

func MoveBusinessDate(ctx context.Context, tx pgx.Tx, changeID uuid.UUID, date day.Date) error {
	_, err := tx.Exec(ctx, `UPDATE organisation.business_date SET date = $2, change_id = $1`, changeID, date)
	return err
}

func LockStructure(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, structureLock)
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

func StartBusinessDate(ctx context.Context, tx pgx.Tx, changeID uuid.UUID, date day.Date) error {
	_, err := tx.Exec(ctx, `INSERT INTO organisation.business_date (date, change_id) VALUES ($1, $2)`, date, changeID)
	return err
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

func save(ctx context.Context, tx pgx.Tx, version int, insert, update string, args ...any) error {
	return record.Write(ctx, tx, version, insert, update, args...)
}

func rows[T any](ctx context.Context, q database.Querier, scan pgx.RowToFunc[T], sql string, args ...any) ([]T, error) {
	r, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(r, scan)
	if list == nil {
		list = []T{} // an empty list, not null, for the screens
	}
	return list, err
}
