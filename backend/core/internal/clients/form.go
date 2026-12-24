package clients

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/mail"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/files"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// places keeps the countries of offices while one piece of work goes on.
type places map[uuid.UUID]coreapi.Country

func (p places) country(ctx context.Context, q database.Querier, office uuid.UUID) (coreapi.Country, error) {
	if c, known := p[office]; known {
		return c, nil
	}
	o, err := organisation.Office(ctx, q, office)
	if err != nil {
		return coreapi.Country{}, err
	}
	p[office], err = organisation.CountryOf(ctx, q, o.CountryCode)
	return p[office], err
}

// form reads what somebody wrote and notes everything that is wrong, so that
// the person sees all of it at once.
type form struct {
	prefix string
	wrong  []coreapi.ClientWrong
	keys   *personal.Keys
	rules  coreapi.ClientRules
	risk   coreapi.RiskRules
	lists  map[string][]string
	// old: the client comes from another system. What is not good enough for a
	// new client, such as a paper that has ended, is taken as it is.
	old bool
	// What was read once counts for all clients of one piece of work.
	offices   map[uuid.UUID]place
	officers  map[[2]uuid.UUID]error
	languages []coreapi.Language
}

// place is an office the way a client needs it.
type place struct {
	country     coreapi.Country
	open, holds bool
}

func newForm(ctx context.Context, q database.Querier, k *personal.Keys) (f form, err error) {
	f.keys = k
	if f.rules, err = Rules(ctx, q); err != nil {
		return f, err
	}
	if f.risk, err = RiskRules(ctx, q); err != nil {
		return f, err
	}
	f.lists, err = products.Choices(ctx, q)
	return f, err
}

// office looks at the office of a client: it is open and holds clients.
func (f *form) office(ctx context.Context, q database.Querier, field string, id uuid.UUID) (country coreapi.Country, ok bool, err error) {
	p, known := f.offices[id]
	if !known {
		o, err := organisation.Office(ctx, q, id)
		if err == nil && o.ClosedOn == nil {
			p.open, p.holds = true, o.HoldsClients
			p.country, err = organisation.CountryOf(ctx, q, o.CountryCode)
		}
		if err != nil && !errors.Is(err, record.NotFound) {
			return country, false, err
		}
		if f.offices == nil {
			f.offices = map[uuid.UUID]place{}
		}
		f.offices[id] = p
	}
	switch {
	case !p.open:
		f.no(field, "office_not_open", "this office does not exist or is closed")
		return country, false, nil
	case !p.holds:
		f.no(field, "office_without_clients", "this office does not hold clients; choose a branch")
	}
	return p.country, true, nil
}

// officer looks whether somebody can look after a client of an office.
func (f *form) officer(ctx context.Context, q database.Querier, staff, office uuid.UUID) error {
	both := [2]uuid.UUID{staff, office}
	wrong, known := f.officers[both]
	if !known {
		wrong = organisation.OfficerFor(ctx, q, "staff_id", staff, office)
		if p := (httpapi.Problem{}); wrong != nil && !errors.As(wrong, &p) {
			return wrong
		}
		if f.officers == nil {
			f.officers = map[[2]uuid.UUID]error{}
		}
		f.officers[both] = wrong
	}
	return f.note(wrong)
}

func (f *form) no(field, code, text string) {
	f.wrong = append(f.wrong, coreapi.ClientWrong{Field: f.prefix + field, Code: code, Text: text})
}

// err gives the first thing that is wrong.
func (f *form) err() error {
	if len(f.wrong) == 0 {
		return nil
	}
	return httpapi.Wrong(f.wrong[0].Field, f.wrong[0].Code, f.wrong[0].Text)
}

// note keeps an error that speaks about a field, and gives back any other.
func (f *form) note(err error) error {
	var p httpapi.Problem
	if errors.As(err, &p) && p.Field != "" {
		f.no(p.Field, p.Code, p.Message)
		return nil
	}
	return err
}

// must reads a text that is needed.
func (f *form) must(field string, t *string) { _ = f.note(record.Texts(map[string]*string{field: t})) }

// may reads a text that can be left out.
func (f *form) may(field string, t **string) {
	if *t != nil && strings.TrimSpace(**t) == "" {
		*t = nil
	}
	if *t != nil {
		text := **t
		f.must(field, &text)
		*t = &text
	}
}

