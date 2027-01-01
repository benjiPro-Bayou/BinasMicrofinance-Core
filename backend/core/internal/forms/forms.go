// Package forms keeps what a payer fills in for a service of a partner, and
// checks it before anything goes out.
package forms

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/core/internal/partners"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/record"
)

// Record is the name of a form in the audit trail.
const Record = "menus.form"

func Actions() []action.Definition {
	see := []action.Name{"partners.partner.view", "organisation.country.view"}
	return []action.Definition{
		{Name: "menus.form.view", Kind: action.View, Text: "See the forms for services of partners", Needs: see},
		{Name: "menus.form.save", Kind: action.Change, Text: "Change a form for a service of a partner", Needs: append(see, "menus.form.view")},
	}
}

func wrong(field, code, message string) error { return httpapi.Wrong(field, code, message) }

// Names gives the names of the forms among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM forms.form WHERE id = ANY($1)`, ids)
}

// kept is what a form has besides its name and partner.
type kept struct {
	Titles  coreapi.MenuTexts   `json:"titles"`
	Confirm coreapi.MenuTexts   `json:"confirm"`
	Fields  []coreapi.MenuField `json:"fields"`
}

func read(ctx context.Context, q database.Querier, where string, args ...any) ([]coreapi.MenuForm, error) {
	rows, err := q.Query(ctx, `SELECT id, version, partner_id, name, active, content FROM forms.form `+where, args...)
	if err != nil {
		return nil, err
	}
	var of []uuid.UUID
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (f coreapi.MenuForm, err error) {
		var content []byte
		if err := r.Scan(&f.Id, &f.Version, &f.Partner.Id, &f.Name, &f.Active, &content); err != nil {
			return f, err
		}
		var k kept
		err = json.Unmarshal(content, &k)
		f.Titles, f.Confirm, f.Fields, f.Used = k.Titles, k.Confirm, k.Fields, []coreapi.MenuName{}
		of = append(of, f.Partner.Id)
		return f, err
	})
	if err != nil {
		return nil, err
	}
	names, err := partners.Names(ctx, q, of)
	for n := range list {
		list[n].Partner.Name = names[list[n].Partner.Id]
	}
	return list, err
}

func List(ctx context.Context, q database.Querier) ([]coreapi.MenuForm, error) {
	return read(ctx, q, `ORDER BY lower(name)`)
}

