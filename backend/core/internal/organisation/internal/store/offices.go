package store

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

func Institution(ctx context.Context, q database.Querier) (i coreapi.Institution, err error) {
	err = q.QueryRow(ctx, `SELECT version, name, group_currency FROM organisation.institution`).
		Scan(&i.Version, &i.Name, &i.GroupCurrency)
	return i, err
}

func SaveInstitution(ctx context.Context, tx pgx.Tx, change uuid.UUID, i coreapi.Institution) error {
	return save(ctx, tx, i.Version, `
		INSERT INTO organisation.institution (name, group_currency, change_id, version) VALUES ($1, $2, $3, $4 + 1)`, `
		UPDATE organisation.institution SET name = $1, group_currency = $2, change_id = $3, version = version + 1
		WHERE version = $4`, i.Name, i.GroupCurrency, change)
}

func Levels(ctx context.Context, q database.Querier) ([]coreapi.Level, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (l coreapi.Level, err error) {
		err = r.Scan(&l.Id, &l.Version, &l.Position, &l.Name, &l.HoldsClients, &l.Offices)
		return l, err
	}, `
		SELECT l.id, l.version, l.position, l.name, l.holds_clients,
			(SELECT count(*) FROM organisation.office o WHERE o.level_id = l.id AND o.closed_on IS NULL)
		FROM organisation.level l ORDER BY l.position`)
}

// SaveLevel puts a new level into its place; the ones from there on move down.
func SaveLevel(ctx context.Context, tx pgx.Tx, change, id uuid.UUID, l coreapi.LevelInput) error {
	if l.Version == 0 {
		if _, err := tx.Exec(ctx, `SET CONSTRAINTS organisation.level_position DEFERRED`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE organisation.level SET position = position + 1 WHERE position >= $1`, l.Position); err != nil {
			return err
		}
	}
	return save(ctx, tx, l.Version, `
		INSERT INTO organisation.level (id, name, position, holds_clients, change_id, version) VALUES ($1, $2, $3, $4, $5, $6 + 1)`, `
		UPDATE organisation.level SET name = $2, holds_clients = $4, change_id = $5, version = version + 1
		WHERE id = $1 AND position = $3 AND version = $6`, id, l.Name, l.Position, l.HoldsClients, change)
}

// OfficeFilter chooses offices; what is empty does not count.
type OfficeFilter struct {
	ID        *uuid.UUID
	Words     []string
	Below     *uuid.UUID
	Level     *uuid.UUID
	Open      *bool
	Within    []uuid.UUID // nothing: all offices
	AfterName string      // the last office of the page before, in small letters
	AfterID   *uuid.UUID
	Date      day.Date
}

// byKey: with "or no key" in it, the database may choose a way through the
// whole table, and one record would take longer the more there are.
func byKey(id *uuid.UUID, table, where string) string {
	if id == nil {
		return where
	}
	return strings.Replace(where, "($1::uuid IS NULL OR "+table+".id = $1)", table+".id = $1", 1)
}

const officeWhere = `
	WHERE ($1::uuid IS NULL OR o.id = $1)
	AND NOT EXISTS (SELECT FROM unnest($2::text[]) w WHERE position(w IN lower(o.name || ' ' || o.external_id)) = 0)
	AND ($3::uuid IS NULL OR o.id IN (SELECT office_id FROM organisation.office_and_below($3, $6)))
	AND ($4::uuid IS NULL OR o.level_id = $4)
	AND ($5::boolean IS NULL OR (o.closed_on IS NULL) = $5)
	AND ($7::uuid[] IS NULL OR o.id = ANY($7))`

func (f OfficeFilter) args() []any {
	return []any{f.ID, f.Words, f.Below, f.Level, f.Open, f.Date, f.Within}
}

func Offices(ctx context.Context, q database.Querier, f OfficeFilter, limit int) ([]coreapi.Office, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (o coreapi.Office, err error) {
		var parent, manager *uuid.UUID
		var parentName, managerName *string
		err = r.Scan(&o.Id, &o.Version, &o.Name, &o.ExternalId, &o.Level.Id, &o.Level.Name, &o.Position, &o.HoldsClients,
			&parent, &parentName, &o.CountryCode, &o.OpenedOn, &o.ClosedOn, &o.Staff, &o.OfficesBelow, &manager, &managerName, &o.Details)
		o.BelongsTo, o.Manager = named(parent, parentName), named(manager, managerName)
		return o, err
	}, `
		WITH place AS MATERIALIZED (SELECT * FROM organisation.places($6))
		SELECT o.id, o.version, o.name, o.external_id, l.id, l.name, l.position, l.holds_clients,
			p.id, p.name, o.country_code, o.opened_on, o.closed_on,
			(SELECT count(*) FROM organisation.employee e WHERE e.office_id = o.id AND e.status = 'active'),
			(SELECT count(*) FROM place b JOIN organisation.office bo ON bo.id = b.office_id
				WHERE b.parent_id = o.id AND bo.closed_on IS NULL),
			m.id, m.first_name || ' ' || m.last_name, o.details
		FROM organisation.office o
		JOIN organisation.level l ON l.id = o.level_id
		LEFT JOIN place ON place.office_id = o.id
		LEFT JOIN organisation.office p ON p.id = place.parent_id
		LEFT JOIN organisation.employee m ON m.id = o.manager_id`+byKey(f.ID, "o", officeWhere)+`
		AND ($9::uuid IS NULL OR (lower(o.name), o.id) > ($8, $9))
		ORDER BY lower(o.name), o.id LIMIT $10`, append(f.args(), f.AfterName, f.AfterID, limit)...)
}

func CountOffices(ctx context.Context, q database.Querier, f OfficeFilter, limit int) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM organisation.office o`+officeWhere+` LIMIT $8) x`,
		append(f.args(), limit)...).Scan(&n)
	return n, err
}

// Choices gives open offices with only their names.
func Choices(ctx context.Context, q database.Querier, date day.Date, words []string, clients bool, limit int) ([]coreapi.OfficeChoice, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (o coreapi.OfficeChoice, err error) {
		return o, r.Scan(&o.Id, &o.Name, &o.ExternalId, &o.Above)
	}, `
		SELECT o.id, o.name, o.external_id, p.name FROM organisation.office o
		JOIN organisation.level l ON l.id = o.level_id
		LEFT JOIN organisation.places($1) place ON place.office_id = o.id
		LEFT JOIN organisation.office p ON p.id = place.parent_id
		WHERE o.closed_on IS NULL AND (l.holds_clients OR NOT $3)
		AND NOT EXISTS (SELECT FROM unnest($2::text[]) w WHERE position(w IN lower(o.name || ' ' || o.external_id)) = 0)
		ORDER BY lower(o.name), o.id LIMIT $4`, date, words, clients, limit)
}

