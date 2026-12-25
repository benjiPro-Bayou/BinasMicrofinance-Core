// Package numbers gives the numbers of accounts, clients and receipts. How a
// number is built is a setting. A number is never given twice, and the number
// of an old system still finds its account.
package numbers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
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
	list, err := GiveMany(ctx, tx, c, []Want{w})
	if err != nil {
		return "", err
	}
	return list[0], nil
}

// GiveMany gives numbers to many records in one go. It goes through the
// offices in one order, so that two who do this never wait for each other.
func GiveMany(ctx context.Context, tx pgx.Tx, c change.Record, list []Want) ([]string, error) {
	out, places := make([]string, len(list)), map[Want][]int{}
	for n, w := range list {
		w.Record = uuid.Nil
		places[w] = append(places[w], n)
	}
	order := slices.SortedFunc(maps.Keys(places), func(a, b Want) int {
		if n := strings.Compare(string(a.Kind), string(b.Kind)); n != 0 {
			return n
		}
		return bytes.Compare(a.Office[:], b.Office[:])
	})
	for _, w := range order {
		all, err := formats(ctx, tx, w.Kind)
		if err != nil {
			return nil, err
		}
		f := inUse(all, c.BusinessDate)
		if f == nil {
			return nil, problem("no_number_format", "there is no format for this kind of number yet")
		}
		g := giver{c: c, f: *f, list: list, out: out, left: places[w]}
		if err := g.all(ctx, tx, w); err != nil {
			return nil, err
		}
	}
	return out, nil
}

var errFull = problem("numbers_used_up", "all numbers of this format are used; somebody must give it a new format")

// giver gives numbers to the records of one office.
type giver struct {
	c    change.Record
	f    coreapi.NumberFormatInput
	list []Want
	out  []string
	left []int // the places of those without a number
}

func (g *giver) all(ctx context.Context, tx pgx.Tx, w Want) error {
	v := values{product: w.Product, company: w.Company, country: w.Country, currency: w.Currency, date: g.c.BusinessDate}
	if partLength(g.f, coreapi.PartOffice) == 0 {
		return g.fill(ctx, tx, w.Kind, v)
	}
	codes, err := Codes(ctx, tx, w.Office)
	if err != nil {
		return err
	}
	for _, v.office = range codes {
		if err := g.fill(ctx, tx, w.Kind, v); !errors.Is(err, errFull) {
			return err
		}
	}
	// All numbers of this office are used, or it has no code yet. Work goes on
	// with the next code.
	for {
		if v.office, err = NextCode(ctx, tx, g.c, w.Office, nil); err != nil {
			return err
		}
		before := len(g.left)
		if err := g.fill(ctx, tx, w.Kind, v); !errors.Is(err, errFull) || len(g.left) == before {
			return err
		}
	}
}

// fill gives numbers as long as there are some at this place.
func (g *giver) fill(ctx context.Context, tx pgx.Tx, kind coreapi.NumberKind, v values) error {
	for len(g.left) > 0 {
		first, last, err := count(ctx, tx, g.f, v, len(g.left))
		if err != nil {
			return err
		}
		numbers, records, places := []string{}, []uuid.UUID{}, map[string]int{}
		for v.running = first; v.running <= last; v.running++ {
			number, err := write(g.f, v)
			if err != nil {
				return err
			}
			n := g.left[len(numbers)]
			numbers, records, places[number] = append(numbers, number), append(records, g.list[n].Record), n
		}
		// An old number, or one from an earlier format, can look the same. Then
		// the record takes another one.
		sql, args := `INSERT INTO numbers.given (family, number, kind, record_id, old, change_id)
			SELECT $1, x.number, $2, x.record, false, $3 FROM unnest($4::text[], $5::uuid[]) x(number, record) ON CONFLICT DO NOTHING RETURNING number`, []any{family(kind), kind, g.c.ID, numbers, records}
		if kind == coreapi.NumberReceipt {
			sql, args = `INSERT INTO numbers.receipt (number, change_id) SELECT unnest($1::text[]), $2 ON CONFLICT DO NOTHING RETURNING number`, []any{numbers, g.c.ID}
		}
		rows, err := tx.Query(ctx, sql, args...)
		if err != nil {
			return err
		}
		if numbers, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		for _, number := range numbers {
			g.out[places[number]] = number
		}
		g.left = slices.DeleteFunc(slices.Clone(g.left), func(n int) bool { return g.out[n] != "" })
	}
	return nil
}

