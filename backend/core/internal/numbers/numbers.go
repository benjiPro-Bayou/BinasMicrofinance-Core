// Package numbers gives the numbers of accounts, clients and receipts. How a
// number is built is a setting. A number is never given twice, and the number
// of an old system still finds its account.
package numbers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "numbers.format.view", Kind: action.View, Text: "See how account numbers are built", Needs: []action.Name{"organisation.office.view"}},
		{Name: "numbers.format.save", Kind: action.Change, Text: "Change how new account numbers are built"},
		{Name: "numbers.office_code.view", Kind: action.View, Text: "See the codes of offices in account numbers", Needs: []action.Name{"organisation.office.view"}},
		{Name: "numbers.office_code.add", Kind: action.Change, Text: "Give an office one more code for account numbers"},
	}
}

// kinds in the order of the screen, with their names.
var kinds = []struct {
	kind coreapi.NumberKind
	name string
}{
	{coreapi.NumberSavings, "Savings account"}, {coreapi.NumberLoan, "Loan account"}, {coreapi.NumberShare, "Share account"}, {coreapi.NumberClient, "Client"},
	{coreapi.NumberCompany, "Company"}, {coreapi.NumberVirtual, "Virtual account"}, {coreapi.NumberReceipt, "Receipt"},
}

var byConstraint = map[string]error{
	"format_pkey":      record.Changed,
	"office_code_pkey": httpapi.Wrong("code", "office_code_used", "an office has or had this code; a code is never used again"),
	"number_once":      httpapi.Wrong("number", "number_used", "this number was given already"),
}

// lock keeps changes of formats and office codes in a row.
func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310032)`)
	return err
}

// formats gives all formats of a kind, the newest first.
func formats(ctx context.Context, q database.Querier, kind coreapi.NumberKind) ([]coreapi.NumberFormatInput, error) {
	rows, err := q.Query(ctx, `SELECT format, version FROM numbers.format WHERE kind = $1 ORDER BY version DESC`, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (f coreapi.NumberFormatInput, err error) {
		var text []byte
		var version int
		if err := r.Scan(&text, &version); err != nil {
			return f, err
		}
		err = json.Unmarshal(text, &f)
		f.Version = version
		return f, err
	})
}

// inUse finds the format of a day: the newest that has begun. A plan that was
// replaced before its day never begins.
func inUse(all []coreapi.NumberFormatInput, date day.Date) *coreapi.NumberFormatInput {
	for n := range all {
		if !date.Before(all[n].StartsOn) {
			return &all[n]
		}
	}
	return nil
}

// Save gives a kind of number a new format. Numbers given before stay.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, kind coreapi.NumberKind, in coreapi.NumberFormatInput) (int, error) {
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	n := slices.IndexFunc(kinds, func(k struct {
		kind coreapi.NumberKind
		name string
	}) bool {
		return k.kind == kind
	})
	if n < 0 {
		return 0, record.NotFound
	}
	if in.StartsOn.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("starts_on", "date_passed", "a new format begins today or later")
	}
	highest, err := highestCode(ctx, tx)
	if err != nil {
		return 0, err
	}
	if err := sound(kind, in, highest); err != nil {
		return 0, err
	}
	// The audit trail and the second person read words, not the form.
	type kept struct {
		Name       string   `json:"name"`
		Length     int      `json:"length"`
		Characters string   `json:"characters"`
		Parts      string   `json:"parts"`
		Running    string   `json:"running"`
		First      int64    `json:"first"`
		Check      string   `json:"check"`
		Groups     string   `json:"groups"`
		Hide       string   `json:"hide"`
		Planned    int64    `json:"planned"`
		Warn       int64    `json:"warn"`
		StartsOn   day.Date `json:"starts_on"`
		Version    int      `json:"version"`
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "numbers.format"}, in.Version, byConstraint, func() (*kept, error) {
		all, err := formats(ctx, tx, kind)
		if err != nil || len(all) == 0 {
			return nil, err
		}
		f := all[0]
		return &kept{Name: kinds[n].name, Length: f.Length, Characters: string(f.Characters), Parts: partsText(f), Running: string(f.Running), First: f.First, Check: string(f.Check),
			Groups: strings.Trim(fmt.Sprint(f.Groups), "[]"), Hide: string(f.Hide), Planned: f.Planned, Warn: f.Warn, StartsOn: f.StartsOn, Version: f.Version}, nil
	}, func() error {
		text, err := json.Marshal(in)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO numbers.format (kind, version, starts_on, format, change_id) VALUES ($1, $2, $3, $4, $5)`, kind, in.Version+1, in.StartsOn, text, c.ID)
		return err
	})
}

