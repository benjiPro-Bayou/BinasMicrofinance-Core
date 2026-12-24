package products

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
)

// Every kind of record here is described by its fields. The description
// checks what comes in, draws the form on the screen and writes the audit
// trail, so a new field is written down once.
type field = coreapi.ItemField

type option func(f *field)

func with(name, label string, kind coreapi.ItemFieldType, options []option) field {
	f := field{Name: name, Label: label, Type: kind}
	for _, o := range options {
		o(&f)
	}
	return f
}

func text(name, label string, longest int, o ...option) field {
	return with(name, label, coreapi.FieldText, append(o, func(f *field) { f.Longest = &longest }))
}
func number(name, label string, least, most int, o ...option) field {
	return with(name, label, coreapi.FieldNumber, append([]option{between(fmt.Sprint(least), fmt.Sprint(most))}, o...))
}
func amount(name, label string, o ...option) field {
	return with(name, label, coreapi.FieldAmount, append([]option{between("0", "999999999999999")}, o...))
}
func percent(name, label string, o ...option) field {
	return with(name, label, coreapi.FieldPercent, append([]option{between("0", "1000")}, o...))
}
func yesNo(name, label string, o ...option) field {
	return with(name, label, coreapi.FieldYesNo, o)
}
func dated(name, label string, o ...option) field {
	return with(name, label, coreapi.FieldDate, o)
}
func item(name, label, kind string, o ...option) field {
	return with(name, label, coreapi.FieldItem, append(o, func(f *field) { f.Of = &kind }))
}
func items(name, label, kind string, o ...option) field {
	return with(name, label, coreapi.FieldItems, append(o, func(f *field) { f.Of = &kind }))
}
func account(name, label string, kinds []coreapi.LedgerKind, o ...option) field {
	return with(name, label, coreapi.FieldAccount, append(o, func(f *field) { f.Accounts = &kinds }))
}
func rows(name, label string, most int, columns []field, o ...option) field {
	return with(name, label, coreapi.FieldRows, append(o, func(f *field) { f.Fields, f.Longest = &columns, &most }))
}

// choice takes "value: Name" pairs. The first one starts a new form.
func choice(name, label string, options []string, o ...option) field {
	list := make([]coreapi.ItemChoice, len(options))
	for n, x := range options {
		value, words, _ := strings.Cut(x, ": ")
		list[n] = coreapi.ItemChoice{Value: value, Name: words}
	}
	return with(name, label, coreapi.FieldChoice, append([]option{func(f *field) { f.Choices, f.Start = &list, &list[0].Value }}, o...))
}

func must(f *field)                     { yes := true; f.Required = &yes }
func hint(text string) option           { return func(f *field) { f.Hint = &text } }
func start(value string) option         { return func(f *field) { f.Start = &value } }
func between(least, most string) option { return func(f *field) { f.Least, f.Most = &least, &most } }
func when(condition string) option      { return func(f *field) { f.When = &condition } }
func only(condition string) option      { return func(f *field) { f.Only = &condition } }
func currency(o ...option) field {
	return with("currency", "Currency", coreapi.FieldCurrency, append(o, must))
}

// content holds checked values. An empty field is not in it.
type content map[string]any

func (c content) text(name string) string { t, _ := c[name].(string); return t }
func (c content) yes(name string) bool    { t, _ := c[name].(bool); return t }
func (c content) has(name string) bool    { _, there := c[name]; return there }
func (c content) number(name string) int {
	switch n := c[name].(type) {
	case int:
		return n
	case json.Number: // from the database
		i, _ := n.Int64()
		return int(i)
	}
	return 0
}
func (c content) decimal(name string) decimal.Decimal {
	d, _ := decimal.NewFromString(c.text(name))
	return d
}
func (c content) date(name string) day.Date { d, _ := day.Parse(c.text(name)); return d }
func (c content) id(name string) uuid.UUID  { id, _ := uuid.Parse(c.text(name)); return id }
func (c content) ids(name string) (out []uuid.UUID) {
	list, _ := c[name].([]any)
	for _, x := range list {
		t, _ := x.(string)
		if id, err := uuid.Parse(t); err == nil {
			out = append(out, id)
		}
	}
	return out
}
func (c content) rows(name string) (out []content) {
	list, _ := c[name].([]any)
	for _, x := range list {
		switch r := x.(type) {
		case content:
			out = append(out, r)
		case map[string]any:
			out = append(out, r)
		}
	}
	return out
}

// plain reads values again so that numbers stay as they were written.
func plain(in map[string]any) (map[string]any, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	return plainText(b)
}

func plainText(b []byte) (out map[string]any, err error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	return out, d.Decode(&out)
}

// fits says whether the condition of a field, such as "unit=days,weeks", is
// true for the other values next to it.
func (c content) fits(condition *string) bool {
	if condition == nil {
		return true
	}
	name, values, _ := strings.Cut(*condition, "=")
	now := c.text(name)
	if b, isYesNo := c[name].(bool); isYesNo {
		now = fmt.Sprint(b)
	}
	return slices.Contains(strings.Split(values, ","), now)
}

