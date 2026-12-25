package organisation

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/reach"
)

// fromTheStart is the date of the first place of every office.
var fromTheStart, _ = day.Parse("1900-01-01")

func Institution(ctx context.Context, q database.Querier) (coreapi.Institution, error) {
	return store.Institution(ctx, q)
}

func SaveInstitution(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.Institution) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	if err := texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	if err := activeCurrency(ctx, tx, "group_currency", in.GroupCurrency); err != nil {
		return 0, err
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.institution"}, in.Version, func() (*coreapi.Institution, error) {
		i, err := store.Institution(ctx, tx)
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return &i, err
	}, func() error { return store.SaveInstitution(ctx, tx, c.ID, in) })
}

func Levels(ctx context.Context, q database.Querier) ([]coreapi.Level, error) {
	return store.Levels(ctx, q)
}

func SaveLevel(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.LevelInput) (int, error) {
	if err := start(ctx, tx, id, in.Version); err != nil {
		return 0, err
	}
	if err := texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	levels, err := store.Levels(ctx, tx)
	if err != nil {
		return 0, err
	}
	if in.Position == 1 && in.HoldsClients {
		return 0, httpapi.Wrong("holds_clients", "top_has_no_clients", "the top level cannot hold clients")
	}
	read := func() (*coreapi.Level, error) {
		list, err := store.Levels(ctx, tx)
		return one(list, err, func(l coreapi.Level) bool { return l.Id == id })
	}
	if in.Version == 0 {
		if len(levels) > 0 && (in.Position < 2 || in.Position > len(levels)+1) || len(levels) == 0 && in.Position != 1 {
			return 0, httpapi.Wrong("position", "position_wrong", "a new level comes below the top, without a gap")
		}
		if len(levels) == 20 {
			return 0, httpapi.Wrong("position", "too_many", "there can be 20 levels")
		}
	} else if old, err := one(levels, nil, func(l coreapi.Level) bool { return l.Id == id }); err != nil {
		return 0, err
	} else if old != nil && old.Version == in.Version && old.Position != in.Position {
		return 0, httpapi.Wrong("position", "position_stays", "the order of the levels stays")
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.level", ID: id}, in.Version, read,
		func() error { return store.SaveLevel(ctx, tx, c.ID, id, in) })
}

func Offices(ctx context.Context, q database.Querier, p coreapi.ListOfficesParams) (coreapi.OfficeList, error) {
	name, id, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return coreapi.OfficeList{}, err
	}
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return coreapi.OfficeList{}, err
	}
	f := store.OfficeFilter{Words: listing.Words(p.Search), Below: p.Below, Level: p.Level, AfterName: name, AfterID: id, Date: date, Within: reach.List(ctx)}
	if p.Status != nil {
		open := *p.Status == coreapi.ListOfficesParamsStatusOpen
		f.Open = &open
	}
	limit := listing.Limit(p.Limit)
	list, err := store.Offices(ctx, q, f, limit+1)
	if err != nil {
		return coreapi.OfficeList{}, err
	}
	answer := coreapi.OfficeList{Items: list}
	if len(list) > limit {
		last := list[limit-1]
		answer.Items, answer.Next = list[:limit], listing.Cursor{Sort: strings.ToLower(last.Name), ID: last.Id}.Text()
	}
	for i := range answer.Items {
		answer.Items[i].Details = nil // only for one office
	}
	answer.Count, err = store.CountOffices(ctx, q, f, listing.MostCounted)
	return answer, err
}

const mostChoices = 20

// Choices gives open offices of the whole institution. Their names are no
// secret, and somebody may send a client to an office that they cannot see.
func Choices(ctx context.Context, q database.Querier, p coreapi.ChooseOfficeParams) (out coreapi.OfficeChoices, err error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return out, err
	}
	out.Items, err = store.Choices(ctx, q, date, listing.Words(p.Search), p.WithClients != nil && *p.WithClients, mostChoices+1)
	if out.More = len(out.Items) > mostChoices; out.More {
		out.Items = out.Items[:mostChoices]
	}
	return out, err
}