// partsText says how a number is built. Two formats with the same text can
// make the same numbers, so they count on together.
func partsText(f coreapi.NumberFormatInput) string {
	out := make([]string, len(f.Parts))
	for n, p := range f.Parts {
		out[n] = fmt.Sprintf("%s %d", p.Kind, p.Length)
		if p.Text != nil {
			out[n] += " " + *p.Text
		}
	}
	return strings.Join(out, ", ")
}

// Want says what a new number is for.
type Want struct {
	Kind    coreapi.NumberKind
	Record  uuid.UUID // the account or client; a receipt has none here
	Office  uuid.UUID
	Product int // the code of the product
	Company int // the running number of the company, for a virtual account
	Country string
	// Currency has three letters.
	Currency string
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

// Give gives a new number, in the transaction that makes its record.
func Give(ctx context.Context, tx pgx.Tx, c change.Record, w Want) (string, error) {
	all, err := formats(ctx, tx, w.Kind)
	if err != nil {
		return "", err
	}
	f := inUse(all, c.BusinessDate)
	if f == nil {
		return "", problem("no_number_format", "there is no format for this kind of number yet")
	}
	v := values{product: w.Product, company: w.Company, country: w.Country, currency: w.Currency, date: c.BusinessDate}
	if partLength(*f, coreapi.PartOffice) == 0 {
		return give(ctx, tx, c, *f, w, v)
	}
	codes, err := Codes(ctx, tx, w.Office)
	if err != nil {
		return "", err
	}
	for _, v.office = range codes {
		if number, err := give(ctx, tx, c, *f, w, v); !errors.Is(err, errFull) {
			return number, err
		}
	}
	// All numbers of this office are used, or it has no code yet. Work goes on
	// with the next code.
	if v.office, err = NextCode(ctx, tx, c, w.Office, nil); err != nil {
		return "", err
	}
	return give(ctx, tx, c, *f, w, v)
}

var errFull = problem("numbers_used_up", "all numbers of this format are used; somebody must give it a new format")

func give(ctx context.Context, tx pgx.Tx, c change.Record, f coreapi.NumberFormatInput, w Want, v values) (string, error) {
	for {
		var err error
		if v.running, err = count(ctx, tx, f, v); err != nil {
			return "", err
		}
		number, err := write(f, v)
		if err != nil || w.Kind == coreapi.NumberReceipt {
			return number, err
		}
		done, err := tx.Exec(ctx, `INSERT INTO numbers.given (family, number, kind, record_id, old, change_id) VALUES ($1, $2, $3, $4, false, $5) ON CONFLICT DO NOTHING`,
			family(w.Kind), number, w.Kind, w.Record, c.ID)
		if err != nil || done.RowsAffected() == 1 {
			return number, err
		}
		// An old number, or one from an earlier format, looks the same. Take
		// the next one.
	}
}

// count takes the next running number at its place.
func count(ctx context.Context, tx pgx.Tx, f coreapi.NumberFormatInput, v values) (last int64, err error) {
	place, office, product := "", (*int)(nil), (*int)(nil)
	switch f.Running {
	case coreapi.RunningOffice:
		place, office = fmt.Sprint(v.office), &v.office
	case coreapi.RunningOfficeProduct:
		place, office, product = fmt.Sprint(v.office, v.product), &v.office, &v.product
	case coreapi.RunningOfficeDay:
		place, office = fmt.Sprint(v.office, " ", v.date), &v.office
	case coreapi.RunningCompany:
		place = fmt.Sprint(v.company)
	}
	parts, most := partsText(f), largest(f)
	err = tx.QueryRow(ctx, `UPDATE numbers.counter SET last = greatest(last + 1, $3) WHERE parts = $1 AND place = $2 AND last < $4 RETURNING last`, parts, place, f.First, most).Scan(&last)
	if !errors.Is(err, pgx.ErrNoRows) {
		return last, err
	}
	// The first number at this place. Where the same numbers were counted in
	// another way before, it goes on after them.
	err = tx.QueryRow(ctx, `
		INSERT INTO numbers.counter AS c (parts, place, office_code, product_code, last)
		SELECT $1, $2, $5, $6, greatest($3, (SELECT max(o.last) + 1 FROM numbers.counter o WHERE $7 AND o.parts = $1 AND o.last < $4
			AND ($5::int IS NULL OR o.office_code IS NULL OR o.office_code = $5) AND ($6::int IS NULL OR o.product_code IS NULL OR o.product_code = $6)))
		ON CONFLICT (parts, place) DO UPDATE SET last = greatest(c.last + 1, $3) WHERE c.last < $4 RETURNING last`,
		parts, place, f.First, most, office, product, f.Running != coreapi.RunningOfficeDay && f.Running != coreapi.RunningCompany).Scan(&last)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errFull
	}
	return last, err
}

