package organisation

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the servers have no time zones of their own

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation/internal/store"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

func Countries(ctx context.Context, q database.Querier) ([]coreapi.Country, error) {
	return store.Countries(ctx, q)
}

func country(ctx context.Context, q database.Querier, code string) (*coreapi.Country, error) {
	list, err := store.Countries(ctx, q)
	return one(list, err, func(c coreapi.Country) bool { return c.Code == code })
}

var (
	countryCode  = regexp.MustCompile(`^[A-Z]{2}$`)
	languageCode = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})?$`)
	phoneCode    = regexp.MustCompile(`^[1-9][0-9]{0,3}$`)
)

// SaveCountry adds a country or changes its rules. No country is known to the
// program itself.
func SaveCountry(ctx context.Context, tx pgx.Tx, c change.Record, code string, in coreapi.CountryInput) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	if !countryCode.MatchString(code) {
		return 0, httpapi.Wrong("code", "code_form", "a country has a code of two letters")
	}
	if err := texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	if err := checkRules(&in.Rules); err != nil {
		return 0, err
	}
	old, err := country(ctx, tx, code)
	if err != nil {
		return 0, err
	}
	if old != nil && old.Offices > 0 {
		if old.BaseCurrency != in.BaseCurrency {
			return 0, httpapi.Wrong("base_currency", "base_currency_stays", "the base currency of a country with offices stays")
		}
		if in.Status != coreapi.CountryInputStatusActive {
			return 0, httpapi.Wrong("status", "country_in_use", "a country with offices stays active")
		}
	}
	if in.Status == coreapi.CountryInputStatusActive {
		if err := activeCurrency(ctx, tx, "base_currency", in.BaseCurrency); err != nil {
			return 0, err
		}
	} else if b, err := currency(ctx, tx, in.BaseCurrency); err != nil {
		return 0, err
	} else if b == nil {
		return 0, httpapi.Wrong("base_currency", "not_found", "add this currency first")
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.country"}, in.Version,
		func() (*coreapi.Country, error) { return country(ctx, tx, code) },
		func() error { return store.SaveCountry(ctx, tx, c.ID, code, in) })
}

func checkRules(r *coreapi.CountryRules) error {
	if _, err := time.LoadLocation(r.TimeZone); err != nil || r.TimeZone == "" || r.TimeZone == "Local" {
		return httpapi.Wrong("rules.time_zone", "time_zone_unknown", "this time zone does not exist")
	}
	// 2023 has no 29 February, which would be missing in most years.
	if _, err := time.Parse(time.DateOnly, "2023-"+r.YearStart); err != nil {
		return httpapi.Wrong("rules.year_start", "day_wrong", "write month and day, for example 07-08")
	}
	if !phoneCode.MatchString(r.PhoneCode) {
		return httpapi.Wrong("rules.phone_code", "phone_code_wrong", "write the digits only, for example 251")
	}
	if r.PhoneLength < 4 || r.PhoneLength+len(r.PhoneCode) > 15 {
		return httpapi.Wrong("rules.phone_length", "phone_length_wrong", "a phone number has at most 15 digits with its code")
	}
	defaults, seen := 0, map[string]bool{}
	for i := range r.Languages {
		l := &r.Languages[i]
		if err := texts(map[string]*string{item("rules.languages", i, "name"): &l.Name, item("rules.languages", i, "own_name"): &l.OwnName}); err != nil {
			return err
		}
		if !languageCode.MatchString(l.Code) || seen[l.Code] {
			return httpapi.Wrong(item("rules.languages", i, "code"), "language_code_wrong", "each language has its own code, for example am")
		}
		seen[l.Code] = true
		if l.Default {
			defaults++
		}
	}
	if defaults != 1 {
		return httpapi.Wrong("rules.languages", "one_default", "one language is the default")
	}
	names := map[string]bool{}
	for i := range r.IdTypes {
		t := &r.IdTypes[i]
		if err := texts(map[string]*string{item("rules.id_types", i, "name"): &t.Name}); err != nil {
			return err
		}
		if t.Format = strings.TrimSpace(t.Format); names[strings.ToLower(t.Name)] {
			return httpapi.Wrong(item("rules.id_types", i, "name"), "name_used", "each ID type counts once")
		}
		names[strings.ToLower(t.Name)] = true
	}
	for i := range r.AddressLevels {
		if err := texts(map[string]*string{"rules.address_levels": &r.AddressLevels[i]}); err != nil {
			return err
		}
	}
	works := false
	for _, w := range r.WorkingDays {
		works = works || w
	}
	if len(r.WorkingDays) != 7 || !works {
		return httpapi.Wrong("rules.working_days", "no_working_day", "a week has at least one working day")
	}
	return nil
}

func Taxes(ctx context.Context, q database.Querier, code string) ([]coreapi.Tax, error) {
	return store.Taxes(ctx, q, code)
}

// SaveTax sets tax and pension from a date. What has started cannot be
// changed: a correction is a new date.
func SaveTax(ctx context.Context, tx pgx.Tx, c change.Record, code string, from day.Date, in coreapi.Tax) (int, error) {
	if err := store.LockStructure(ctx, tx); err != nil {
		return 0, err
	}
	if old, err := country(ctx, tx, code); err != nil {
		return 0, err
	} else if old == nil {
		return 0, errNotFound
	}
	if in.From != nil && *in.From != from {
		return 0, httpapi.Wrong("from", "field_wrong", "the date in the form is not the one in the address")
	}
	list, err := store.Taxes(ctx, tx, code)
	if err != nil {
		return 0, err
	}
	// The first table may start in the past: there is nothing before it.
	if len(list) > 0 && !c.BusinessDate.Before(from) {
		return 0, httpapi.Wrong("from", "date_too_early", "a change starts after the business date")
	}
	hundred := decimal.NewFromInt(100)
	percent := func(field string, text *string) error {
		d, err := money.ParseDecimal(*text)
		if err != nil || d.IsNegative() || d.GreaterThan(hundred) || d.Exponent() < -6 {
			return httpapi.Wrong(field, "percent_wrong", "write a percentage from 0 to 100")
		}
		*text = d.String()
		return nil
	}
	r := &in.Rules
	for _, p := range []struct {
		field string
		text  *string
	}{{"rules.interest_tax", &r.InterestTax}, {"rules.pension_staff", &r.PensionStaff}, {"rules.pension_company", &r.PensionCompany}} {
		if err := percent(p.field, p.text); err != nil {
			return 0, err
		}
	}
	before := decimal.NewFromInt(-1)
	for i := range r.IncomeBands {
		b := &r.IncomeBands[i]
		above, err := money.ParseDecimal(b.Above)
		if err != nil || !above.GreaterThan(before) || i == 0 && !above.IsZero() {
			return 0, httpapi.Wrong(item("rules.income_bands", i, "above"), "bands_wrong", "the bands start at 0 and go up")
		}
		before, b.Above = above, above.String()
		if err := percent(item("rules.income_bands", i, "rate"), &b.Rate); err != nil {
			return 0, err
		}
	}
	return saved(ctx, tx, c, audit.Line{Record: "organisation.country_tax"}, in.Version, func() (*coreapi.Tax, error) {
		list, err := store.Taxes(ctx, tx, code)
		return one(list, err, func(t coreapi.Tax) bool { return *t.From == from })
	}, func() error { return store.SaveTax(ctx, tx, c.ID, code, from, in) })
}

// phone brings a number into one form, for example +251911234567. It takes
// the number with + or 00 and the code, or in the short form of the country.
func phone(r coreapi.CountryRules, text string) (string, bool) {
	digits := strings.Map(func(s rune) rune {
		if strings.ContainsRune(" -()./", s) {
			return -1
		}
		return s
	}, text)
	digits, abroad := strings.CutPrefix(digits, "+")
	if rest, ok := strings.CutPrefix(digits, "00"); ok && !abroad {
		digits, abroad = rest, true
	}
	if digits == "" || strings.Trim(digits, "0123456789") != "" {
		return "", false
	}
	if !abroad {
		if len(digits) == r.PhoneLength+1 {
			digits = strings.TrimPrefix(digits, "0")
		}
		if len(digits) == r.PhoneLength {
			digits = r.PhoneCode + digits
		}
	}
	if own, ok := strings.CutPrefix(digits, r.PhoneCode); ok {
		return "+" + digits, len(own) == r.PhoneLength
	}
	return "+" + digits, abroad && len(digits) >= 8 && len(digits) <= 15
}

// PhoneIn does the same for everybody who has the rules of a country.
func PhoneIn(r coreapi.CountryRules, text string) (string, bool) { return phone(r, text) }

// PhonesLike gives the numbers that a text can mean, in the form of each
// country, for a search.
func PhonesLike(ctx context.Context, q database.Querier, text string) (list []string, err error) {
	countries, err := store.Countries(ctx, q)
	for _, c := range countries {
		if number, ok := phone(c.Rules, text); ok && !slices.Contains(list, number) {
			list = append(list, number)
		}
	}
	return list, err
}

// CountryOf gives the country of an office with its rules.
func CountryOf(ctx context.Context, q database.Querier, code string) (coreapi.Country, error) {
	c, err := country(ctx, q, code)
	if err != nil {
		return coreapi.Country{}, err
	}
	if c == nil {
		return coreapi.Country{}, errNotFound
	}
	return *c, nil
}

// Languages gives the languages of all active countries by code, and the main
// one: the default of the country where the head office is. Its time zone
// counts for the whole institution.
func Languages(ctx context.Context, q database.Querier) (list []coreapi.Language, main, zone string, err error) {
	countries, err := store.Countries(ctx, q)
	if err != nil {
		return nil, "", "", err
	}
	home, err := store.HomeCountry(ctx, q)
	if err != nil {
		return nil, "", "", err
	}
	known := map[string]bool{}
	for _, c := range countries {
		if c.Status != coreapi.CountryStatusActive && c.Code != home {
			continue
		}
		for _, l := range c.Rules.Languages {
			if c.Code == home && l.Default {
				main, zone = l.Code, c.Rules.TimeZone
			}
			if !known[l.Code] {
				known[l.Code] = true
				list = append(list, l)
			}
		}
	}
	return list, main, zone, nil
}

// Phone brings a phone number into the form +251911234567, with the rules of
// the country where the head office is for a number without a country code.
func Phone(ctx context.Context, q database.Querier, text string) (string, bool, error) {
	home, err := store.HomeCountry(ctx, q)
	if err != nil {
		return "", false, err
	}
	c, err := country(ctx, q, home)
	if err != nil || c == nil {
		return "", false, err
	}
	number, ok := phone(c.Rules, text)
	return number, ok, nil
}

// Home is the code of the country where the institution is.
func Home(ctx context.Context, q database.Querier) (string, error) { return store.HomeCountry(ctx, q) }