func Office(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.Office, error) {
	o, err := office(ctx, q, id)
	if err != nil {
		return coreapi.Office{}, err
	}
	if o == nil {
		return coreapi.Office{}, errNotFound
	}
	return *o, nil
}

// office gives nothing when there is no such office.
func office(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.Office, error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	list, err := store.Offices(ctx, q, store.OfficeFilter{ID: &id, Words: []string{}, Date: date}, 1)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	places, err := store.Places(ctx, q, id)
	for i := range places {
		if places[i].From == fromTheStart {
			places[i].From = list[0].OpenedOn
		}
	}
	list[0].Places = &places
	return &list[0], err
}

// openOffice refuses an office that is closed or does not exist.
func openOffice(ctx context.Context, q database.Querier, field string, id uuid.UUID) (*coreapi.Office, error) {
	o, err := office(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if o == nil || o.ClosedOn != nil {
		return nil, httpapi.Wrong(field, "office_not_open", "this office does not exist or is closed")
	}
	return o, nil
}

var (
	officeCode = regexp.MustCompile(`^[A-Z0-9][A-Z0-9-]{0,19}$`)
	phoneText  = regexp.MustCompile(`^[0-9+() /-]{3,30}$`)
	// place on the map: up to 90 or 180 degrees with up to 7 decimals
	degrees = regexp.MustCompile(`^-?[0-9]{1,3}(\.[0-9]{1,7})?$`)
)

func SaveOffice(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.OfficeInput) (int, error) {
	if err := start(ctx, tx, id, in.Version); err != nil {
		return 0, err
	}
	in.ExternalId = strings.ToUpper(in.ExternalId)
	if err := texts(map[string]*string{"name": &in.Name, "external_id": &in.ExternalId}); err != nil {
		return 0, err
	}
	if !officeCode.MatchString(in.ExternalId) {
		return 0, httpapi.Wrong("external_id", "code_form", "a code has letters, digits and dashes")
	}
	if err := checkDetails(&in.Details); err != nil {
		return 0, err
	}
	if c.BusinessDate.Before(in.OpenedOn) {
		return 0, httpapi.Wrong("opened_on", "date_too_late", "an office cannot be opened after the business date")
	}
	old, err := office(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if old == nil {
		if err := newOffice(ctx, tx, in); err != nil {
			return 0, err
		}
		// A new office is in reach when the one above it is.
		if in.ParentId != nil {
			if err := reach.Check(ctx, *in.ParentId); err != nil {
				return 0, err
			}
			ctx = reach.Also(ctx, id)
		}
	} else {
		if old.ClosedOn != nil {
			return 0, problem(http.StatusConflict, "office_closed", "a closed office stays as it is")
		}
		if in.ParentId != nil && (old.BelongsTo == nil || old.BelongsTo.Id != *in.ParentId) {
			return 0, httpapi.Wrong("parent_id", "use_move", "an office changes its place with a move from a date")
		}
	}
	if in.ManagerId != nil {
		e, err := employee(ctx, tx, *in.ManagerId)
		if err != nil {
			return 0, err
		}
		if e == nil || e.Status != coreapi.EmployeeStatusActive {
			return 0, httpapi.Wrong("manager_id", "not_active", "the manager must be active staff")
		}
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.office", ID: id, Office: id}, in.Version,
		func() (*coreapi.Office, error) { return office(ctx, tx, id) },
		func() error {
			if err := store.SaveOffice(ctx, tx, c.ID, id, in); err != nil {
				return err
			}
			if in.Version == 0 && in.ParentId != nil {
				return store.Place(ctx, tx, c.ID, id, *in.ParentId, fromTheStart)
			}
			return nil
		})
}

func newOffice(ctx context.Context, tx pgx.Tx, in coreapi.OfficeInput) error {
	levels, err := store.Levels(ctx, tx)
	if err != nil {
		return err
	}
	level, _ := one(levels, nil, func(l coreapi.Level) bool { return l.Id == in.LevelId })
	if level == nil {
		return httpapi.Wrong("level_id", "not_found", "this level does not exist")
	}
	if level.Position == 1 && level.Offices > 0 {
		return httpapi.Wrong("level_id", "one_at_the_top", "there is one office at the top")
	}
	if (level.Position == 1) != (in.ParentId == nil) {
		return httpapi.Wrong("parent_id", "field_missing", "every office except the top one belongs to another office")
	}
	country, err := country(ctx, tx, in.CountryCode)
	if err != nil {
		return err
	}
	if country == nil || country.Status != coreapi.CountryStatusActive {
		return httpapi.Wrong("country_code", "country_not_active", "this country is not active yet")
	}
	return nil
}

func checkDetails(d *coreapi.OfficeDetails) error {
	d.Street, d.City, d.Phone = noEmpty(d.Street), noEmpty(d.City), noEmpty(d.Phone)
	d.Latitude, d.Longitude = noEmpty(d.Latitude), noEmpty(d.Longitude)
	if err := texts(map[string]*string{"details.street": d.Street, "details.city": d.City, "details.phone": d.Phone}); err != nil {
		return err
	}
	if d.Phone != nil && !phoneText.MatchString(*d.Phone) {
		return httpapi.Wrong("details.phone", "phone_form", "this is not a phone number")
	}
	for field, v := range map[string]struct {
		text *string
		most int64
	}{"details.latitude": {d.Latitude, 90}, "details.longitude": {d.Longitude, 180}} {
		if v.text == nil {
			continue
		}
		if !degrees.MatchString(*v.text) || decimal.RequireFromString(*v.text).Abs().GreaterThan(decimal.NewFromInt(v.most)) {
			return httpapi.Wrong(field, "map_form", "write degrees, for example 8.9950")
		}
	}
	if d.Services == nil {
		return nil
	}
	for i := range *d.Services {
		s := &(*d.Services)[i]
		if err := texts(map[string]*string{item("details.services", i, "name"): &s.Name}); err != nil {
			return err
		}
		if s.Open && (!isTime(s.Opens) || !isTime(s.Closes) || s.Opens >= s.Closes) {
			return httpapi.Wrong(item("details.services", i, "opens"), "hours_wrong", "write hours like 08:00 and 16:00, the first one earlier")
		}
	}
	return nil
}

// MoveOffice puts an office below another one from a later business date. It
// replaces a move that has not started yet.
func MoveOffice(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.OfficeMove) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	o, err := openOffice(ctx, tx, "id", id)
	if err != nil {
		return 0, err
	}
	if o.BelongsTo == nil {
		return 0, httpapi.Wrong("id", "top_stays", "the top office belongs to nobody")
	}
	if err := reach.Check(ctx, in.ParentId); err != nil {
		return 0, err
	}
	if !c.BusinessDate.Before(in.From) {
		return 0, byConstraint["office_place_later"]
	}
	if c.BusinessDate.Add(366).Before(in.From) {
		return 0, httpapi.Wrong("from", "date_too_late", "a move can be planned for one year ahead")
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.office", ID: id, Office: id}, max(in.Version, 1),
		func() (*coreapi.Office, error) { return office(ctx, tx, id) },
		func() error {
			if err := store.Touch(ctx, tx, c.ID, id, in.Version); err != nil {
				return err
			}
			if err := store.ForgetLaterPlaces(ctx, tx, id, c.BusinessDate); err != nil {
				return err
			}
			if o.BelongsTo.Id == in.ParentId {
				return nil // the planned move is taken back
			}
			return store.Place(ctx, tx, c.ID, id, in.ParentId, in.From)
		})
}

// CloseOffice closes an office without offices or active staff. The pieces
// with clients and money add their own conditions.
func CloseOffice(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.OfficeClosing) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	o, err := openOffice(ctx, tx, "id", id)
	if err != nil {
		return 0, err
	}
	if o.BelongsTo == nil {
		return 0, httpapi.Wrong("id", "top_stays", "the top office cannot be closed")
	}
	below, err := store.OpenBelow(ctx, tx, id, c.BusinessDate)
	if err != nil {
		return 0, err
	}
	if below {
		return 0, problem(http.StatusConflict, "offices_below", "move or close the offices below it first")
	}
	if o.Staff > 0 {
		return 0, problem(http.StatusConflict, "staff_left", "move its staff to another office first")
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.office", ID: id, Office: id}, max(in.Version, 1),
		func() (*coreapi.Office, error) { return office(ctx, tx, id) },
		func() error { return store.CloseOffice(ctx, tx, c.ID, id, in.Version, c.BusinessDate) })
}