func one(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.MenuForm, error) {
	list, err := read(ctx, q, `WHERE id = $1`, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

func Get(ctx context.Context, q database.Querier, id uuid.UUID) (f coreapi.MenuForm, err error) {
	found, err := one(ctx, q, id)
	if err == nil && found == nil {
		err = record.NotFound
	}
	if err != nil {
		return f, err
	}
	return *found, nil
}

// Of gives the forms that payers of a partner fill in now.
func Of(ctx context.Context, q database.Querier, partner uuid.UUID) ([]coreapi.MenuForm, error) {
	return read(ctx, q, `WHERE partner_id = $1 AND active ORDER BY lower(name)`, partner)
}

// Text is a text in one language, or else in the main one.
func Text(t coreapi.MenuTexts, language, main string) string {
	if t[language] != "" {
		return t[language]
	}
	return t[main]
}

// CheckTexts refuses a text in an unknown language, and one that the main
// language does not have. Empty texts are left out.
func CheckTexts(t *coreapi.MenuTexts, field string, languages []coreapi.Language, main string, needed bool) error {
	clean := coreapi.MenuTexts{}
	for _, code := range slices.Sorted(maps.Keys(*t)) {
		text := strings.TrimSpace((*t)[code])
		if text == "" {
			continue
		}
		if !slices.ContainsFunc(languages, func(l coreapi.Language) bool { return l.Code == code }) {
			return wrong(field, "language_unknown", "no active country has the language "+code)
		}
		if err := record.Texts(map[string]*string{field: &text}); err != nil {
			return err
		}
		clean[code] = text
	}
	if *t = clean; clean[main] == "" && (needed || len(clean) > 0) {
		return wrong(field, "text_main_missing", "the main language needs a text")
	}
	return nil
}

var inBraces = regexp.MustCompile(`\{([^{}]*)\}`)

// check looks at a form before it is saved or tried.
func check(ctx context.Context, q database.Querier, in *coreapi.MenuFormInput) (main string, err error) {
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return "", err
	}
	languages, main, _, err := organisation.Languages(ctx, q)
	if err != nil {
		return "", err
	}
	if err := CheckTexts(&in.Titles, "titles", languages, main, true); err != nil {
		return "", err
	}
	if err := CheckTexts(&in.Confirm, "confirm", languages, main, true); err != nil {
		return "", err
	}
	w, err := partners.Newest(ctx, q, in.PartnerId)
	if errors.Is(err, record.NotFound) {
		return "", wrong("partner_id", "partner_unknown", "there is no such partner")
	}
	if err != nil {
		return "", err
	}
	bills := w.Settings.Bills
	if bills == nil || partners.Service(w.Settings, coreapi.ServiceBill) == nil {
		return "", wrong("partner_id", "form_partner", w.Partner.Name+" takes no bills, so nothing can be filled in for it")
	}
	known, numbers, amounts := map[string]bool{"amount": true}, 0, 0
	for n := range in.Fields {
		f := &in.Fields[n]
		at := func(name string) string { return "fields." + strconv.Itoa(n) + "." + name }
		if known[f.Key] {
			return "", wrong(at("key"), "form_key_used", "another field has this key, or it is the word amount")
		}
		known[f.Key] = true
		if err := CheckTexts(&f.Labels, at("labels"), languages, main, true); err != nil {
			return "", err
		}
		if f.Help != nil {
			if err := CheckTexts(f.Help, at("help"), languages, main, false); err != nil {
				return "", err
			}
		}
		if f.Least != nil && f.Most != nil && *f.Least > *f.Most {
			return "", wrong(at("most"), "form_length", "the shortest is longer than the longest")
		}
		is := func(kinds ...coreapi.MenuFieldKind) bool { return slices.Contains(kinds, f.Kind) }
		switch {
		case !f.Kind.Valid() || !f.Use.Valid():
			return "", wrong(at("kind"), "not_in_list", "this is not one of the choices")
		case is(coreapi.EntryFound) != (f.Use == coreapi.EntersNothing):
			return "", wrong(at("use"), "form_use", "what the partner fills in is only shown")
		case is(coreapi.EntryFound) && (f.Found == nil || !f.Found.Valid()):
			return "", wrong(at("found"), "field_missing", "say what of the bill is shown here")
		case f.Use == coreapi.EntersNumber && !is(coreapi.EntryText, coreapi.EntryDigits, coreapi.EntryPhone), f.Use == coreapi.EntersAmount && !is(coreapi.EntryMoney):
			return "", wrong(at("use"), "form_use", "the number has digits or letters, and the amount is money")
		case is(coreapi.EntryList) && (f.Choices == nil || len(*f.Choices) == 0):
			return "", wrong(at("choices"), "field_missing", "a list needs something to choose")
		case is(coreapi.EntryFixed) && (f.Fixed == nil || strings.TrimSpace(*f.Fixed) == ""):
			return "", wrong(at("fixed"), "field_missing", "write what the partner always gets")
		case f.Use == coreapi.EntersExtra && (f.Theirs == nil || strings.TrimSpace(*f.Theirs) == ""):
			return "", wrong(at("theirs"), "field_missing", "write where this stands at the partner")
		}
		if f.Use == coreapi.EntersExtra {
			*f.Theirs = strings.TrimSpace(*f.Theirs)
			for _, service := range []coreapi.PartnerServiceName{coreapi.ServiceBill, coreapi.ServiceNameCheck} {
				if s := partners.Service(w.Settings, service); s != nil && slices.ContainsFunc(s.Fields, func(x coreapi.PartnerField) bool { return x.Theirs == *f.Theirs }) {
					return "", wrong(at("theirs"), "form_theirs_used", "the settings of the partner fill in this field already")
				}
			}
			for _, x := range in.Fields[:n] {
				if x.Use == coreapi.EntersExtra && *x.Theirs == *f.Theirs {
					return "", wrong(at("theirs"), "form_theirs_used", "another field goes there already")
				}
			}
		}
		if f.Choices != nil {
			values := map[string]bool{}
			for m := range *f.Choices {
				c := &(*f.Choices)[m]
				place := at("choices." + strconv.Itoa(m))
				if err := record.Texts(map[string]*string{place: &c.Value}); err != nil {
					return "", err
				}
				if values[c.Value] {
					return "", wrong(place, "form_choice_twice", "the partner could not tell two of these apart")
				}
				values[c.Value] = true
				if err := CheckTexts(&c.Labels, place, languages, main, true); err != nil {
					return "", err
				}
			}
		}
		if f.Use == coreapi.EntersNumber {
			numbers++
		}
		if f.Use == coreapi.EntersAmount {
			amounts++
		}
	}
	if bills.Arrives == coreapi.BillsOrder {
		return "", wrong("partner_id", "form_orders", "this partner sends its orders itself, so nobody fills in a form")
	}
	if numbers != 1 {
		return "", wrong("fields", "form_number", "one field has the number under which the partner knows the payer")
	}
	if amounts > 1 || amounts == 0 && bills.Arrives == coreapi.BillsNone {
		return "", wrong("fields", "form_amount", "this form needs one field for the amount, because the partner does not say it")
	}
	for _, t := range in.Confirm {
		for _, m := range inBraces.FindAllStringSubmatch(t, -1) {
			if !known[m[1]] {
				return "", wrong("confirm", "form_braces", "no field has the key "+m[1])
			}
		}
	}
	return main, nil
}

// Save adds a form or changes it. A form stays with its partner.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.MenuFormInput) (int, error) {
	if err := record.NewID(id, in.Version); err != nil {
		return 0, err
	}
	if _, err := check(ctx, tx, &in); err != nil {
		return 0, err
	}
	before, err := one(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if before != nil && before.Partner.Id != in.PartnerId {
		return 0, wrong("partner_id", "form_partner_stays", "a form stays with its partner; make another one")
	}
	content, err := json.Marshal(kept{Titles: in.Titles, Confirm: in.Confirm, Fields: in.Fields})
	if err != nil {
		return 0, err
	}
	rules := map[string]error{"form_name": wrong("name", "name_used", "another form has this name"), "form_pkey": record.Changed}
	return record.Save(ctx, tx, c, audit.Line{Record: Record, ID: id}, in.Version, rules, func() (*coreapi.MenuForm, error) { return one(ctx, tx, id) }, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO forms.form (id, partner_id, name, active, content, change_id, version) VALUES ($1, $2, $3, $4, $5, $6, $7 + 1)`,
			`UPDATE forms.form SET name = $3, active = $4, content = $5, change_id = $6, version = version + 1 WHERE id = $1 AND partner_id = $2 AND version = $7`,
			id, in.PartnerId, in.Name, in.Active, content, c.ID)
	})
}

// Filled is a form that passed all checks.
type Filled struct {
	Number string
	Amount string
	Sent   []coreapi.FormSent // for the fields of the partner
}

// Fill checks what was filled in. Every problem names the field "values.<key>",
// and nothing may be left over, so a changed form in an app gets nowhere.
func Fill(ctx context.Context, q database.Querier, f coreapi.MenuForm, language, main string, values coreapi.FormValues) (out Filled, err error) {
	out.Sent = []coreapi.FormSent{}
	known := map[string]bool{}
	for _, x := range f.Fields {
		if x.Kind == coreapi.EntryFound {
			continue
		}
		name, field := Text(x.Labels, language, main), "values."+x.Key
		text := strings.TrimSpace(values[x.Key])
		if x.Kind == coreapi.EntryFixed {
			text = *x.Fixed
		} else {
			known[x.Key] = true
			if text, err = fits(ctx, q, x, field, name, text); err != nil {
				return out, err
			}
		}
		switch x.Use {
		case coreapi.EntersNumber:
			out.Number = text
		case coreapi.EntersAmount:
			out.Amount = text
		case coreapi.EntersExtra:
			if text != "" {
				out.Sent = append(out.Sent, coreapi.FormSent{Name: name, Theirs: *x.Theirs, Value: text})
			}
		}
	}
	for key := range values {
		if !known[key] {
			return out, httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "form_changed", Field: "values", Message: "this form has changed; open it again"}
		}
	}
	return out, nil
}

// fits brings one value in order, or says what is wrong with it.
func fits(ctx context.Context, q database.Querier, x coreapi.MenuField, field, name, text string) (string, error) {
	if text == "" {
		// The biller may say the amount itself, so that is asked for elsewhere.
		if x.Needed && x.Use != coreapi.EntersAmount {
			return "", wrong(field, "field_missing", name+" is missing")
		}
		return "", nil
	}
	if strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }) {
		return "", wrong(field, "field_wrong", name+" has signs that cannot be read")
	}
	form := wrong(field, "form_value", name+" is not in the right form")
	switch x.Kind {
	case coreapi.EntryDigits:
		text = strings.ReplaceAll(text, " ", "")
		if strings.ContainsFunc(text, func(r rune) bool { return r < '0' || r > '9' }) {
			return "", wrong(field, "form_value", name+" has digits only")
		}
	case coreapi.EntryMoney:
		if d, err := money.ParseDecimal(text); err != nil || !d.IsPositive() {
			return "", form
		}
	case coreapi.EntryDate:
		if _, err := day.Parse(text); err != nil {
			return "", form
		}
	case coreapi.EntryPhone:
		number, ok, err := organisation.Phone(ctx, q, text)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", form
		}
		text = number
	case coreapi.EntryList:
		if !slices.ContainsFunc(*x.Choices, func(c struct {
			Labels coreapi.MenuTexts `json:"labels"`
			Value  string            `json:"value"`
		}) bool {
			return c.Value == text
		}) {
			return "", wrong(field, "not_in_list", name+" is not one of the choices")
		}
		return text, nil
	}
	length := len([]rune(text))
	if x.Least != nil && length < *x.Least || x.Most != nil && length > *x.Most {
		how := ""
		switch {
		case x.Least != nil && x.Most != nil && *x.Least == *x.Most:
			how = "exactly " + strconv.Itoa(*x.Least)
		case x.Least != nil && length < *x.Least:
			how = "at least " + strconv.Itoa(*x.Least)
		default:
			how = "at most " + strconv.Itoa(*x.Most)
		}
		return "", wrong(field, "form_value", name+" has "+how+" signs")
	}
	return text, nil
}

// Ask is the question before the yes, with what was filled in.
func Ask(f coreapi.MenuForm, language, main string, values coreapi.FormValues) string {
	return inBraces.ReplaceAllStringFunc(Text(f.Confirm, language, main), func(m string) string {
		key := m[1 : len(m)-1]
		for _, x := range f.Fields {
			if x.Key == key && x.Kind == coreapi.EntryList {
				for _, c := range *x.Choices {
					if c.Value == values[key] {
						return Text(c.Labels, language, main)
					}
				}
			}
			if x.Use == coreapi.EntersAmount && (key == "amount" || key == x.Key) {
				key = x.Key
			}
		}
		if values[key] == "" {
			return "…"
		}
		return values[key]
	})
}

// Try fills in a form that is not saved yet.
func Try(ctx context.Context, q database.Querier, in coreapi.MenuFormTry) (out coreapi.MenuFormTried, err error) {
	main, err := check(ctx, q, &in.Form)
	if err != nil {
		return out, err
	}
	f := coreapi.MenuForm{Titles: in.Form.Titles, Confirm: in.Form.Confirm, Fields: in.Form.Fields}
	filled, err := Fill(ctx, q, f, main, main, in.Values)
	if err != nil {
		return out, err
	}
	out.Confirm, out.Sent = Ask(f, main, main, in.Values), filled.Sent
	return out, nil
}
