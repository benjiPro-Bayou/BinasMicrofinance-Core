package store

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

func Countries(ctx context.Context, q database.Querier) ([]coreapi.Country, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (c coreapi.Country, err error) {
		err = r.Scan(&c.Code, &c.Version, &c.Name, &c.BaseCurrency, &c.Status, &c.Rules, &c.Offices)
		return c, err
	}, `
		SELECT c.code, c.version, c.name, c.base_currency, c.status, c.rules,
			(SELECT count(*) FROM organisation.office o WHERE o.country_code = c.code)
		FROM organisation.country c ORDER BY c.name, c.code`)
}

func SaveCountry(ctx context.Context, tx pgx.Tx, change uuid.UUID, code string, c coreapi.CountryInput) error {
	return save(ctx, tx, c.Version, `
		INSERT INTO organisation.country (code, name, base_currency, status, rules, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7 + 1)`, `
		UPDATE organisation.country SET name = $2, base_currency = $3, status = $4, rules = $5, change_id = $6, version = version + 1
		WHERE code = $1 AND version = $7`, code, c.Name, c.BaseCurrency, c.Status, c.Rules, change)
}

func Taxes(ctx context.Context, q database.Querier, country string) ([]coreapi.Tax, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (t coreapi.Tax, err error) {
		err = r.Scan(&t.From, &t.Version, &t.Rules)
		return t, err
	}, `SELECT valid_from, version, rules FROM organisation.country_tax WHERE country_code = $1 ORDER BY valid_from DESC`, country)
}

func SaveTax(ctx context.Context, tx pgx.Tx, change uuid.UUID, country string, from day.Date, t coreapi.Tax) error {
	return save(ctx, tx, t.Version, `
		INSERT INTO organisation.country_tax (country_code, valid_from, rules, change_id, version) VALUES ($1, $2, $3, $4, $5 + 1)`, `
		UPDATE organisation.country_tax SET rules = $3, change_id = $4, version = version + 1
		WHERE country_code = $1 AND valid_from = $2 AND version = $5`, country, from, t.Rules, change)
}

func Currencies(ctx context.Context, q database.Querier) ([]coreapi.Currency, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (c coreapi.Currency, err error) {
		err = r.Scan(&c.Code, &c.Version, &c.Name, &c.Symbol, &c.Decimals, &c.Rounding, &c.CashStep, &c.Uses, &c.Notes, &c.Status, &c.BaseOf)
		return c, err
	}, `
		SELECT c.code, c.version, c.name, c.symbol, c.decimals, c.rounding, trim_scale(c.cash_step)::text, c.uses,
			ARRAY(SELECT n::text FROM unnest(c.notes) n ORDER BY n DESC), c.status,
			ARRAY(SELECT o.code FROM organisation.country o WHERE o.base_currency = c.code ORDER BY o.code)
		FROM organisation.currency c ORDER BY c.code`)
}

func SaveCurrency(ctx context.Context, tx pgx.Tx, change uuid.UUID, code string, c coreapi.CurrencyInput) error {
	return save(ctx, tx, c.Version, `
		INSERT INTO organisation.currency (code, name, symbol, decimals, rounding, cash_step, uses, notes, status, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6::text::numeric, $7, $8::text[]::numeric[], $9, $10, $11 + 1)`, `
		UPDATE organisation.currency SET name = $2, symbol = $3, decimals = $4, rounding = $5, cash_step = $6::text::numeric, uses = $7,
			notes = $8::text[]::numeric[], status = $9, change_id = $10, version = version + 1
		WHERE code = $1 AND version = $11`,
		code, c.Name, c.Symbol, c.Decimals, c.Rounding, c.CashStep, c.Uses, c.Notes, c.Status, change)
}

func Funds(ctx context.Context, q database.Querier) ([]coreapi.Fund, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (f coreapi.Fund, err error) {
		err = r.Scan(&f.Id, &f.Version, &f.Name, &f.ExternalId, &f.Status)
		return f, err
	}, `SELECT id, version, name, external_id, status FROM organisation.fund ORDER BY lower(name)`)
}

func SaveFund(ctx context.Context, tx pgx.Tx, change, id uuid.UUID, f coreapi.FundInput) error {
	return save(ctx, tx, f.Version, `
		INSERT INTO organisation.fund (id, name, external_id, status, change_id, version) VALUES ($1, $2, $3, $4, $5, $6 + 1)`, `
		UPDATE organisation.fund SET name = $2, external_id = $3, status = $4, change_id = $5, version = version + 1
		WHERE id = $1 AND version = $6`, id, f.Name, f.ExternalId, f.Status, change)
}