// reader checks values against their fields and looks up what they point to.
type reader struct {
	ctx context.Context
	q   database.Querier
	// draft: required fields may still be empty.
	draft    bool
	self     uuid.UUID
	uses     map[uuid.UUID]bool // other records
	accounts map[uuid.UUID]bool
	places   int // decimals of the currency
	halfEven bool
	code     string
	// on is the day whose versions count. Empty: always the newest one, as in a
	// form.
	on day.Date
	// trying: somebody wants to see a result, also when known results differ.
	trying bool
}

func (r *reader) takes(c money.Currency) {
	r.places, r.code, r.halfEven = c.Decimals(), c.Code(), c.Rounding() == money.HalfEven
}

func newReader(ctx context.Context, q database.Querier, draft bool, self uuid.UUID) *reader {
	return &reader{ctx: ctx, q: q, draft: draft, self: self, uses: map[uuid.UUID]bool{}, accounts: map[uuid.UUID]bool{}, places: 6}
}

func wrong(path, code, message string) error { return httpapi.Wrong(path, code, message) }

func (r *reader) read(path string, fields []field, in map[string]any) (content, error) {
	out := content{}
	for name := range in {
		if !slices.ContainsFunc(fields, func(f field) bool { return f.Name == name }) {
			return nil, wrong(path+name, "field_unknown", "this field does not exist")
		}
	}
	for _, f := range fields {
		if !out.fits(f.When) {
			continue // what cannot be seen is not kept
		}
		v, err := r.value(path+f.Name, f, in[f.Name])
		if err != nil {
			return nil, err
		}
		if v != nil {
			out[f.Name] = v
		} else if f.Required != nil && *f.Required && !r.draft {
			return nil, wrong(path+f.Name, "field_missing", f.Label+" is empty")
		}
	}
	return out, nil
}

func (r *reader) value(path string, f field, v any) (any, error) {
	bad := func(code, message string) (any, error) { return nil, wrong(path, code, message) }
	if f.Type == coreapi.FieldYesNo {
		switch b := v.(type) {
		case nil:
			return false, nil
		case bool:
			return b, nil
		}
		return bad("field_wrong", "this is yes or no")
	}
	if f.Type == coreapi.FieldItems || f.Type == coreapi.FieldRows {
		return r.many(path, f, v)
	}
	var t string
	switch x := v.(type) {
	case nil:
		return nil, nil
	case string:
		t = strings.TrimSpace(x)
	case int:
		t = fmt.Sprint(x)
	case json.Number:
		t = x.String()
	default:
		return bad("field_wrong", "this value cannot be read")
	}
	if t == "" {
		return nil, nil
	}
	if strings.ContainsFunc(t, func(c rune) bool { return unicode.IsControl(c) && c != '\n' || c == unicode.ReplacementChar }) {
		return bad("field_wrong", "this text has signs that cannot be read")
	}
	switch f.Type {
	case coreapi.FieldText, coreapi.FieldLongText, coreapi.FieldHidden:
		if f.Longest != nil && len([]rune(t)) > *f.Longest {
			return bad("text_long", fmt.Sprintf("at most %d signs", *f.Longest))
		}
		return t, nil
	case coreapi.FieldNumber, coreapi.FieldDecimal, coreapi.FieldPercent, coreapi.FieldAmount:
		d, err := money.ParseDecimal(t)
		if err != nil {
			return bad("number_wrong", "this is not a number")
		}
		places := map[coreapi.ItemFieldType]int{coreapi.FieldDecimal: 6, coreapi.FieldPercent: 6, coreapi.FieldAmount: r.places}[f.Type]
		if !d.Equal(d.Truncate(int32(places))) {
			return bad("too_many_decimals", fmt.Sprintf("at most %d digits after the point", places))
		}
		if f.Least != nil && d.LessThan(decimal.RequireFromString(*f.Least)) || f.Most != nil && d.GreaterThan(decimal.RequireFromString(*f.Most)) {
			return bad("out_of_range", fmt.Sprintf("from %s to %s", *f.Least, *f.Most))
		}
		if f.Type == coreapi.FieldNumber {
			return int(d.IntPart()), nil
		}
		return d.String(), nil
	case coreapi.FieldDate:
		d, err := day.Parse(t)
		if err != nil {
			return bad("field_wrong", "this is not a date")
		}
		return d.String(), nil
	case coreapi.FieldChoice:
		if !slices.ContainsFunc(*f.Choices, func(c coreapi.ItemChoice) bool { return c.Value == t }) {
			return bad("field_wrong", "choose one of the list")
		}
		return t, nil
	case coreapi.FieldCurrency:
		find := organisation.ActiveCurrency
		if r.draft { // a draft, or a record that closes
			find = func(ctx context.Context, q database.Querier, _, code string) (money.Currency, error) {
				c, err := organisation.Currency(ctx, q, code)
				if errors.Is(err, money.ErrCurrency) {
					err = wrong(path, "not_found", "add this currency first")
				}
				return c, err
			}
		}
		c, err := find(r.ctx, r.q, path, strings.ToUpper(t))
		if err != nil {
			return nil, err
		}
		r.takes(c)
		return c.Code(), nil
	case coreapi.FieldList:
		values, err := listValues(r.ctx, r.q, *f.Of)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(values, t) {
			return bad("field_wrong", "choose one of the list")
		}
		return t, nil
	}
	id, err := uuid.Parse(t)
	if err != nil {
		return bad("field_wrong", "choose one of the list")
	}
	switch f.Type {
	case coreapi.FieldItem:
		return id.String(), r.use(path, f, id)
	case coreapi.FieldAccount:
		usable, err := ledger.Usable(r.ctx, r.q, id, *f.Accounts)
		if err == nil && !usable {
			err = wrong(path, "account_kind", "choose an active account of the right kind that is no header")
		}
		r.accounts[id] = true
		return id.String(), err
	case coreapi.FieldFund:
		funds, err := organisation.Funds(r.ctx, r.q)
		if err == nil && !slices.ContainsFunc(funds, func(f coreapi.Fund) bool { return f.Id == id }) {
			err = wrong(path, "not_found", "this fund does not exist")
		}
		return id.String(), err
	case coreapi.FieldPaymentType:
		types, err := organisation.PaymentTypes(r.ctx, r.q)
		if err == nil && !slices.ContainsFunc(types, func(p coreapi.PaymentType) bool { return p.Id == id }) {
			err = wrong(path, "not_found", "this payment type does not exist")
		}
		return id.String(), err
	}
	return nil, fmt.Errorf("products: a field of type %s cannot be read", f.Type)
}