// count takes the next running numbers at their place: as many as wanted, or
// fewer when no more are left.
func count(ctx context.Context, tx pgx.Tx, f coreapi.NumberFormatInput, v values, wanted int) (first, last int64, err error) {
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
	for range 2 {
		err = tx.QueryRow(ctx, `UPDATE numbers.counter SET last = least(greatest(last + 1, $3) + $5 - 1, $4) WHERE parts = $1 AND place = $2 AND last < $4
			RETURNING greatest(old.last + 1, $3), new.last`, parts, place, f.First, most, wanted).Scan(&first, &last)
		if !errors.Is(err, pgx.ErrNoRows) {
			return first, last, err
		}
		// The first number at this place. Where the same numbers were counted
		// in another way before, it goes on after them.
		if err := tx.QueryRow(ctx, `
			SELECT greatest($2, (SELECT max(o.last) + 1 FROM numbers.counter o WHERE $6 AND o.parts = $1 AND o.last < $3
				AND ($4::int IS NULL OR o.office_code IS NULL OR o.office_code = $4) AND ($5::int IS NULL OR o.product_code IS NULL OR o.product_code = $5)))`,
			parts, f.First, most, office, product, f.Running != coreapi.RunningOfficeDay && f.Running != coreapi.RunningCompany).Scan(&first); err != nil {
			return 0, 0, err
		}
		last = min(first+int64(wanted)-1, most)
		done, err := tx.Exec(ctx, `INSERT INTO numbers.counter (parts, place, office_code, product_code, last) VALUES ($1, $2, $3, $4, $5) ON CONFLICT DO NOTHING`, parts, place, office, product, last)
		if err != nil || done.RowsAffected() == 1 {
			return first, last, err
		}
		// Somebody else was faster, or all numbers of this place are used.
	}
	return 0, 0, errFull
}

// family: numbers of accounts are never the same, whatever the kind of
// account. The number of a client may look like the number of an account.
func family(kind coreapi.NumberKind) string {
	if kind == coreapi.NumberClient || kind == coreapi.NumberCompany {
		return "client"
	}
	return "account"
}

// Before is the number that a record had in another system.
type Before struct {
	Kind   coreapi.NumberKind
	Record uuid.UUID
	Number string
	// Apart is for a kind of client that the other system counted apart: a
	// group there can have the same number as a person.
	Apart string
}

// AddOld remembers the numbers that records had in another system. It gives
// what is wrong with each of them, in the same order; those are not kept. Who
// only looks keeps none.
func AddOld(ctx context.Context, tx pgx.Tx, c change.Record, onlyLook bool, list []Before) ([]error, error) {
	out := make([]error, len(list))
	families, numbers, kinds, records := []string{}, []string{}, []string{}, []uuid.UUID{}
	for n, b := range list {
		number := clean(b.Number)
		if len(number) < 1 || len(number) > 34 || !onlyCapital.MatchString(number) {
			out[n] = httpapi.Wrong("number", "number_form", "an old number has 1 to 34 letters and digits")
			continue
		}
		in := b.Apart
		if in == "" {
			in = family(b.Kind)
		}
		families, numbers, kinds, records = append(families, in), append(numbers, number), append(kinds, string(b.Kind)), append(records, b.Record)
	}
	const given = ` FROM unnest($1::text[], $2::text[], $3::text[], $4::uuid[]) x(family, number, kind, record) `
	sql, args := `INSERT INTO numbers.given (family, number, kind, record_id, old, change_id) SELECT x.family, x.number, x.kind, x.record, true, $5`+given+`ON CONFLICT DO NOTHING RETURNING record_id, number`,
		[]any{families, numbers, kinds, records, c.ID}
	if onlyLook {
		sql, args = `SELECT DISTINCT ON (x.family, x.number) x.record, x.number`+given+`WHERE NOT EXISTS (SELECT FROM numbers.given g WHERE g.family = x.family AND g.number = x.number) ORDER BY x.family, x.number`, args[:4]
	}
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	type key struct {
		record uuid.UUID
		number string
	}
	kept := map[key]bool{}
	var k key
	if _, err := pgx.ForEachRow(rows, []any{&k.record, &k.number}, func() error { kept[k] = true; return nil }); err != nil {
		return nil, err
	}
	for n, b := range list {
		if out[n] == nil && !kept[key{b.Record, clean(b.Number)}] {
			out[n] = byConstraint["number_once"]
		}
	}
	return out, nil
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
	list, err := FindAll(ctx, q, []string{number})
	return list[number], err
}

// FindAll does this for many numbers.
func FindAll(ctx context.Context, q database.Querier, numbers []string) (map[string][]Found, error) {
	written, wanted := map[string][]string{}, []string{}
	for _, number := range numbers {
		n := clean(number)
		if written[n] == nil {
			wanted = append(wanted, n)
		}
		if !slices.Contains(written[n], number) {
			written[n] = append(written[n], number)
		}
	}
	rows, err := q.Query(ctx, `SELECT number, kind, record_id, old FROM numbers.given WHERE number = ANY($1) ORDER BY family`, wanted)
	if err != nil {
		return nil, err
	}
	out := map[string][]Found{}
	var number string
	var f Found
	_, err = pgx.ForEachRow(rows, []any{&number, &f.Kind, &f.Record, &f.Old}, func() error {
		for _, text := range written[number] {
			out[text] = append(out[text], f)
		}
		return nil
	})
	return out, err
}

// Same says whether two texts mean the same number.
func Same(a, b string) bool { return clean(a) == clean(b) }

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