// family: numbers of accounts are never the same, whatever the kind of
// account. The number of a client may look like the number of an account.
func family(kind coreapi.NumberKind) string {
	if kind == coreapi.NumberClient || kind == coreapi.NumberCompany {
		return "client"
	}
	return "account"
}

// AddOld remembers the number that a record had in another system.
func AddOld(ctx context.Context, tx pgx.Tx, c change.Record, kind coreapi.NumberKind, id uuid.UUID, number string) error {
	number = clean(number)
	if len(number) < 3 || len(number) > 34 || !onlyCapital.MatchString(number) {
		return httpapi.Wrong("number", "number_form", "an old number has 3 to 34 letters and digits")
	}
	done, err := tx.Exec(ctx, `INSERT INTO numbers.given (family, number, kind, record_id, old, change_id) VALUES ($1, $2, $3, $4, true, $5) ON CONFLICT DO NOTHING`, family(kind), number, kind, id, c.ID)
	if err == nil && done.RowsAffected() == 0 {
		return byConstraint["number_once"]
	}
	return err
}

// Found is a record that has the number, now or from an old system.
type Found struct {
	Kind   coreapi.NumberKind
	Record uuid.UUID
	Old    bool
}

// Find finds an account or a client by any number that it ever had. An account
// and a client can have the same one.
func Find(ctx context.Context, q database.Querier, number string) ([]Found, error) {
	rows, err := q.Query(ctx, `SELECT kind, record_id, old FROM numbers.given WHERE number = $1 ORDER BY family`, clean(number))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (f Found, err error) { return f, r.Scan(&f.Kind, &f.Record, &f.Old) })
}

// Old gives the numbers that a record had in other systems.
func Old(ctx context.Context, q database.Querier, id uuid.UUID) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT number FROM numbers.given WHERE record_id = $1 AND old ORDER BY number`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Codes gives the codes of an office, the oldest first.
func Codes(ctx context.Context, q database.Querier, office uuid.UUID) ([]int, error) {
	rows, err := q.Query(ctx, `SELECT code FROM numbers.office_code WHERE office_id = $1 ORDER BY code`, office)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]int{}, rows, pgx.RowTo[int])
}

func highestCode(ctx context.Context, q database.Querier) (code int, err error) {
	return code, q.QueryRow(ctx, `SELECT coalesce(max(code), 0) FROM numbers.office_code`).Scan(&code)
}

// AddCode gives an open office one more code: the wanted one, or the next free
// one.
func AddCode(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, wanted *int) error {
	if err := organisation.OpenOffice(ctx, tx, "office_id", office); err != nil {
		return err
	}
	_, err := NextCode(ctx, tx, c, office, wanted)
	return err
}

// NextCode is the same for an office that was made in this transaction, or
// when the system itself needs the code.
func NextCode(ctx context.Context, tx pgx.Tx, c change.Record, office uuid.UUID, wanted *int) (int, error) {
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	var code int
	if wanted != nil {
		code = *wanted
	} else {
		highest, err := highestCode(ctx, tx)
		if err != nil {
			return 0, err
		}
		code = highest + 1
	}
	for _, k := range kinds {
		all, err := formats(ctx, tx, k.kind)
		if err != nil {
			return 0, err
		}
		for _, f := range all[:min(len(all), 1)] {
			if length := partLength(f, coreapi.PartOffice); length > 0 && int64(code) >= power(length) {
				return 0, httpapi.Wrong("code", "office_code_long", fmt.Sprintf("the office part of the number has only %d digits", length))
			}
		}
	}
	before, err := Codes(ctx, tx, office)
	if err != nil {
		return 0, err
	}
	done, err := tx.Exec(ctx, `INSERT INTO numbers.office_code (code, office_id, change_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, code, office, c.ID)
	if err != nil {
		return 0, err
	}
	if done.RowsAffected() == 0 {
		return 0, byConstraint["office_code_pkey"]
	}
	return code, audit.Changed(ctx, tx, c, audit.Line{Record: "numbers.office_code", ID: office, Office: office,
		Old: coreapi.OfficeNumberCodes{Codes: before}, New: coreapi.OfficeNumberCodes{Codes: append(before[:len(before):len(before)], code)}})
}
