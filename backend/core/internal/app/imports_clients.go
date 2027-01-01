package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/clients"
	"binascore.local/backend/core/internal/groups"
	"binascore.local/backend/core/internal/imports"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/products"
	"binascore.local/backend/core/internal/watch"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
)

// clientFiles are the files with the clients of an old system. Persons come
// first, then companies, whose owners can be among them, then centers, groups
// and their members.
func (a *App) clientFiles() []imports.Kind {
	owner := []string{"Owner", "Owner born on", "Owner country", "Owner share", "Owner decides", "Owner client"}
	return []imports.Kind{
		{Name: "persons", Text: "Persons", Records: "Persons", Right: "clients.client.register", Key: []string{"Number"}, Once: samePerson, Many: many(personOf, nil), Found: countClients,
			Columns: func(ctx context.Context, q database.Querier) ([]imports.Column, error) {
				choice, s, err := clientColumns(ctx, q, false)
				return slices.Concat(s.first, []imports.Column{
					{Name: "First name", Type: coreapi.ImportText, Must: true, Hint: "In Latin letters"},
					{Name: "Middle name", Type: coreapi.ImportText},
					{Name: "Last name", Type: coreapi.ImportText, Must: true, Hint: "In Latin letters"},
					ownColumn,
					{Name: "Born on", Type: coreapi.ImportDate, Must: true},
					choice("Gender", "gender"), {Name: "Citizenship", Type: coreapi.ImportText, Hint: twoLetters},
					choice("Marital status", "marital_status"), choice("Education", "education"), choice("Profession", "profession"),
					{Name: "Public office", Type: coreapi.ImportText, Hint: "The high public office of this person or of a close relative"},
					{Name: "Works here", Type: coreapi.ImportText, Hint: "Code of the member of staff who is this person"},
				}, s.last), err
			}},
		{Name: "companies", Text: "Companies", Records: "Companies", Right: "clients.client.register", Key: []string{"Number"}, Grouped: true, Once: sameCompany, Many: many(companyOf, owner), Found: countClients,
			Columns: func(ctx context.Context, q database.Querier) ([]imports.Column, error) {
				choice, s, err := clientColumns(ctx, q, true)
				return slices.Concat(s.first, []imports.Column{
					{Name: "Name", Type: coreapi.ImportText, Hint: "In Latin letters. A company with several owners has a row for each; only the first one needs more than number and owner"},
					ownColumn, choice("Legal form", "legal_form"), choice("Business line", "business_line"),
					{Name: "Founded on", Type: coreapi.ImportDate},
				}, s.last, []imports.Column{
					{Name: owner[0], Type: coreapi.ImportText, Hint: "Name of a person who really owns or controls the company, in Latin letters"},
					{Name: owner[1], Type: coreapi.ImportDate}, {Name: owner[2], Type: coreapi.ImportText, Hint: twoLetters},
					{Name: owner[3], Type: coreapi.ImportNumber, Hint: "Percent"}, {Name: owner[4], Type: coreapi.ImportYesNo, Hint: "Yes for somebody who decides without a share"},
					{Name: owner[5], Type: coreapi.ImportText, Hint: "Number of the owner, when that person is a client too"},
				}), err
			}},
		{Name: "groups", Text: "Centers and groups", Records: "Centers and groups", Right: "groups.group.save", Key: []string{"Number", "Kind"}, Add: a.addGroup, Found: countClients,
			Columns: fixed(
				numberColumn, imports.Column{Name: "Kind", Type: coreapi.ImportChoice, Must: true, Choices: []string{string(coreapi.ClientGroupKind), string(coreapi.ClientCenterKind)}},
				imports.Column{Name: "Name", Type: coreapi.ImportText, Must: true}, officeColumn, officerColumn,
				imports.Column{Name: "Center", Type: coreapi.ImportText, Hint: "Number of the center of a group. Load the file with the centers first"},
				sinceColumn,
				imports.Column{Name: "Next meeting", Type: coreapi.ImportDate, Hint: "Empty when it does not meet, or a group that meets with its center"},
				imports.Column{Name: "Time", Type: coreapi.ImportText, Hint: "Such as 09:30"},
				imports.Column{Name: "Repeats", Type: coreapi.ImportChoice, Choices: []string{"day", "week", "month"}},
				imports.Column{Name: "Every", Type: coreapi.ImportNumber, Hint: "2 with week is every second week. Empty means 1"},
				imports.Column{Name: "Same weekday", Type: coreapi.ImportYesNo, Hint: "Yes with month: for example every second Wednesday, and not the same date"},
				imports.Column{Name: "Place", Type: coreapi.ImportText})},
		{Name: "members", Text: "Members of groups", Records: "Groups", Right: "groups.member.change", Key: []string{"Group"}, Grouped: true, Add: a.addMembers, Found: countMembers,
			Sums: func(imports.Row) map[string]decimal.Decimal {
				return map[string]decimal.Decimal{"Members": decimal.NewFromInt(1)}
			},
			Once: func(r imports.Row) map[string]string {
				return map[string]string{"Client": strings.ToUpper(r.Values["Client"])}
			},
			Columns: func(ctx context.Context, q database.Querier) ([]imports.Column, error) {
				lists, err := products.Choices(ctx, q)
				return []imports.Column{
					{Name: "Group", Type: coreapi.ImportText, Must: true, Hint: "Number of the group. All members of a group stand in the same file"},
					{Name: "Client", Type: coreapi.ImportText, Must: true, Hint: "Number of the client"},
					{Name: "Since", Type: coreapi.ImportDate, Hint: "Empty means today"},
					choiceOf(lists, "Role", "group_role"),
				}, err
			}},
	}
}

