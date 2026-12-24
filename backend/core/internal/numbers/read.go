package numbers

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/record"
)

// List gives one row for each kind of number.
func List(ctx context.Context, q database.Querier, date day.Date) (coreapi.NumberKindList, error) {
	out := coreapi.NumberKindList{}
	for _, k := range kinds {
		full, err := Read(ctx, q, k.kind, date)
		if err != nil {
			return out, err
		}
		out.Items = append(out.Items, full.Row)
	}
	return out, nil
}

// Read gives the formats of one kind and where the fewest numbers are left.
func Read(ctx context.Context, q database.Querier, kind coreapi.NumberKind, date day.Date) (coreapi.NumberKindFull, error) {
	out := coreapi.NumberKindFull{Today: date, Row: coreapi.NumberKindRow{Kind: kind}, Formats: []coreapi.NumberFormat{}}
	var err error
	if out.HighestOfficeCode, err = highestCode(ctx, q); err != nil {
		return out, err
	}
	all, err := formats(ctx, q, kind)
	if err != nil {
		return out, err
	}
	institution, err := organisation.Institution(ctx, q)
	if err != nil {
		return out, err
	}
	countries, err := organisation.Countries(ctx, q)
	if err != nil {
		return out, err
	}
	country := ""
	if len(countries) > 0 {
		country = countries[0].Code
	}
	for _, f := range all {
		e, err := example(f, country, institution.GroupCurrency, date)
		if err != nil {
			return out, err
		}
		out.Formats = append(out.Formats, e)
	}
	if len(all) == 0 {
		return out, nil
	}
	out.Row.Version = all[0].Version
	now := inUse(all, date)
	for n := range all {
		if now == &all[n] {
			out.Row.Now = &out.Formats[n]
		}
	}
	if date.Before(all[0].StartsOn) {
		out.Row.Planned = &out.Formats[0]
	}
	if now == nil {
		return out, nil
	}
	room := coreapi.NumberRoom{Left: largest(*now) - now.First + 1}
	var last int64
	var office *uuid.UUID
	// A receipt starts again each day, so only today counts.
	today := ""
	if now.Running == coreapi.RunningOfficeDay {
		today = date.String()
	}
	err = q.QueryRow(ctx, `SELECT c.last, o.office_id FROM numbers.counter c LEFT JOIN numbers.office_code o ON o.code = c.office_code
		WHERE c.parts = $1 AND ($2 = '' OR c.place LIKE '% ' || $2) ORDER BY c.last DESC LIMIT 1`, partsText(*now), today).Scan(&last, &office)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	if err == nil {
		room.Left = min(room.Left, largest(*now)-last)
	}
	if office != nil {
		names, err := organisation.OfficeNames(ctx, q, []uuid.UUID{*office})
		if err != nil {
			return out, err
		}
		room.Office = &coreapi.Named{Id: *office, Name: names[*office]}
	}
	room.Few = room.Left <= now.Warn
	out.Row.Room = &room
	return out, nil
}

func example(f coreapi.NumberFormatInput, country, currency string, date day.Date) (coreapi.NumberFormat, error) {
	number, err := write(f, values{office: 1, product: 1, company: 1, country: country, currency: currency, date: date, running: f.First})
	return coreapi.NumberFormat{Format: f, Example: number, Shown: show(f, number), Hidden: hide(f, number)}, err
}

// Try tells what is right or wrong with a number that somebody has on paper.
func Try(ctx context.Context, q database.Querier, kind coreapi.NumberKind, text string, date day.Date) (coreapi.NumberTried, error) {
	out := coreapi.NumberTried{Result: coreapi.TriedLength}
	number := clean(text)
	all, err := formats(ctx, q, kind)
	if err != nil {
		return out, err
	}
	f := inUse(all, date)
	if f == nil {
		return out, record.NotFound
	}
	out.Result, err = checked(ctx, q, *f, number)
	for n := 0; n < len(all) && err == nil && out.Result != coreapi.TriedRight; n++ {
		var earlier coreapi.NumberTriedResult
		if earlier, err = checked(ctx, q, all[n], number); earlier == coreapi.TriedRight {
			f, out.Result = &all[n], earlier
		}
	}
	if err != nil {
		return out, err
	}
	found, err := Find(ctx, q, number)
	if err != nil {
		return out, err
	}
	for _, x := range found {
		if x.Kind == kind {
			out.Known = true
			if x.Old {
				out.Result = coreapi.TriedOld
				return out, nil
			}
		}
	}
	if out.Result == coreapi.TriedRight {
		shown, hidden := show(*f, number), hide(*f, number)
		out.Shown, out.Hidden = &shown, &hidden
	}
	return out, nil
}

func checked(ctx context.Context, q database.Querier, f coreapi.NumberFormatInput, number string) (coreapi.NumberTriedResult, error) {
	result, office := try(f, number)
	if result != coreapi.TriedRight || office == 0 {
		return result, nil
	}
	var known bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT FROM numbers.office_code WHERE code = $1)`, office).Scan(&known)
	if !known {
		result = coreapi.TriedPart
	}
	return result, err
}

// Start holds the formats that a new institution begins with. They begin on
// its first day.
type Start map[coreapi.NumberKind]coreapi.NumberFormatInput

// Install gives each office its first code, and each kind of number its format.
func Install(ctx context.Context, tx pgx.Tx, date day.Date, s Start, offices []uuid.UUID) error {
	c, err := change.OnServer(ctx, tx, "numbers.format.install", date, change.Installation)
	if err != nil {
		return err
	}
	for _, k := range kinds {
		f, chosen := s[k.kind]
		if !chosen {
			continue
		}
		f.StartsOn = date
		if _, err := Save(ctx, tx, c, k.kind, f); err != nil {
			return errors.Join(errors.New("start file: number format "+string(k.kind)), err)
		}
	}
	for _, o := range offices {
		if _, err := NextCode(ctx, tx, c, o, nil); err != nil {
			return err
		}
	}
	return nil
}

// ProductFits says whether a product code has room in every number that
// carries one.
func ProductFits(ctx context.Context, q database.Querier, code int) (bool, error) {
	for _, k := range kinds {
		all, err := formats(ctx, q, k.kind)
		if err != nil {
			return false, err
		}
		for _, f := range all[:min(1, len(all))] {
			if length := partLength(f, coreapi.PartProduct); length > 0 && int64(code) >= power(length) {
				return false, nil
			}
		}
	}
	return true, nil
}