func PaymentTypes(ctx context.Context, q database.Querier) ([]coreapi.PaymentType, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (p coreapi.PaymentType, err error) {
		err = r.Scan(&p.Id, &p.Version, &p.Code, &p.Name, &p.Description, &p.IsCash, &p.Position, &p.Status)
		return p, err
	}, `SELECT id, version, code, name, description, is_cash, position, status FROM organisation.payment_type ORDER BY position, code`)
}

func SavePaymentType(ctx context.Context, tx pgx.Tx, change, id uuid.UUID, p coreapi.PaymentTypeInput) error {
	return save(ctx, tx, p.Version, `
		INSERT INTO organisation.payment_type (id, code, name, description, is_cash, position, status, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9 + 1)`, `
		UPDATE organisation.payment_type SET code = $2, name = $3, description = $4, is_cash = $5, position = $6, status = $7,
			change_id = $8, version = version + 1
		WHERE id = $1 AND version = $9`, id, p.Code, p.Name, p.Description, p.IsCash, p.Position, p.Status, change)
}

// Holidays that end on or after a day, the earliest first. With an office,
// only the active ones that count for it, and its own before those of the
// offices above it.
type HolidayFilter struct {
	ID       *uuid.UUID
	From     day.Date
	Office   *uuid.UUID
	Date     day.Date // the places of the offices on this date
	AfterDay *day.Date
	AfterID  *uuid.UUID
}

func Holidays(ctx context.Context, q database.Querier, f HolidayFilter, limit int) ([]coreapi.Holiday, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (h coreapi.Holiday, err error) {
		err = r.Scan(&h.Id, &h.Version, &h.Name, &h.Description, &h.FirstDay, &h.LastDay, &h.MovesTo, &h.ChosenDate, &h.Office.Id, &h.Office.Name, &h.Status)
		return h, err
	}, `
		SELECT h.id, h.version, h.name, h.description, h.first_day, h.last_day, h.moves_to, h.chosen_date, o.id, o.name, h.status
		FROM organisation.holiday h JOIN organisation.office o ON o.id = h.office_id
		LEFT JOIN organisation.office_and_above($3, $4) a ON $3::uuid IS NOT NULL AND a.office_id = h.office_id
		WHERE ($1::uuid IS NULL OR h.id = $1) AND ($2::date IS NULL OR h.last_day >= $2)
		AND ($3::uuid IS NULL OR (a.steps IS NOT NULL AND h.status = 'active'))
		AND ($5::date IS NULL OR (h.first_day, h.id) > ($5, $6))
		ORDER BY a.steps, h.first_day, h.id LIMIT $7`, f.ID, f.From, f.Office, f.Date, f.AfterDay, f.AfterID, limit)
}

func SaveHoliday(ctx context.Context, tx pgx.Tx, change, id uuid.UUID, h coreapi.HolidayInput) error {
	return save(ctx, tx, h.Version, `
		INSERT INTO organisation.holiday (id, name, description, first_day, last_day, moves_to, chosen_date, office_id, status, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11 + 1)`, `
		UPDATE organisation.holiday SET name = $2, description = $3, first_day = $4, last_day = $5, moves_to = $6, chosen_date = $7,
			office_id = $8, status = $9, change_id = $10, version = version + 1
		WHERE id = $1 AND version = $11`,
		id, h.Name, h.Description, h.FirstDay, h.LastDay, h.MovesTo, h.ChosenDate, h.OfficeId, h.Status, change)
}

// Setting is a saved value. One that was never changed has no row.
type Setting struct {
	Value   json.RawMessage
	Version int
}

func Settings(ctx context.Context, q database.Querier) (map[string]Setting, error) {
	found := map[string]Setting{}
	r, err := q.Query(ctx, `SELECT name, value, version FROM organisation.setting`)
	if err != nil {
		return nil, err
	}
	var name string
	var s Setting
	_, err = pgx.ForEachRow(r, []any{&name, &s.Value, &s.Version}, func() error {
		found[name] = Setting{append(json.RawMessage(nil), s.Value...), s.Version}
		return nil
	})
	return found, err
}

func SaveSetting(ctx context.Context, tx pgx.Tx, change uuid.UUID, name string, value json.RawMessage, version int) error {
	return save(ctx, tx, version, `
		INSERT INTO organisation.setting (name, value, change_id, version) VALUES ($1, $2, $3, $4 + 1)`, `
		UPDATE organisation.setting SET value = $2, change_id = $3, version = version + 1 WHERE name = $1 AND version = $4`,
		name, value, change)
}

// HomeCountry is the country of the head office.
func HomeCountry(ctx context.Context, q database.Querier) (string, error) {
	var code string
	err := q.QueryRow(ctx, `
		SELECT o.country_code FROM organisation.office o JOIN organisation.level l ON l.id = o.level_id
		WHERE l.position = 1 ORDER BY o.id LIMIT 1`).Scan(&code)
	return code, err
}