func Currencies(ctx context.Context, q database.Querier) ([]coreapi.Currency, error) {
	return store.Currencies(ctx, q)
}

func currency(ctx context.Context, q database.Querier, code string) (*coreapi.Currency, error) {
	list, err := store.Currencies(ctx, q)
	return one(list, err, func(c coreapi.Currency) bool { return c.Code == code })
}

// ActiveCurrency gives a currency that is in use, or says so at the field.
func ActiveCurrency(ctx context.Context, q database.Querier, field, code string) (money.Currency, error) {
	if err := activeCurrency(ctx, q, field, code); err != nil {
		return money.Currency{}, err
	}
	return store.Currency(ctx, q, code)
}

func activeCurrency(ctx context.Context, q database.Querier, field, code string) error {
	c, err := currency(ctx, q, code)
	if err != nil {
		return err
	}
	if c == nil || c.Status != coreapi.CurrencyStatusActive {
		return httpapi.Wrong(field, "currency_not_active", "this currency is not active yet")
	}
	return nil
}

func SaveCurrency(ctx context.Context, tx pgx.Tx, c change.Record, code string, in coreapi.CurrencyInput) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	if err := texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	in.Symbol = strings.TrimSpace(in.Symbol)
	unit, err := money.NewCurrency(code, in.Decimals, money.Rounding(in.Rounding))
	if err != nil {
		return 0, httpapi.Wrong("code", "currency_wrong", "a currency has a code of three letters and up to six decimals")
	}
	in.CashStep = noEmpty(in.CashStep)
	if in.CashStep != nil {
		if a, err := money.Parse(*in.CashStep, unit); err != nil || !a.IsPositive() {
			return 0, httpapi.Wrong("cash_step", "amount_wrong", "write an amount above zero that fits the decimals")
		}
	}
	seen := map[string]bool{}
	if in.Notes == nil {
		in.Notes = []string{}
	}
	for i, n := range in.Notes {
		a, err := money.Parse(n, unit)
		if err != nil || !a.IsPositive() || seen[a.String()] {
			return 0, httpapi.Wrong("notes", "amount_wrong", "each note or coin is an amount above zero, once")
		}
		seen[a.String()] = true
		in.Notes[i] = a.String()
	}
	uses := map[coreapi.CurrencyUse]bool{}
	for _, u := range in.Uses {
		if uses[u] {
			return 0, httpapi.Wrong("uses", "used_twice", "each use counts once")
		}
		uses[u] = true
	}
	if in.Uses == nil {
		in.Uses = []coreapi.CurrencyUse{}
	}
	if in.Status != coreapi.CurrencyInputStatusActive && in.Version > 0 {
		old, err := currency(ctx, tx, code)
		if err != nil {
			return 0, err
		}
		i, err := store.Institution(ctx, tx)
		if err != nil && err != pgx.ErrNoRows {
			return 0, err
		}
		if old != nil && len(old.BaseOf) > 0 || i.GroupCurrency == code {
			return 0, httpapi.Wrong("status", "currency_is_base", "a base or group currency stays active")
		}
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.currency"}, in.Version,
		func() (*coreapi.Currency, error) { return currency(ctx, tx, code) },
		func() error { return store.SaveCurrency(ctx, tx, c.ID, code, in) })
}