// choice reads a text that comes from a list, if there is such a list. What
// the client had before stays allowed.
func (f *form) choice(field, list string, t **string, had *string) {
	f.may(field, t)
	values, known := f.lists[list]
	if *t == nil || !known || had != nil && *had == **t || slices.Contains(values, **t) {
		return
	}
	f.no(field, "not_in_list", "this is not one of the choices")
}

func (f *form) past(field string, d *day.Date, today day.Date) {
	if d != nil && (today.Before(*d) || d.Before(today.AddMonths(-12*150))) {
		f.no(field, "date_wrong", "this day cannot be right")
	}
}

// who reads a name that is compared with the watch lists.
func (f *form) who(field string, t *string) {
	f.must(field, t)
	if *t != "" && !names.Latin(*t) {
		f.no(field, "name_latin", "write this name in Latin letters; the name in its own letters has a field of its own")
	}
}

// fill brings a form into a client. A client without a version is new.
func (f *form) fill(ctx context.Context, q database.Querier, x facts, in coreapi.ClientInput) error {
	c, had := x.client, x.details
	if (in.Person == nil) == (in.Company == nil) {
		f.no("person", "person_or_company", "a client is either a person or a company")
		return nil
	}
	kind := coreapi.ClientPersonKind
	if in.Company != nil {
		kind = coreapi.ClientCompanyKind
	}
	if c.version == 0 {
		c.kind = kind
	} else if c.kind != kind {
		f.no("person", "kind_stays", "a person stays a person and a company stays a company")
		return nil
	}
	d := details{Language: in.Language, Classification: in.Classification, ExternalID: in.ExternalId}
	f.may("external_id", &d.ExternalID)
	f.choice("classification", "classification", &d.Classification, had.Classification)
	if d.Language != nil && value(d.Language) != value(had.Language) {
		if f.languages == nil {
			var err error
			if f.languages, _, _, err = organisation.Languages(ctx, q); err != nil {
				return err
			}
		}
		if !slices.ContainsFunc(f.languages, func(l coreapi.Language) bool { return l.Code == *d.Language }) {
			f.no("language", "not_in_list", "this is not one of the choices")
		}
	}
	c.local, c.bornOn = nil, nil
	var local *string
	if in.Person != nil {
		p, before := *in.Person, had.Person
		if before == nil {
			before = &coreapi.ClientPerson{}
		}
		f.who("person.first_name", &p.FirstName)
		f.may("person.middle_name", &p.MiddleName)
		f.who("person.last_name", &p.LastName)
		f.may("person.local_name", &p.LocalName)
		f.may("person.public_office", &p.PublicOffice)
		f.choice("person.gender", "gender", &p.Gender, before.Gender)
		f.choice("person.marital_status", "marital_status", &p.MaritalStatus, before.MaritalStatus)
		f.choice("person.education", "education", &p.Education, before.Education)
		f.choice("person.profession", "profession", &p.Profession, before.Profession)
		f.past("person.born_on", &p.BornOn, x.today)
		if !f.old && p.BornOn != before.BornOn && !x.today.Before(p.BornOn) && p.BornOn.YearsTo(x.today) < f.rules.AdultAge {
			f.no("person.born_on", "too_young", fmt.Sprintf("a client is at least %d years old", f.rules.AdultAge))
		}
		if p.EmployeeId != nil && value(before.EmployeeId) != *p.EmployeeId {
			name, _, err := organisation.EmployeePlace(ctx, q, *p.EmployeeId)
			if err != nil {
				return err
			}
			if name == "" {
				f.no("person.employee_id", "not_found", "this person does not work here")
			}
		}
		c.name = strings.Join(strings.Fields(p.FirstName+" "+value(p.MiddleName)+" "+p.LastName), " ")
		c.bornOn, local, d.Person = &p.BornOn, p.LocalName, &p
	} else {
		p, before := *in.Company, had.Company
		if before == nil {
			before = &coreapi.ClientCompany{}
		}
		f.who("company.name", &p.Name)
		f.may("company.local_name", &p.LocalName)
		f.choice("company.legal_form", "legal_form", &p.LegalForm, before.LegalForm)
		f.choice("company.business_line", "business_line", &p.BusinessLine, before.BusinessLine)
		f.past("company.founded_on", p.FoundedOn, x.today)
		c.name, local, d.Company = p.Name, p.LocalName, &p
	}
	if c.normal = names.Normal(c.name); local != nil {
		c.local = ptr(names.Normal(*local))
	}
	if err := f.owners(ctx, q, x, in, &d); err != nil {
		return err
	}
	if in.Family != nil && reflect.DeepEqual(*in.Family, had.Family) {
		d.Family = had.Family // also with a choice that is not in its list any more
	} else {
		f.family(in, &d, x.today)
	}
	f.addresses(in, &d, x.country)
	if in.Work != nil {
		w := *in.Work
		f.may("work.business", &w.Business)
		source := ""
		if had.Work != nil {
			source = value(had.Work.IncomeSource)
		}
		f.choice("work.income_source", "income_source", &w.IncomeSource, &source)
		if w != (coreapi.ClientWork{}) {
			d.Work = &w
		}
	}
	c.details = d
	return f.reachable(ctx, x, in)
}