func (r *reader) many(path string, f field, v any) (any, error) {
	list, isList := v.([]any)
	if v != nil && !isList {
		return nil, wrong(path, "field_wrong", "this is a list")
	}
	if len(list) == 0 {
		return nil, nil
	}
	if most := 100; len(list) > most || f.Longest != nil && len(list) > *f.Longest {
		return nil, wrong(path, "too_many_rows", "this list is too long")
	}
	out := make([]any, 0, len(list))
	for n, x := range list {
		if f.Type == coreapi.FieldRows {
			row, isRow := x.(map[string]any)
			if !isRow {
				return nil, wrong(path, "field_wrong", "a row cannot be read")
			}
			c, err := r.read(fmt.Sprintf("%s.%d.", path, n), *f.Fields, row)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any(c))
			continue
		}
		t, _ := x.(string)
		id, err := uuid.Parse(t)
		if err != nil {
			return nil, wrong(path, "field_wrong", "choose one of the list")
		}
		if slices.Contains(out, any(id.String())) {
			return nil, wrong(path, "item_twice", "this is there twice")
		}
		if err := r.use(path, f, id); err != nil {
			return nil, err
		}
		out = append(out, id.String())
	}
	return out, nil
}

// use checks that a chosen record is there, of the right kind, and active.
func (r *reader) use(path string, f field, id uuid.UUID) error {
	kind, last, err := latest(r.ctx, r.q, id)
	if err != nil {
		return err
	}
	if last == nil || kind != *f.Of || id == r.self {
		return wrong(path, "not_found", "this record does not exist")
	}
	if last.Status != coreapi.ItemActive && !r.draft {
		return wrong(path, "item_not_active", last.Name+" is not active")
	}
	c := content(last.Content)
	if !c.fits(f.Only) {
		return wrong(path, "item_wrong", last.Name+" is not made for this")
	}
	if code := c.text("currency"); code != "" && r.code != "" && code != r.code {
		return wrong(path, "currency_other", last.Name+" is in another currency")
	}
	r.uses[id] = true
	return nil
}

// words writes the values as people read them, for the second person and the
// audit trail. Keys of records stay, and the caller puts their names there.
func words(fields []field, c content) map[string]string {
	out := map[string]string{}
	for _, f := range fields {
		if f.Type == coreapi.FieldHidden || !c.has(f.Name) {
			continue
		}
		out[f.Label] = inWords(f, c[f.Name])
	}
	return out
}

func inWords(f field, v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "Yes"
		}
		return "No"
	case []any:
		list := make([]string, len(x))
		for n, one := range x {
			if row, isRow := one.(map[string]any); isRow && f.Fields != nil {
				var parts []string
				for _, column := range *f.Fields {
					if value, there := row[column.Name]; there && column.Type != coreapi.FieldHidden {
						parts = append(parts, column.Label+" "+inWords(column, value))
					}
				}
				list[n] = strings.Join(parts, ", ")
				continue
			}
			list[n] = fmt.Sprint(one)
		}
		return strings.Join(list, "; ")
	}
	t := fmt.Sprint(v)
	if f.Choices != nil {
		for _, c := range *f.Choices {
			if c.Value == t {
				return c.Name
			}
		}
	}
	if f.Type == coreapi.FieldPercent {
		t += "%"
	}
	return t
}