// OfficesBelow gives an office and all offices below it today. OfficeNames
// gives the names of some offices. Both are for modules that only keep the
// number of an office.
func OfficesBelow(ctx context.Context, q database.Querier, top uuid.UUID) ([]uuid.UUID, error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	return store.OfficesBelow(ctx, q, top, date)
}

// OfficesAbove gives the offices above one, the nearest first.
func OfficesAbove(ctx context.Context, q database.Querier, id uuid.UUID) ([]uuid.UUID, error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	return store.OfficesAbove(ctx, q, id, date)
}

// Branches gives those of some offices that have clients of their own.
func Branches(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT o.id FROM organisation.office o JOIN organisation.level l ON l.id = o.level_id WHERE o.id = ANY($1) AND l.holds_clients AND o.closed_on IS NULL ORDER BY o.id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// WithAbove gives these offices and all those above them.
func WithAbove(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]uuid.UUID, error) {
	date, err := store.BusinessDate(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `WITH RECURSIVE place AS MATERIALIZED (SELECT * FROM organisation.places($2)), up AS (
		SELECT unnest($1::uuid[]) AS id UNION SELECT p.parent_id FROM up JOIN place p ON p.office_id = up.id WHERE p.parent_id IS NOT NULL) SELECT id FROM up`, ids, date)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

func OfficeNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return store.OfficeNames(ctx, q, ids)
}

