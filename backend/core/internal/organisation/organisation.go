// Package organisation owns the institution, its levels and offices, its
// staff, the countries with their rules, the currencies, the holidays and the
// business date.
//
// The forms are the types of the agreement (gen/coreapi). Each Save function
// checks a form completely, so it can also run later, after an approval.
package organisation

import (
	"context"
	"fmt"
	"iter"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/money"
)

var records = []struct{ record, one, many string }{
	{"institution", "the institution", "the institution"},
	{"level", "an office level", "office levels"},
	{"office", "an office", "offices"},
	{"employee", "a member of staff", "staff"},
	{"country", "a country", "countries"},
	{"currency", "a currency", "currencies"},
	{"holiday", "a holiday", "holidays"},
	{"fund", "a money source", "money sources"},
	{"payment_type", "a payment type", "payment types"},
	{"setting", "a setting", "settings"},
}

// Actions of this module for the role matrix.
func Actions() []action.Definition {
	list := []action.Definition{
		{Name: "organisation.office.move", Kind: action.Change, Text: "Move an office to another office from a date"},
		{Name: "organisation.office.close", Kind: action.Change, Text: "Close an office"},
		{Name: "organisation.theme.save", Kind: action.Change, Text: "Change the color and the logo"},
		{Name: "organisation.country_tax.save", Kind: action.Change, Text: "Set tax and pension of a country", Needs: []action.Name{"organisation.country.view"}},
	}
	// What a form offers to choose from.
	needs := map[string][]action.Name{
		"office":   {"organisation.level.view", "organisation.country.view", "organisation.employee.view"},
		"employee": {"organisation.office.view"},
		"holiday":  {"organisation.office.view", "organisation.country.view"},
		"country":  {"organisation.currency.view"},
	}
	for _, r := range records {
		name := "organisation." + r.record
		list = append(list,
			action.Definition{Name: action.Name(name + ".view"), Kind: action.View, Text: "See " + r.many},
			action.Definition{Name: action.Name(name + ".save"), Kind: action.Change, Text: "Add or change " + r.one, Needs: needs[r.record]})
	}
	return list
}

// Records gives the records of this module and what an event about each says.
func Records() iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for _, r := range records {
			if !yield(r.record, "Saved: "+r.one) {
				return
			}
		}
	}
}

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

// NextBusinessDate moves the business date by one day. Only the day end calls
// it, as its last step. It waits until every change that began on the old date
// is saved, and the changes after it wait for the new date.
func NextBusinessDate(ctx context.Context, tx pgx.Tx, c change.Record) error {
	if err := store.HoldBusinessDateAlone(ctx, tx); err != nil {
		return err
	}
	now, err := store.BusinessDate(ctx, tx)
	if err != nil {
		return err
	}
	if now != c.BusinessDate {
		return fmt.Errorf("the business date is %s and not %s", now, c.BusinessDate)
	}
	next := now.Add(1)
	if err := store.MoveBusinessDate(ctx, tx, c.ID, next); err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "organisation.business_date", Old: map[string]any{"date": now}, New: map[string]any{"date": next}})
}

// Currency gives a currency with the decimals and rounding set in the portal.
func Currency(ctx context.Context, q database.Querier, code string) (money.Currency, error) {
	return store.Currency(ctx, q, code)
}

// Start is what the offices of a new database begin with.
type Start struct {
	Name     string `json:"name"`
	Currency struct {
		Code string `json:"code"`
		coreapi.CurrencyInput
	} `json:"currency"`
	Country struct {
		Code string `json:"code"`
		coreapi.CountryInput
	} `json:"country"`
	Levels []struct {
		Name         string `json:"name"`
		HoldsClients bool   `json:"holds_clients"`
	} `json:"levels"`
	HeadOffice struct {
		Name       string `json:"name"`
		ExternalID string `json:"external_id"`
	} `json:"head_office"`
	PaymentTypes []coreapi.PaymentTypeInput `json:"payment_types"`
}

// Install fills an empty database. It runs as the owner of the database, once.
func Install(ctx context.Context, tx pgx.Tx, date day.Date, s Start) error {
	c, err := change.OnServer(ctx, tx, "organisation.institution.install", date, change.Installation)
	if err != nil {
		return err
	}
	if err := store.StartBusinessDate(ctx, tx, c.ID, date); err != nil {
		return err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "organisation.business_date", New: map[string]any{"date": date}}); err != nil {
		return err
	}
	steps := []func() (int, error){
		func() (int, error) { return SaveCurrency(ctx, tx, c, s.Currency.Code, s.Currency.CurrencyInput) },
		func() (int, error) { return SaveCountry(ctx, tx, c, s.Country.Code, s.Country.CountryInput) },
		func() (int, error) {
			return SaveInstitution(ctx, tx, c, coreapi.Institution{Name: s.Name, GroupCurrency: s.Currency.Code})
		},
	}
	var top uuid.UUID
	for i, l := range s.Levels {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if i == 0 {
			top = id
		}
		steps = append(steps, func() (int, error) {
			return SaveLevel(ctx, tx, c, id, coreapi.LevelInput{Name: l.Name, Position: i + 1, HoldsClients: l.HoldsClients})
		})
	}
	office, err := uuid.NewV7()
	if err != nil {
		return err
	}
	steps = append(steps, func() (int, error) {
		return SaveOffice(ctx, tx, c, office, coreapi.OfficeInput{Name: s.HeadOffice.Name, ExternalId: s.HeadOffice.ExternalID,
			LevelId: top, CountryCode: s.Country.Code, OpenedOn: date})
	})
	for _, p := range s.PaymentTypes {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		steps = append(steps, func() (int, error) { return SavePaymentType(ctx, tx, c, id, p) })
	}
	for _, step := range steps {
		if _, err := step(); err != nil {
			return err
		}
	}
	return nil
}