const twoLetters = "Two letters such as ET"

var (
	numberColumn  = imports.Column{Name: "Number", Type: coreapi.ImportText, Must: true, Hint: "The number in the old system. The client is found by it for ever"}
	officeColumn  = imports.Column{Name: "Office", Type: coreapi.ImportText, Must: true, Hint: "Code of the office"}
	officerColumn = imports.Column{Name: "Officer", Type: coreapi.ImportText, Hint: "Code of the member of staff who looks after the client"}
	sinceColumn   = imports.Column{Name: "Since", Type: coreapi.ImportDate, Must: true, Hint: "First day in the old system"}
	ownColumn     = imports.Column{Name: "Name in own letters", Type: coreapi.ImportText}
)

func choiceOf(lists map[string][]string, name, list string) imports.Column {
	if len(lists[list]) == 0 {
		return imports.Column{Name: name, Type: coreapi.ImportText}
	}
	return imports.Column{Name: name, Type: coreapi.ImportChoice, Choices: lists[list]}
}

// papersOf: so many papers a file can have for each client. A company often
// has more than a person.
func papersOf(company bool) []string {
	if company {
		return []string{"ID", "Second ID", "Third ID"}
	}
	return []string{"ID", "Second ID"}
}

// shared are the columns around those that only persons or only companies have.
type shared struct{ first, last []imports.Column }