// OfficesOn gives the open offices of a level.
func OfficesOn(ctx context.Context, q database.Querier, level uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id FROM organisation.office WHERE level_id = $1 AND closed_on IS NULL`, level)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// CountryCodes gives the country of each office.
func CountryCodes(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, country_code FROM organisation.office WHERE id = ANY($1)`, ids)
}

// OpenOffice refuses an office that does not exist or is closed.
func OpenOffice(ctx context.Context, tx pgx.Tx, field string, id uuid.UUID) error {
	_, err := openOffice(ctx, tx, field, id)
	return err
}

// EmployeeName gives the name of an active member of staff, or nothing.
func EmployeeName(ctx context.Context, q database.Querier, id uuid.UUID) (string, error) {
	e, err := employee(ctx, q, id)
	if err != nil || e == nil {
		return "", err
	}
	return e.FirstName + " " + e.LastName, nil
}

// LoanOfficers gives the loan officers who work in an office, by name.
func LoanOfficers(ctx context.Context, q database.Querier, office uuid.UUID) ([]coreapi.Named, error) {
	return employeesNamed(ctx, q, `office_id = $1 AND loan_officer AND status = 'active'`, office)
}

// EmployeesNamed gives members of staff by name, also those who left.
func EmployeesNamed(ctx context.Context, q database.Querier, ids []uuid.UUID) ([]coreapi.Named, error) {
	return employeesNamed(ctx, q, `id = ANY($1)`, ids)
}

func employeesNamed(ctx context.Context, q database.Querier, where string, arg any) ([]coreapi.Named, error) {
	rows, err := q.Query(ctx, `SELECT id, first_name || ' ' || last_name FROM organisation.employee WHERE `+where+` ORDER BY 2, 1`, arg)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[coreapi.Named])
}

// EmployeePlace gives the name and the office of a member of staff, also of
// one who left.
func EmployeePlace(ctx context.Context, q database.Querier, id uuid.UUID) (name string, office uuid.UUID, err error) {
	err = q.QueryRow(ctx, `SELECT first_name || ' ' || last_name, office_id FROM organisation.employee WHERE id = $1`, id).Scan(&name, &office)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", office, nil
	}
	return name, office, err
}