// owners are the people behind a company.
func (f *form) owners(ctx context.Context, q database.Querier, x facts, in coreapi.ClientInput, d *details) error {
	list := slices.Clone(value(in.Owners))
	if len(list) == 0 {
		return nil
	}
	if in.Company == nil {
		f.no("owners", "only_company", "only a company has owners")
		return nil
	}
	sum, real, seen, linked := decimal.Zero, false, map[uuid.UUID]bool{}, map[int]uuid.UUID{}
	for n := range list {
		o, field := &list[n], fmt.Sprintf("owners.%d.", n)
		f.who(field+"name", &o.Name)
		f.past(field+"born_on", o.BornOn, x.today)
		if seen[o.Id] {
			f.no(field+"id", "row_twice", "this owner is there twice")
		}
		seen[o.Id] = true
		if o.Share != nil {
			share := decimal.RequireFromString(*o.Share)
			sum = sum.Add(share)
			real = real || share.GreaterThanOrEqual(decimal.NewFromInt(int64(f.rules.OwnerShare)))
			if share.IsZero() {
				o.Share = nil
			}
		}
		real = real || o.Controls
		if o.ClientId != nil {
			linked[n] = *o.ClientId
		}
	}
	if sum.GreaterThan(decimal.NewFromInt(100)) {
		f.no("owners", "share_wrong", "all shares together are more than 100 percent")
	}
	if !real {
		f.no("owners", "real_owner_missing", fmt.Sprintf("name the people who own %d percent or more, or who decide", f.rules.OwnerShare))
	}
	if len(linked) > 0 {
		ids := []uuid.UUID{}
		for _, id := range linked {
			ids = append(ids, id)
		}
		known, err := Shorts(ctx, q, ids)
		if err != nil {
			return err
		}
		for n := range list {
			if id, there := linked[n]; there && known[id].Kind != coreapi.ClientPersonKind {
				f.no(fmt.Sprintf("owners.%d.client_id", n), "not_found", "this person is not a client")
			}
		}
	}
	d.Owners = list
	return nil
}

func (f *form) family(in coreapi.ClientInput, d *details, today day.Date) {
	list := slices.Clone(value(in.Family))
	if len(list) > 0 && in.Person == nil {
		f.no("family", "only_person", "only a person has a family")
		return
	}
	for n := range list {
		r, field := &list[n], fmt.Sprintf("family.%d.", n)
		f.must(field+"name", &r.Name)
		relationship := &r.Relationship
		f.choice(field+"relationship", "relationship", &relationship, nil)
		if relationship == nil {
			f.no(field+"relationship", "field_missing", "this field is empty")
		} else {
			r.Relationship = *relationship
		}
		f.choice(field+"gender", "gender", &r.Gender, nil)
		f.choice(field+"education", "education", &r.Education, nil)
		f.choice(field+"profession", "profession", &r.Profession, nil)
		f.choice(field+"marital_status", "marital_status", &r.MaritalStatus, nil)
		f.past(field+"born_on", r.BornOn, today)
	}
	d.Family = list
}