// clientColumns gives the columns that persons and companies have in common.
// They follow the lists, countries and levels that are set up.
func clientColumns(ctx context.Context, q database.Querier, company bool) (choice func(name, list string) imports.Column, c shared, err error) {
	lists, err := products.Choices(ctx, q)
	if err != nil {
		return nil, c, err
	}
	choice = func(name, list string) imports.Column { return choiceOf(lists, name, list) }
	languages, _, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return nil, c, err
	}
	areas, papers, err := inCountries(ctx, q, company)
	if err != nil {
		return nil, c, err
	}
	rules, err := clients.Rules(ctx, q)
	if err != nil {
		return nil, c, err
	}
	office, since := officeColumn, sinceColumn
	if company { // a further row for another owner has only the number
		office.Must, since.Must = false, false
	}
	c.first = []imports.Column{numberColumn, office}
	add := func(list ...imports.Column) { c.last = append(c.last, list...) }
	language := imports.Column{Name: "Language", Type: coreapi.ImportChoice}
	for _, l := range languages {
		language.Choices = append(language.Choices, l.Name)
	}
	add(choice("Classification", "classification"), language, imports.Column{Name: "Mobile", Type: coreapi.ImportText}, imports.Column{Name: "Email", Type: coreapi.ImportText})
	for _, name := range areas {
		add(imports.Column{Name: name, Type: coreapi.ImportText, Hint: "Address"})
	}
	for _, name := range []string{"City", "Street", "Postal code"} {
		if !slices.ContainsFunc(areas, func(a string) bool { return strings.EqualFold(a, name) }) {
			add(imports.Column{Name: name, Type: coreapi.ImportText})
		}
	}
	add(imports.Column{Name: settlement, Type: coreapi.ImportChoice, Choices: []string{"Town", "Countryside"}, Hint: "Where the client lives, for the report on social results"})
	add(choice("Source of the money", "income_source"), imports.Column{Name: "Business", Type: coreapi.ImportText, Hint: "What the client lives from"},
		imports.Column{Name: "Monthly income", Type: coreapi.ImportNumber}, imports.Column{Name: "Monthly expenses", Type: coreapi.ImportNumber},
		imports.Column{Name: "Much cash", Type: coreapi.ImportYesNo, Hint: "Takes in much cash"})
	for _, name := range papersOf(company) {
		add(imports.Column{Name: name + " type", Type: coreapi.ImportChoice, Choices: papers}, imports.Column{Name: name + " number", Type: coreapi.ImportText},
			imports.Column{Name: name + " country", Type: coreapi.ImportText, Hint: twoLetters + ". Empty means the country of the office"},
			imports.Column{Name: name + " issued on", Type: coreapi.ImportDate}, imports.Column{Name: name + " valid until", Type: coreapi.ImportDate})
	}
	level := imports.Column{Name: "Level", Type: coreapi.ImportChoice, Hint: fmt.Sprintf("The level in the old system. It counts for %d days, until the papers are here too. Empty means the level of what is in this file", rules.OldLevelDays)}
	for _, l := range rules.Levels {
		if !company || l.Company != nil {
			level.Choices = append(level.Choices, l.Name)
		}
	}
	add(officerColumn, since, level, imports.Column{Name: "Data checked on", Type: coreapi.ImportDate, Hint: "Empty means never since the first day"},
		imports.Column{Name: "Not the same as", Type: coreapi.ImportText, Hint: "Numbers of clients who look the same and are somebody else, with a semicolon between them"})
	return choice, c, nil
}

// settlement is the column that says where a client lives.
const settlement = "Town or countryside"

// inCountries gives the address levels and the papers of all countries in use.
func inCountries(ctx context.Context, q database.Querier, company bool) (areas, papers []string, err error) {
	list, err := organisation.Countries(ctx, q)
	for _, c := range list {
		if c.Status != coreapi.CountryStatusActive {
			continue
		}
		for _, name := range c.Rules.AddressLevels {
			if !slices.Contains(areas, name) {
				areas = append(areas, name)
			}
		}
		for _, t := range c.Rules.IdTypes {
			if (t.NeededFor == coreapi.Companies) == company && !slices.Contains(papers, t.Name) {
				papers = append(papers, t.Name)
			}
		}
	}
	return areas, papers, err
}

// samePerson finds in a file who stands there twice under two numbers.
func samePerson(r imports.Row) map[string]string {
	return sameClient(r, false, "Last name", clients.NameKey(r.Values["First name"], r.Values["Middle name"], r.Values["Last name"])+"\n"+r.Values["Born on"])
}

func sameCompany(r imports.Row) map[string]string {
	return sameClient(r, true, "Name", clients.NameKey(r.Values["Name"]))
}

func sameClient(r imports.Row, company bool, column, who string) map[string]string {
	out := map[string]string{}
	if r.Values[column] != "" && r.Values["Not the same as"] == "" {
		out[column] = strings.ToUpper(r.Values["Office"]) + "\n" + who
	}
	for _, name := range papersOf(company) {
		if number := r.Values[name+" number"]; number != "" {
			out[name+" number"] = clients.PaperKey(r.Values[name+" type"], strings.ToUpper(r.Values[name+" country"]), number)
		}
	}
	return out
}

// cells are the rows of one record. They remember which cell each field of
// the form comes from, so that a person reads what is wrong where it stands.
type cells struct {
	rows  []imports.Row
	from  map[string]imports.At
	wrong []imports.At
}

func newCells(rows []imports.Row) *cells { return &cells{rows: rows, from: map[string]imports.At{}} }

// text reads the cell of a field.
func (c *cells) text(row int, field, column string) *string {
	c.from[field] = imports.At{Row: c.rows[row].Number, Problem: httpapi.Problem{Field: column}}
	return c.rows[row].Text(column)
}