func named(id *uuid.UUID, name *string) *coreapi.Named {
	if id == nil || name == nil {
		return nil
	}
	return &coreapi.Named{Id: *id, Name: *name}
}

func Places(ctx context.Context, q database.Querier, office uuid.UUID) ([]coreapi.OfficePlace, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (p coreapi.OfficePlace, err error) {
		err = r.Scan(&p.From, &p.Office.Id, &p.Office.Name)
		return p, err
	}, `
		SELECT p.from_date, o.id, o.name FROM organisation.office_place p
		JOIN organisation.office o ON o.id = p.parent_id
		WHERE p.office_id = $1 ORDER BY p.from_date DESC`, office)
}

func SaveOffice(ctx context.Context, tx pgx.Tx, change, id uuid.UUID, o coreapi.OfficeInput) error {
	return save(ctx, tx, o.Version, `
		INSERT INTO organisation.office (id, name, external_id, level_id, country_code, opened_on, manager_id, details, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10 + 1)`, `
		UPDATE organisation.office SET name = $2, external_id = $3, level_id = $4, country_code = $5, opened_on = $6,
			manager_id = $7, details = $8, change_id = $9, version = version + 1
		WHERE id = $1 AND version = $10 AND closed_on IS NULL`,
		id, o.Name, o.ExternalId, o.LevelId, o.CountryCode, o.OpenedOn, o.ManagerId, o.Details, change)
}

// Touch gives an office its next version without another change to its row.
func Touch(ctx context.Context, tx pgx.Tx, change, office uuid.UUID, version int) error {
	return save(ctx, tx, max(version, 1), ``, `
		UPDATE organisation.office SET change_id = $2, version = version + 1
		WHERE id = $1 AND version = $3 AND closed_on IS NULL`, office, change)
}

func CloseOffice(ctx context.Context, tx pgx.Tx, change, office uuid.UUID, version int, on day.Date) error {
	return save(ctx, tx, max(version, 1), ``, `
		UPDATE organisation.office SET closed_on = $3, change_id = $2, version = version + 1
		WHERE id = $1 AND version = $4 AND closed_on IS NULL`, office, change, on)
}

// Place puts an office below another one from a date.
func Place(ctx context.Context, tx pgx.Tx, change, office, parent uuid.UUID, from day.Date) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO organisation.office_place (office_id, from_date, parent_id, change_id) VALUES ($1, $2, $3, $4)`,
		office, from, parent, change)
	return err
}

// ForgetLaterPlaces takes back moves that have not started yet.
func ForgetLaterPlaces(ctx context.Context, tx pgx.Tx, office uuid.UUID, today day.Date) error {
	_, err := tx.Exec(ctx, `DELETE FROM organisation.office_place WHERE office_id = $1 AND from_date > $2`, office, today)
	return err
}

// OpenBelow says whether open offices belong to this one, today or later.
func OpenBelow(ctx context.Context, q database.Querier, office uuid.UUID, today day.Date) (yes bool, err error) {
	err = q.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT FROM (SELECT office_id, parent_id FROM organisation.places($2)
				UNION ALL SELECT office_id, parent_id FROM organisation.office_place WHERE from_date > $2) p
			JOIN organisation.office o ON o.id = p.office_id
			WHERE p.parent_id = $1 AND o.closed_on IS NULL)`, office, today).Scan(&yes)
	return yes, err
}