func (f *form) addresses(in coreapi.ClientInput, d *details, country coreapi.Country) {
	list := slices.Clone(value(in.Addresses))
	for n := range list {
		a, field := &list[n], fmt.Sprintf("addresses.%d.", n)
		f.may(field+"street", &a.Street)
		f.may(field+"city", &a.City)
		f.may(field+"postal_code", &a.PostalCode)
		if a.Areas != nil {
			// An area can be left out in the middle, for example the zone in
			// a city.
			areas, some := slices.Clone(*a.Areas), false
			for i := range areas {
				if areas[i] = strings.TrimSpace(areas[i]); areas[i] != "" {
					f.must(fmt.Sprintf("%sareas.%d", field, i), &areas[i])
					some = true
				}
			}
			if a.Areas = nil; some {
				a.Areas = &areas
			}
			if len(areas) > len(country.Rules.AddressLevels) && (a.Country == nil || *a.Country == country.Code) {
				f.no(field+"areas", "too_many", "this country has fewer address levels")
			}
		}
		if a.Areas == nil && a.Street == nil && a.City == nil && a.Latitude == nil {
			f.no(field+"city", "field_missing", "this address is empty")
		}
		if (a.Latitude == nil) != (a.Longitude == nil) || a.Latitude != nil && (outside(*a.Latitude, 90) || outside(*a.Longitude, 180)) {
			f.no(field+"latitude", "place_wrong", "this is not a place on the map")
		}
	}
	d.Addresses = list
}

func outside(degrees string, most int64) bool {
	d, err := decimal.NewFromString(degrees)
	return err != nil || d.Abs().GreaterThan(decimal.NewFromInt(most))
}

// reachable reads phone and email. They are sealed, and a form that does not
// name them leaves them as they are.
func (f *form) reachable(ctx context.Context, x facts, in coreapi.ClientInput) error {
	c := x.client
	if in.Mobile != nil {
		text := strings.TrimSpace(*in.Mobile)
		number, fits := organisation.PhoneIn(x.country.Rules, text)
		search := f.keys.SearchValue(mobilePlace, number)
		switch {
		case text == "":
			c.mobile, c.mobileSearch = nil, nil
		case !fits:
			f.no("mobile", "phone_form", "this is not a phone number")
		case !bytes.Equal(search, c.mobileSearch):
			sealed, err := f.keys.Seal(mobilePlace, c.id.String(), personal.New(number))
			if err != nil {
				return err
			}
			c.mobile, c.mobileSearch = sealed, search
		}
	}
	if in.Email == nil {
		return nil
	}
	text := strings.TrimSpace(*in.Email)
	if text == "" {
		c.email = nil
		return nil
	}
	a, err := mail.ParseAddress(text)
	if err != nil || a.Address != text || !strings.Contains(text[strings.LastIndexByte(text, '@')+1:], ".") {
		f.no("email", "email_form", "this is not an email address")
		return nil
	}
	if c.email != nil {
		old, err := f.keys.Open(ctx, emailPlace, c.id.String(), c.email)
		if err != nil || old.Reveal() == text {
			return err
		}
	}
	c.email, err = f.keys.Seal(emailPlace, c.id.String(), personal.New(text))
	return err
}

// fits compares a number with the form of an ID type: 9 is a digit, A a
// letter, * both, and anything else stands for itself.
func fits(form, number string) bool {
	f, n := []rune(form), []rune(number)
	if len(f) != len(n) {
		return form == ""
	}
	for i, want := range f {
		digit, letter := n[i] >= '0' && n[i] <= '9', unicode.IsLetter(n[i])
		switch want {
		case '9':
			if !digit {
				return false
			}
		case 'A':
			if !letter {
				return false
			}
		case '*':
			if !digit && !letter {
				return false
			}
		default:
			if n[i] != want {
				return false
			}
		}
	}
	return true
}

// plainNumber is the number of a paper without the signs that people write
// between its parts.
func plainNumber(number string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return -1
	}, number)
}

func paperSearch(k *personal.Keys, typ, number string) []byte {
	return k.SearchValue(paperPlace, typ+"\n"+plainNumber(number))
}