func (c *cells) day(row int, field, column string) *day.Date {
	if t := c.text(row, field, column); t != nil {
		d, _ := day.Parse(*t) // checked when the file was read
		return &d
	}
	return nil
}

func (c *cells) capital(row int, field, column string) *string {
	if t := c.text(row, field, column); t != nil {
		up := strings.ToUpper(*t)
		return &up
	}
	return nil
}

func (c *cells) yes(row int, field, column string) *bool {
	if t := c.text(row, field, column); t != nil {
		yes := *t == "yes"
		return &yes
	}
	return nil
}

// code reads the code of something that must be there.
func (c *cells) code(row int, field, column, what string, known map[string]uuid.UUID) *uuid.UUID {
	t := c.text(row, field, column)
	if t == nil {
		return nil
	}
	id, there := known[*t]
	if !there {
		c.say(field, "there is no "+what+" "+*t)
	}
	return &id
}

// say notes what is wrong with a field, at the cell that it comes from.
func (c *cells) say(field, message string) {
	for part := field; part != ""; {
		if at, known := c.from[part]; known {
			at.Message = message
			c.wrong = append(c.wrong, at)
			return
		}
		part = part[:max(0, strings.LastIndexByte(part, '.'))]
	}
	c.wrong = append(c.wrong, imports.At{Row: c.rows[0].Number, Problem: httpapi.Problem{Message: message}})
}

// err gives everything that is wrong, at the cell of the first of it.
func (c *cells) err() error {
	if len(c.wrong) == 0 {
		return nil
	}
	first := c.wrong[0]
	texts := []string{first.Message}
	for _, w := range c.wrong[1:] {
		text := w.Message
		if w.Field != "" {
			text = w.Field + ": " + text
		}
		if w.Row != first.Row {
			text = "row " + strconv.Itoa(w.Row) + ", " + text
		}
		if !slices.Contains(texts, text) {
			texts = append(texts, text)
		}
	}
	first.Message = strings.Join(texts, "; ")
	return first
}

// oldClients is what the rows of one go need to know.
type oldClients struct {
	offices, staff, people map[string]uuid.UUID
	countries              map[string]coreapi.Country
	countryOf              map[uuid.UUID]string
	languages              []coreapi.Language
}

func readOld(ctx context.Context, q database.Querier, records [][]imports.Row) (o oldClients, err error) {
	codes := map[string][]string{}
	for _, rows := range records {
		for _, r := range rows {
			for _, column := range []string{"Office", "Officer", "Works here", "Owner client"} {
				if v := r.Values[column]; v != "" {
					codes[column] = append(codes[column], v)
				}
			}
		}
	}
	if o.offices, err = organisation.OfficesWithCodes(ctx, q, codes["Office"]); err != nil {
		return o, err
	}
	if o.staff, err = organisation.EmployeesWithCodes(ctx, q, slices.Concat(codes["Officer"], codes["Works here"])); err != nil {
		return o, err
	}
	if o.people, err = clients.WithNumbers(ctx, q, codes["Owner client"], coreapi.ClientPersonKind); err != nil {
		return o, err
	}
	ids := []uuid.UUID{}
	for _, id := range o.offices {
		ids = append(ids, id)
	}
	if o.countryOf, err = organisation.CountryCodes(ctx, q, ids); err != nil {
		return o, err
	}
	list, err := organisation.Countries(ctx, q)
	if err != nil {
		return o, err
	}
	o.countries = map[string]coreapi.Country{}
	for _, c := range list {
		o.countries[c.Code] = c
	}
	o.languages, _, _, err = organisation.Languages(ctx, q)
	return o, err
}