// EmployeeFilter chooses staff; what is empty does not count.
type EmployeeFilter struct {
	ID        *uuid.UUID
	Words     []string
	Mobiles   [][]byte // search values, when the text looks like a phone number
	Below     *uuid.UUID
	Status    *string
	Within    []uuid.UUID // nothing: all offices
	AfterName string
	AfterID   *uuid.UUID
	Date      day.Date
}

const employeeWhere = `
	WHERE ($1::uuid IS NULL OR e.id = $1)
	AND (e.mobile_search = ANY($3::bytea[]) OR NOT EXISTS (SELECT FROM unnest($2::text[]) w
		WHERE position(w IN lower(e.first_name || ' ' || e.last_name || ' ' || coalesce(e.external_id, ''))) = 0))
	AND ($4::uuid IS NULL OR e.office_id IN (SELECT office_id FROM organisation.office_and_below($4, $6)))
	AND ($5::text IS NULL OR e.status = $5)
	AND ($7::uuid[] IS NULL OR e.office_id = ANY($7))`

func (f EmployeeFilter) args() []any {
	return []any{f.ID, f.Words, f.Mobiles, f.Below, f.Status, f.Date, f.Within}
}

// Employee is a member of staff with the sealed phone number.
type Employee struct {
	coreapi.Employee
	Sealed []byte
}

func Employees(ctx context.Context, q database.Querier, f EmployeeFilter, limit int) ([]Employee, error) {
	return rows(ctx, q, func(r pgx.CollectableRow) (e Employee, err error) {
		err = r.Scan(&e.Id, &e.Version, &e.FirstName, &e.LastName, &e.Office.Id, &e.Office.Name, &e.LoanOfficer, &e.Sealed,
			&e.JoinedOn, &e.ExternalId, &e.Status)
		return e, err
	}, `
		SELECT e.id, e.version, e.first_name, e.last_name, o.id, o.name, e.loan_officer, e.mobile, e.joined_on, e.external_id, e.status
		FROM organisation.employee e JOIN organisation.office o ON o.id = e.office_id`+byKey(f.ID, "e", employeeWhere)+`
		AND ($9::uuid IS NULL OR (lower(e.first_name || ' ' || e.last_name), e.id) > ($8, $9))
		ORDER BY lower(e.first_name || ' ' || e.last_name), e.id LIMIT $10`, append(f.args(), f.AfterName, f.AfterID, limit)...)
}

func CountEmployees(ctx context.Context, q database.Querier, f EmployeeFilter, limit int) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM organisation.employee e`+employeeWhere+` LIMIT $8) x`,
		append(f.args(), limit)...).Scan(&n)
	return n, err
}

func SaveEmployee(ctx context.Context, tx pgx.Tx, change, id uuid.UUID, e coreapi.EmployeeInput, mobile, search []byte) error {
	return save(ctx, tx, e.Version, `
		INSERT INTO organisation.employee (id, office_id, first_name, last_name, loan_officer, mobile, mobile_search, joined_on, external_id, status, change_id, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12 + 1)`, `
		UPDATE organisation.employee SET office_id = $2, first_name = $3, last_name = $4, loan_officer = $5, mobile = $6, mobile_search = $7,
			joined_on = $8, external_id = $9, status = $10, change_id = $11, version = version + 1
		WHERE id = $1 AND version = $12`,
		id, e.OfficeId, e.FirstName, e.LastName, e.LoanOfficer, mobile, search, e.JoinedOn, e.ExternalId, e.Status, change)
}

func MobileSearch(ctx context.Context, q database.Querier, employee uuid.UUID) (search []byte, err error) {
	err = q.QueryRow(ctx, `SELECT mobile_search FROM organisation.employee WHERE id = $1`, employee).Scan(&search)
	return search, err
}

// Manages says whether somebody is the manager of an open office.
func Manages(ctx context.Context, q database.Querier, employee uuid.UUID) (yes bool, err error) {
	err = q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM organisation.office WHERE manager_id = $1 AND closed_on IS NULL)`, employee).Scan(&yes)
	return yes, err
}

func OfficesBelow(ctx context.Context, q database.Querier, top uuid.UUID, date day.Date) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT office_id FROM organisation.office_and_below($1, $2)`, top, date)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func OfficesAbove(ctx context.Context, q database.Querier, id uuid.UUID, date day.Date) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT office_id FROM organisation.office_and_above($1, $2) WHERE office_id <> $1 ORDER BY steps`, id, date)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func OfficeNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := q.Query(ctx, `SELECT id, name FROM organisation.office WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	names := map[uuid.UUID]string{}
	var id uuid.UUID
	var name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { names[id] = name; return nil })
	return names, err
}

func TopOffice(ctx context.Context, q database.Querier) (id uuid.UUID, err error) {
	return id, q.QueryRow(ctx, `
		SELECT o.id FROM organisation.office o JOIN organisation.level l ON l.id = o.level_id WHERE l.position = 1 ORDER BY o.id LIMIT 1`).Scan(&id)
}