// paper reads a paper. old is the one that it changes.
func (f *form) paper(ctx context.Context, q database.Querier, x facts, field string, id uuid.UUID, in coreapi.ClientPaperInput, old *paper) (p paper, err error) {
	p = paper{id: id, addedOn: x.today}
	if old != nil {
		p = *old
		if old.kind != in.Kind {
			f.no(field+"kind", "kind_stays", "a paper stays of its kind; add a new one")
			return p, nil
		}
	}
	p.kind, p.country, p.issuedOn, p.validUntil, p.note, p.files, p.old = in.Kind, in.Country, in.IssuedOn, in.ValidUntil, in.Note, slices.Clone(in.Files), in.Status == coreapi.PaperInputOld
	f.may(field+"note", &p.note)
	if old == nil && p.old {
		f.no(field+"status", "new_is_active", "a new paper is in use")
	}
	f.past(field+"issued_on", p.issuedOn, x.today)
	if p.validUntil != nil && p.issuedOn != nil && p.validUntil.Before(*p.issuedOn) {
		f.no(field+"valid_until", "date_wrong", "this paper ends before it begins")
	} else if !f.old && !p.old && p.over(x.today) && (old == nil || old.validUntil == nil || *old.validUntil != *p.validUntil) {
		f.no(field+"valid_until", "paper_over", "this paper has ended; take one that is still valid")
	}
	if err := f.pictures(ctx, q, field, p); err != nil {
		return p, err
	}
	if p.kind != coreapi.PaperIdentity {
		if value(in.Type) != "" || value(in.Number) != "" {
			f.no(field+"type", "only_identity", "only a paper that proves the identity has a type and a number")
		}
		return p, nil
	}
	typ := strings.TrimSpace(value(in.Type))
	n := slices.IndexFunc(x.country.Rules.IdTypes, func(t coreapi.IdType) bool { return t.Name == typ })
	stays := old != nil && value(old.typ) == typ
	if !stays && (n < 0 || (x.country.Rules.IdTypes[n].NeededFor == coreapi.Companies) != x.company()) {
		f.no(field+"type", "not_in_list", "this is not one of the choices")
		return p, nil
	}
	p.typ = &typ
	if p.country == nil {
		p.country = &x.country.Code
	}
	number := strings.TrimSpace(value(in.Number))
	switch {
	case number == "" && stays && in.Number == nil:
		return p, nil
	case plainNumber(number) == "":
		f.no(field+"number", "field_missing", "this field is empty")
		return p, nil
	case n >= 0 && !fits(x.country.Rules.IdTypes[n].Format, number):
		f.no(field+"number", "number_form", "a number of this paper looks like "+x.country.Rules.IdTypes[n].Format)
		return p, nil
	}
	f.must(field+"number", &number)
	search := paperSearch(f.keys, typ, number)
	if old != nil && bytes.Equal(search, old.numberSearch) {
		return p, nil
	}
	p.numberSearch = search
	p.number, err = f.keys.Seal(paperPlace, id.String(), personal.New(number))
	return p, err
}

// pictures looks at the files: a photo and a signature are one picture.
func (f *form) pictures(ctx context.Context, q database.Querier, field string, p paper) error {
	if len(p.files) == 0 && f.old {
		return nil
	}
	if len(p.files) == 0 {
		f.no(field+"files", "file_missing", "add a photo or a file of this paper")
		return nil
	}
	if p.kind != coreapi.PaperPhoto && p.kind != coreapi.PaperSignature {
		return nil
	}
	known, err := files.Facts(ctx, q, p.files)
	if err != nil {
		return err
	}
	if len(p.files) > 1 || known[p.files[0]].Type == coreapi.FilePDF {
		f.no(field+"files", "one_picture", "this must be one picture")
	}
	return nil
}

// over are clients who never were one here, or are one under another number.
// A closed client still counts: the person comes back with the same papers.
const over = `('rejected', 'withdrawn', 'merged')`