// client reads what persons and companies have in common.
func (o oldClients) client(c *cells, company bool) (out clients.Old) {
	r := c.rows[0]
	for _, column := range []string{"Office", "Since"} {
		if r.Values[column] == "" {
			c.wrong = append(c.wrong, imports.At{Row: r.Number, Problem: httpapi.Problem{Field: column, Message: "this is empty"}})
		}
	}
	out.Number, out.Since = *c.text(0, "number", "Number"), value(c.day(0, "since", "Since"))
	out.Looked, out.Level = c.day(0, "looked", "Data checked on"), c.text(0, "level", "Level")
	out.Others = strings.FieldsFunc(r.Values["Not the same as"], func(sign rune) bool { return sign == ';' || sign == ',' || sign == ' ' })
	in := &out.In.Client
	in.ExternalId = c.text(0, "client.external_id", "Number")
	in.OfficeId = value(c.code(0, "client.office_id", "Office", "office with the code", o.offices))
	in.StaffId = c.code(0, "client.staff_id", "Officer", "member of staff with the code", o.staff)
	in.Classification = c.text(0, "client.classification", "Classification")
	in.Mobile, in.Email = c.text(0, "client.mobile", "Mobile"), c.text(0, "client.email", "Email")
	if name := c.text(0, "client.language", "Language"); name != nil {
		for _, l := range o.languages {
			if l.Name == *name {
				in.Language = &l.Code
			}
		}
	}
	address := coreapi.ClientAddress{Type: coreapi.AddressHome, Current: true, City: c.text(0, "client.addresses.0.city", "City"), Street: c.text(0, "client.addresses.0.street", "Street"),
		PostalCode: c.text(0, "client.addresses.0.postal_code", "Postal code")}
	if company {
		address.Type = coreapi.AddressBusiness
	}
	areas := []string{}
	for n, name := range o.countries[o.countryOf[in.OfficeId]].Rules.AddressLevels {
		areas = append(areas, value(c.text(0, fmt.Sprintf("client.addresses.0.areas.%d", n), name)))
	}
	if strings.Join(areas, "") != "" {
		address.Areas = &areas
	}
	if s := c.text(0, "client.addresses.0.settlement", settlement); s != nil {
		where := coreapi.ClientAddressSettlement(strings.ToLower(*s))
		address.Settlement = &where
	}
	if address.Areas != nil || address.City != nil || address.Street != nil || address.Settlement != nil {
		in.Addresses = &[]coreapi.ClientAddress{address}
	}
	in.Work = &coreapi.ClientWork{IncomeSource: c.text(0, "client.work.income_source", "Source of the money"), Business: c.text(0, "client.work.business", "Business"),
		MonthlyIncome: c.text(0, "client.work.monthly_income", "Monthly income"), MonthlyExpenses: c.text(0, "client.work.monthly_expenses", "Monthly expenses"),
		MuchCash: c.yes(0, "client.work.much_cash", "Much cash")}
	out.In.Papers = []coreapi.ClientNewPaper{}
	for _, name := range papersOf(company) {
		field := fmt.Sprintf("papers.%d.paper.", len(out.In.Papers))
		p := coreapi.ClientPaperInput{Kind: coreapi.PaperIdentity, Files: []uuid.UUID{}, Status: coreapi.PaperInputActive, Type: c.text(0, field+"type", name+" type"), Number: c.text(0, field+"number", name+" number"),
			Country: c.capital(0, field+"country", name+" country"), IssuedOn: c.day(0, field+"issued_on", name+" issued on"), ValidUntil: c.day(0, field+"valid_until", name+" valid until")}
		if p.Type == nil && p.Number == nil {
			if p.Country != nil || p.IssuedOn != nil || p.ValidUntil != nil {
				c.say(field+"type", "write also type and number of this paper")
			}
			continue
		}
		out.In.Papers = append(out.In.Papers, coreapi.ClientNewPaper{Id: uuid.Must(uuid.NewV7()), Paper: p})
	}
	return out
}

func personOf(o oldClients, c *cells) clients.Old {
	out := o.client(c, false)
	field := func(name, column string) *string { return c.text(0, "client.person."+name, column) }
	out.In.Client.Person = &coreapi.ClientPerson{FirstName: value(field("first_name", "First name")), MiddleName: field("middle_name", "Middle name"), LastName: value(field("last_name", "Last name")),
		LocalName: field("local_name", ownColumn.Name), BornOn: value(c.day(0, "client.person.born_on", "Born on")), Gender: field("gender", "Gender"),
		Citizenship: c.capital(0, "client.person.citizenship", "Citizenship"), MaritalStatus: field("marital_status", "Marital status"), Education: field("education", "Education"),
		Profession: field("profession", "Profession"), PublicOffice: field("public_office", "Public office"), EmployeeId: c.code(0, "client.person.employee_id", "Works here", "member of staff with the code", o.staff)}
	return out
}