// OfficerFor refuses a member of staff who left or who works neither in this
// office nor in one above it.
func OfficerFor(ctx context.Context, q database.Querier, field string, id, office uuid.UUID) error {
	e, err := employee(ctx, q, id)
	if err != nil {
		return err
	}
	if e == nil || e.Status != coreapi.EmployeeStatusActive {
		return httpapi.Wrong(field, "not_found", "this person does not work here")
	}
	if e.Office.Id == office {
		return nil
	}
	above, err := OfficesAbove(ctx, q, office)
	if err == nil && !slices.Contains(above, e.Office.Id) {
		err = httpapi.Wrong(field, "other_office", "this person works in another office")
	}
	return err
}

// TopOffice is the head office.
func TopOffice(ctx context.Context, q database.Querier) (uuid.UUID, error) {
	return store.TopOffice(ctx, q)
}

// RecordNames gives the names of the records of this module among these keys.
func RecordNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `
		SELECT id, name FROM organisation.office WHERE id = ANY($1)
		UNION ALL SELECT id, name FROM organisation.level WHERE id = ANY($1)
		UNION ALL SELECT id, name FROM organisation.fund WHERE id = ANY($1)
		UNION ALL SELECT id, name FROM organisation.payment_type WHERE id = ANY($1)
		UNION ALL SELECT id, first_name || ' ' || last_name FROM organisation.employee WHERE id = ANY($1)`, ids)
}

// OpenOffices gives the keys of all open offices, the first one first.
func OpenOffices(ctx context.Context, q database.Querier) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `SELECT id FROM organisation.office WHERE closed_on IS NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// OfficeWithCode finds an office by its code, or gives nothing.
func OfficeWithCode(ctx context.Context, q database.Querier, code string) (uuid.UUID, error) {
	list, err := OfficesWithCodes(ctx, q, []string{code})
	return list[code], err
}

// OfficesWithCodes finds offices by their codes, in small or capital letters.
func OfficesWithCodes(ctx context.Context, q database.Querier, codes []string) (map[string]uuid.UUID, error) {
	return withCodes(ctx, q, codes, strings.ToUpper, `SELECT external_id, id FROM organisation.office WHERE external_id = ANY($1)`)
}

// EmployeesWithCodes finds members of staff by their codes, also those who
// left.
func EmployeesWithCodes(ctx context.Context, q database.Querier, codes []string) (map[string]uuid.UUID, error) {
	return withCodes(ctx, q, codes, func(code string) string { return code }, `SELECT external_id, id FROM organisation.employee WHERE external_id = ANY($1)`)
}

func withCodes(ctx context.Context, q database.Querier, codes []string, form func(string) string, sql string) (map[string]uuid.UUID, error) {
	written, wanted := map[string][]string{}, []string{}
	for _, c := range codes {
		as := form(strings.TrimSpace(c))
		if written[as] == nil {
			wanted = append(wanted, as)
		}
		if !slices.Contains(written[as], c) {
			written[as] = append(written[as], c)
		}
	}
	rows, err := q.Query(ctx, sql, wanted)
	if err != nil {
		return nil, err
	}
	out := map[string]uuid.UUID{}
	var code string
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&code, &id}, func() error {
		for _, c := range written[code] {
			out[c] = id
		}
		return nil
	})
	return out, err
}

// CountRecords says how many of these offices and members of staff are there.
func CountRecords(ctx context.Context, q database.Querier, ids []uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT (SELECT count(*) FROM organisation.office WHERE id = ANY($1)) + (SELECT count(*) FROM organisation.employee WHERE id = ANY($1))`, ids).Scan(&n)
}

// OfficeCurrency gives the currency of the country where an office is.
func OfficeCurrency(ctx context.Context, q database.Querier, office uuid.UUID) (code string, err error) {
	return code, q.QueryRow(ctx, `SELECT c.base_currency FROM organisation.office o JOIN organisation.country c ON c.code = o.country_code WHERE o.id = $1`, office).Scan(&code)
}