// alikes finds clients who may be the same. A client of another office shows
// only name and number.
func alikes(ctx context.Context, q database.Querier, x facts) ([]coreapi.ClientAlike, error) {
	numbers, countries := [][]byte{}, []string{}
	for _, p := range x.papers {
		if p.numberSearch != nil {
			numbers, countries = append(numbers, p.numberSearch), append(countries, value(p.country))
		}
	}
	rows, err := q.Query(ctx, `
		SELECT c.id, c.number, c.name, c.normal, c.office_id, c.status, s.same FROM (
			SELECT p.client_id AS id, 'paper' AS same FROM clients.paper p JOIN unnest($2::bytea[], $3::text[]) n(search, country) ON p.number_search = n.search AND p.country = n.country
			UNION ALL SELECT id, 'phone' FROM clients.client WHERE mobile_search = $4
			UNION ALL SELECT id, 'birth_and_name' FROM clients.client WHERE born_on = $5 AND (normal OPERATOR(platform.%) $6 OR local_normal = $7) AND kind = $9
			UNION ALL SELECT id, 'name' FROM clients.client WHERE normal = $6 AND (office_id = $8 OR kind = 'company') AND kind = $9
		) s JOIN clients.client c ON c.id = s.id WHERE c.id <> $1 AND c.status NOT IN `+over+` LIMIT 500`,
		x.id, numbers, countries, x.mobileSearch, x.bornOn, x.normal, x.local, x.office, x.kind)
	if err != nil {
		return nil, err
	}
	byID, offices := map[uuid.UUID]*coreapi.ClientAlike{}, map[uuid.UUID]uuid.UUID{}
	var a coreapi.ClientAlike
	var normal string
	var office uuid.UUID
	var same coreapi.ClientAlikeSame
	_, err = pgx.ForEachRow(rows, []any{&a.Id, &a.Number, &a.Name, &normal, &office, &a.Status, &same}, func() error {
		if same == coreapi.SameBirthAndName && names.Alike(x.normal, normal) < 80 {
			return nil
		}
		if byID[a.Id] == nil {
			copied := a
			copied.Same = nil
			byID[a.Id], offices[a.Id] = &copied, office
		}
		if have := byID[a.Id]; !slices.Contains(have.Same, same) {
			have.Same = append(have.Same, same)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	ids := []uuid.UUID{}
	for _, o := range offices {
		ids = append(ids, o)
	}
	placeNames, err := organisation.OfficeNames(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	out := []coreapi.ClientAlike{}
	for id, a := range byID {
		a.Office = placeNames[offices[id]]
		slices.SortFunc(a.Same, func(b, c coreapi.ClientAlikeSame) int { return weight[b] - weight[c] })
		out = append(out, *a)
	}
	slices.SortFunc(out, func(a, b coreapi.ClientAlike) int {
		if n := weight[a.Same[0]] - weight[b.Same[0]]; n != 0 {
			return n
		}
		return strings.Compare(a.Number, b.Number)
	})
	return out[:min(len(out), 50)], nil
}

// weight sorts: the surest sign first.
var weight = map[coreapi.ClientAlikeSame]int{coreapi.SamePaper: 0, coreapi.SamePhone: 1, coreapi.SameBirthAndName: 2, coreapi.SameName: 3}

var errPaperUsed = problem("paper_used", "another client has a paper with this number; look for that client")

func lockPapers(ctx context.Context, tx pgx.Tx, searches [][]byte) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(n) FROM (SELECT DISTINCT hashtextextended(encode(s, 'hex'), 7310043) AS n FROM unnest($1::bytea[]) s ORDER BY 1) x`, searches)
	return err
}

// single refuses a second client with the number of the same paper. Two people
// who send it at the same moment wait for each other.
func single(ctx context.Context, tx pgx.Tx, x facts) error {
	numbers, countries := [][]byte{}, []string{}
	for _, p := range x.papers {
		if p.numberSearch != nil {
			numbers, countries = append(numbers, p.numberSearch), append(countries, value(p.country))
		}
	}
	if len(numbers) == 0 {
		return nil
	}
	if err := lockPapers(ctx, tx, numbers); err != nil {
		return err
	}
	var used bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM clients.paper p JOIN unnest($2::bytea[], $3::text[]) n(search, country) ON p.number_search = n.search AND p.country = n.country
			JOIN clients.client c ON c.id = p.client_id WHERE c.id <> $1 AND c.status NOT IN `+over+`)`, x.id, numbers, countries).Scan(&used); err != nil {
		return err
	}
	if used {
		return errPaperUsed
	}
	return nil
}