func companyOf(o oldClients, c *cells) clients.Old {
	out := o.client(c, true)
	field := func(name, column string) *string { return c.text(0, "client.company."+name, column) }
	out.In.Client.Company = &coreapi.ClientCompany{Name: value(field("name", "Name")), LocalName: field("local_name", ownColumn.Name), LegalForm: field("legal_form", "Legal form"),
		BusinessLine: field("business_line", "Business line"), FoundedOn: c.day(0, "client.company.founded_on", "Founded on")}
	owners := []coreapi.ClientOwner{}
	c.text(0, "client.owners", "Owner")
	for n := range c.rows {
		at := fmt.Sprintf("client.owners.%d.", len(owners))
		x := coreapi.ClientOwner{Id: uuid.New(), Name: value(c.text(n, at+"name", "Owner")), BornOn: c.day(n, at+"born_on", "Owner born on"), Country: c.capital(n, at+"country", "Owner country"),
			Share: c.text(n, at+"share", "Owner share"), Controls: value(c.yes(n, at+"controls", "Owner decides")), ClientId: c.code(n, at+"client_id", "Owner client", "person with the number", o.people)}
		if x.Name != "" {
			owners = append(owners, x)
		} else if x.BornOn != nil || x.Country != nil || x.Share != nil || x.Controls || x.ClientId != nil {
			c.say(at+"name", "write the name of the owner")
		}
	}
	if len(owners) > 0 {
		out.In.Client.Owners = &owners
	}
	return out
}

// registration is the form of a new client in the agreement. It holds the
// lengths and forms of all fields. To read it takes a moment.
var registration = sync.OnceValues(func() (httpapi.Form, error) { return httpapi.NewForm(coreapi.Spec, "ClientRegistration") })

var groupForm = sync.OnceValues(func() (httpapi.Form, error) { return httpapi.NewForm(coreapi.Spec, "GroupInput") })

func (c *cells) fits(form func() (httpapi.Form, error), in any) error {
	f, err := form()
	if err != nil {
		return err
	}
	wrong, err := f.Check(in)
	for _, p := range wrong {
		c.say(p.Field, p.Message)
	}
	return err
}

// many adds persons or companies. Rows of the same record only have different
// values in some columns.
func many(read func(oldClients, *cells) clients.Old, differs []string) func() imports.Many {
	return func() imports.Many {
		memory := &watch.Memory{}
		return func(ctx context.Context, tx pgx.Tx, i *program.Institution, r change.Record, trial bool, records [][]imports.Row) ([]imports.Made, error) {
			keys, err := i.Keys(ctx)
			if err != nil {
				return nil, err
			}
			o, err := readOld(ctx, tx, records)
			if err != nil {
				return nil, err
			}
			all, list, at := make([]*cells, len(records)), []clients.Old{}, []int{}
			for n, rows := range records {
				c := newCells(rows)
				all[n] = c
				old := read(o, c)
				if err := c.fits(registration, old.In); err != nil {
					return nil, err
				}
				for _, r := range rows[1:] {
					for column, v := range r.Values {
						if !slices.Contains(differs, column) && !strings.EqualFold(v, rows[0].Values[column]) {
							c.wrong = append(c.wrong, imports.At{Row: r.Number, Problem: httpapi.Problem{Field: column, Message: "this is not the same as in row " + strconv.Itoa(rows[0].Number)}})
						}
					}
				}
				if len(c.wrong) == 0 {
					list, at = append(list, old), append(at, n)
				}
			}
			done, err := clients.Bring(ctx, tx, keys, r, memory, trial, list)
			if err != nil {
				return nil, err
			}
			out := make([]imports.Made, len(records))
			for n, d := range done {
				out[at[n]].ID = d.ID
				for _, w := range d.Wrong {
					all[at[n]].say(w.Field, w.Text)
				}
			}
			for n := range out {
				out[n].Err = all[n].err()
			}
			return out, nil
		}
	}
}

func countClients(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
	n, err := clients.Count(ctx, q, a.Records)
	return n, nil, err
}

func countMembers(ctx context.Context, q database.Querier, a imports.Added) (int, map[string]decimal.Decimal, error) {
	n, _, err := countClients(ctx, q, a)
	if err != nil {
		return 0, nil, err
	}
	members, err := groups.CountSince(ctx, q, a.Records, a.Began)
	return n, map[string]decimal.Decimal{"Members": decimal.NewFromInt(int64(members))}, err
}

// note keeps a problem of a form at its cell, and gives back any other error.
func (c *cells) note(err error) error {
	var p httpapi.Problem
	if !errors.As(err, &p) {
		return err
	}
	c.say(p.Field, p.Message)
	return nil
}

func (a *App) addGroup(ctx context.Context, tx pgx.Tx, i *program.Institution, r change.Record, rows []imports.Row) (uuid.UUID, error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	o, err := readOld(ctx, tx, [][]imports.Row{rows})
	if err != nil {
		return uuid.Nil, err
	}
	c := newCells(rows)
	in := coreapi.GroupInput{Kind: coreapi.GroupKind(*c.text(0, "kind", "Kind")), Name: *c.text(0, "name", "Name"), ExternalId: c.text(0, "number", "Number"),
		OfficeId: value(c.code(0, "office_id", "Office", "office with the code", o.offices)), StaffId: c.code(0, "staff_id", "Officer", "member of staff with the code", o.staff)}
	if number := c.text(0, "center_id", "Center"); number != nil {
		centers, err := clients.WithNumbers(ctx, tx, []string{*number}, coreapi.ClientCenterKind)
		if err != nil {
			return uuid.Nil, err
		}
		in.CenterId = c.code(0, "center_id", "Center", "center with the number", centers)
	}
	first, at, place := c.day(0, "schedule.starts_on", "Next meeting"), c.text(0, "schedule.time", "Time"), c.text(0, "schedule.place", "Place")
	repeats, every := c.text(0, "schedule.repeats", "Repeats"), c.text(0, "schedule.every", "Every")
	if weekday := c.yes(0, "schedule.same_weekday", "Same weekday"); first != nil {
		in.Schedule = &coreapi.GroupSchedule{StartsOn: *first, Time: value(at), Repeats: coreapi.GroupScheduleRepeats(value(repeats)), Every: 1, SameWeekday: weekday, Place: place}
		if every != nil {
			in.Schedule.Every, _ = strconv.Atoi(*every) // 0 is refused
		}
	} else if at != nil || repeats != nil || every != nil || weekday != nil || place != nil {
		c.say("schedule.starts_on", "write the day of the next meeting")
	}
	if err := c.fits(groupForm, in); err != nil || len(c.wrong) > 0 {
		return uuid.Nil, errors.Join(err, c.err())
	}
	id, err := uuid.NewV7()
	if err != nil {
		return id, err
	}
	err = c.note(a.groups.Bring(ctx, tx, keys, r, id, *in.ExternalId, *c.day(0, "since", "Since"), in))
	return id, errors.Join(err, c.err())
}

func (a *App) addMembers(ctx context.Context, tx pgx.Tx, i *program.Institution, r change.Record, rows []imports.Row) (uuid.UUID, error) {
	keys, err := i.Keys(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	numbers := []string{}
	for _, r := range rows {
		numbers = append(numbers, r.Values["Client"])
	}
	people, err := clients.WithNumbers(ctx, tx, numbers, coreapi.ClientPersonKind, coreapi.ClientCompanyKind)
	if err != nil {
		return uuid.Nil, err
	}
	group, err := clients.WithNumbers(ctx, tx, []string{rows[0].Values["Group"]}, coreapi.ClientGroupKind)
	if err != nil {
		return uuid.Nil, err
	}
	c, list, roles := newCells(rows), []groups.Member{}, 0
	id := *c.code(0, "group", "Group", "group with the number", group)
	for n := range rows {
		m := groups.Member{Client: *c.code(n, fmt.Sprintf("members.%d", n), "Client", "client with the number", people), Since: r.BusinessDate, Role: c.text(n, fmt.Sprintf("roles.%d", roles), "Role")}
		if d := c.day(n, fmt.Sprintf("since.%d", n), "Since"); d != nil {
			m.Since = *d
		}
		if list = append(list, m); m.Role != nil {
			roles++
		}
	}
	if err := c.err(); err != nil {
		return id, err
	}
	err = c.note(a.groups.BringMembers(ctx, tx, keys, r, id, list))
	return id, errors.Join(err, c.err())
}

func value[T any](p *T) (v T) {
	if p != nil {
		v = *p
	}
	return v
}
