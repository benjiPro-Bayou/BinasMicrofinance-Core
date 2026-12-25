// Package products holds what the institution offers and by which rules:
// products, charges, taxes, credit rules, code lists and extra fields. Each
// record has versions. A version never changes, so a loan or an account can
// keep the one it began with. Every kind is described by its fields.
package products

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/ledger"
	"binascore.local/backend/core/internal/numbers"
	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

func Actions() []action.Definition {
	// A form shows the lists that it can point to.
	see := []action.Name{"organisation.currency.view", "ledger.account.view"}
	with := func(more ...action.Name) []action.Name { return append(more, see...) }
	return []action.Definition{
		{Name: "products.product.view", Kind: action.View, Text: "See loan, savings, deposit and share products", Needs: with("products.price.view", "products.risk.view", "organisation.fund.view", "organisation.payment_type.view")},
		{Name: "products.product.save", Kind: action.Change, Text: "Add and change products"},
		{Name: "products.price.view", Kind: action.View, Text: "See charges, taxes, rates, transfer fees and calculation rules", Needs: see},
		{Name: "products.price.save", Kind: action.Change, Text: "Add and change charges, taxes, rates, transfer fees and calculation rules"},
		{Name: "products.risk.view", Kind: action.View, Text: "See the rules for late loans, provisions and collateral", Needs: with("products.price.view")},
		{Name: "products.risk.save", Kind: action.Change, Text: "Add and change the rules for late loans, provisions and collateral"},
		{Name: "products.calculator.use", Kind: action.View, Text: "Use the loan calculator"},
		{Name: "products.form.view", Kind: action.View, Text: "See code lists, data tables and surveys"},
		{Name: "products.form.save", Kind: action.Change, Text: "Add and change code lists, data tables and surveys"},
	}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var byConstraint = map[string]error{
	"item_name":       httpapi.Wrong("name", "name_used", "another record of this kind has this name"),
	"item_short_name": httpapi.Wrong("short_name", "short_name_used", "another product has this short name"),
	"version_pkey":    record.Changed,
	"item_pkey":       record.Changed,
	"extra_pkey":      record.Changed,
}

var shortName = regexp.MustCompile(`^[A-Z0-9]{2,10}$`)

// lock keeps changes in a row, because one record can depend on another.
func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7310033)`)
	return err
}

// selected reads one version of a record. used_by counts the newest versions,
// still open, that point to it.
const selected = `SELECT i.kind, i.id, i.code, v.name, v.short_name, v.status, v.starts_on, v.version, v.content, v.tested,
	(SELECT count(*) FROM products.uses_item u JOIN products.item o ON o.id = u.item_id AND o.version = u.version
		JOIN products.version ov ON ov.item_id = o.id AND ov.version = o.version WHERE u.used_id = i.id AND ov.status <> 'closed')
	FROM products.item i JOIN products.version v ON v.item_id = i.id `

type stored struct {
	kind string
	coreapi.Item
}

func scan(r pgx.CollectableRow) (s stored, err error) {
	var text, tested []byte
	if err = r.Scan(&s.kind, &s.Id, &s.Code, &s.Name, &s.ShortName, &s.Status, &s.StartsOn, &s.Version, &text, &tested, &s.UsedBy); err != nil {
		return s, err
	}
	if s.Content, err = plainText(text); err != nil || tested == nil {
		return s, err
	}
	d := json.NewDecoder(bytes.NewReader(tested))
	d.UseNumber()
	s.Tested = &coreapi.ItemTested{}
	return s, d.Decode(s.Tested)
}

func collect(ctx context.Context, q database.Querier, rest string, args ...any) ([]stored, error) {
	rows, err := q.Query(ctx, selected+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scan)
}

// latest gives the newest version of a record, or nothing.
func latest(ctx context.Context, q database.Querier, id uuid.UUID) (kind string, _ *coreapi.Item, _ error) {
	found, err := collect(ctx, q, `WHERE i.id = $1 AND v.version = i.version`, id)
	if err != nil || len(found) == 0 {
		return "", nil, err
	}
	return found[0].kind, &found[0].Item, nil
}

// active gives the newest version of all active records of a kind.
func active(ctx context.Context, q database.Querier, kind string) ([]coreapi.Item, error) {
	found, err := collect(ctx, q, `WHERE i.kind = $1 AND v.version = i.version AND v.status = 'active' ORDER BY lower(i.name)`, kind)
	return bare(found), err
}

func bare(found []stored) []coreapi.Item {
	list := make([]coreapi.Item, len(found))
	for n := range found {
		list[n] = found[n].Item
	}
	return list
}

// List gives the newest version of each record of a kind.
func List(ctx context.Context, q database.Querier, group, name string) (out coreapi.ItemList, err error) {
	k := find(group, name)
	if k == nil {
		return out, record.NotFound
	}
	out.Description = k.ItemDescription
	if out.Today, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	found, err := collect(ctx, q, `WHERE i.kind = $1 AND v.version = i.version ORDER BY v.status = 'closed', lower(i.name)`, name)
	if err != nil {
		return out, err
	}
	out.Items = bare(found)
	out.Names, err = names(ctx, q, out.Items)
	return out, err
}

// Read gives a record with all its versions, the newest first.
func Read(ctx context.Context, q database.Querier, group, name string, id uuid.UUID) (out coreapi.ItemFull, err error) {
	k := find(group, name)
	if k == nil {
		return out, record.NotFound
	}
	out.Description = k.ItemDescription
	if out.Today, err = organisation.BusinessDate(ctx, q); err != nil {
		return out, err
	}
	found, err := collect(ctx, q, `WHERE i.id = $1 AND i.kind = $2 ORDER BY v.version DESC LIMIT 200`, id, name)
	if err != nil {
		return out, err
	}
	if len(found) == 0 {
		return out, record.NotFound
	}
	out.Versions = bare(found)
	// The newest version whose day has come. A plan that was replaced before
	// its day never begins.
	for n := range out.Versions {
		if v := &out.Versions[n]; !out.Today.Before(v.StartsOn) {
			if v.Status != coreapi.ItemDraft {
				out.InUse = &v.Version
			}
			break
		}
	}
	out.Names, err = names(ctx, q, out.Versions)
	return out, err
}

var key = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// names gives the names of everything the versions point to.
func names(ctx context.Context, q database.Querier, versions any) (map[string]string, error) {
	text, err := json.Marshal(versions)
	if err != nil {
		return nil, err
	}
	seen := map[uuid.UUID]bool{}
	var ids []uuid.UUID
	for _, k := range key.FindAllString(string(text), -1) {
		if id := uuid.MustParse(k); !seen[id] {
			seen[id], ids = true, append(ids, id)
		}
	}
	out := map[string]string{}
	for _, look := range []func(context.Context, database.Querier, []uuid.UUID) (map[uuid.UUID]string, error){Names, ledger.Names, organisation.RecordNames} {
		found, err := look(ctx, q, ids)
		if err != nil {
			return nil, err
		}
		for id, name := range found {
			out[id.String()] = name
		}
	}
	return out, nil
}

// Names gives the names of the records of this module among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM products.item WHERE id = ANY($1)`, ids)
}

// Try works out a sample account with terms that are not saved yet.
func Try(ctx context.Context, q database.Querier, group, name string, in coreapi.ItemTry) (out coreapi.ItemResult, err error) {
	k := find(group, name)
	if k == nil || k.try == nil {
		return out, record.NotFound
	}
	self := uuid.Nil
	if in.Id != nil {
		self = *in.Id
	}
	r := newReader(ctx, q, false, self)
	r.trying = true
	c, err := r.whole(k, in.Content)
	if err != nil {
		return out, err
	}
	_, out, err = r.sample(k, c, in.Sample)
	return out, err
}

// whole reads and checks the content of a record that is to be active.
func (r *reader) whole(k *kind, in map[string]any) (content, error) {
	in, err := plain(in)
	if err != nil {
		return nil, err
	}
	c, err := r.read("content.", k.fields(), in)
	if err == nil && k.check != nil && !r.draft {
		err = k.check(r, c)
	}
	return c, err
}

func (r *reader) sample(k *kind, c content, in map[string]any) (content, coreapi.ItemResult, error) {
	in, err := plain(in)
	if err != nil {
		return nil, coreapi.ItemResult{}, err
	}
	draft := r.draft
	r.draft = false
	defer func() { r.draft = draft }()
	s, err := r.read("sample.", k.Sample, in)
	if err != nil {
		return nil, coreapi.ItemResult{}, err
	}
	out, err := k.try(r, c, s)
	if out.Rows == nil {
		out.Rows = [][]string{}
	}
	if out.Columns == nil {
		out.Columns = []string{}
	}
	return s, out, err
}

// Save keeps a new version. What is active must be complete, and where there
// is a test, the maker must have seen its result.
func Save(ctx context.Context, tx pgx.Tx, c change.Record, group, name string, id uuid.UUID, in coreapi.ItemInput) (int, error) {
	return save(ctx, tx, c, group, name, id, in, true)
}

func save(ctx context.Context, tx pgx.Tx, c change.Record, group, name string, id uuid.UUID, in coreapi.ItemInput, mustTry bool) (int, error) {
	k := find(group, name)
	if k == nil {
		return 0, record.NotFound
	}
	if in.Kind != nil && *in.Kind != name {
		return 0, httpapi.Wrong("kind", "field_wrong", "this is another kind")
	}
	if err := errors.Join(lock(ctx, tx), record.NewID(id, in.Version)); err != nil {
		return 0, err
	}
	kindBefore, before, err := latest(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	if before != nil && kindBefore != name || before == nil && in.Version > 0 {
		return 0, record.NotFound
	}
	if (before == nil && in.Version != 0) || before != nil && before.Version != in.Version {
		return 0, record.Changed
	}
	if err := record.Texts(map[string]*string{"name": &in.Name}); err != nil {
		return 0, err
	}
	if k.ShortName {
		if in.ShortName == nil {
			return 0, httpapi.Wrong("short_name", "field_missing", "give a short name")
		}
		*in.ShortName = strings.ToUpper(strings.TrimSpace(*in.ShortName))
		if !shortName.MatchString(*in.ShortName) {
			return 0, httpapi.Wrong("short_name", "short_name_form", "a short name has 2 to 10 letters and digits")
		}
	} else {
		in.ShortName = nil
	}
	starts := c.BusinessDate
	if in.StartsOn != nil {
		starts = *in.StartsOn
	}
	if starts.Before(c.BusinessDate) {
		return 0, httpapi.Wrong("starts_on", "date_passed", "a new version begins today or later")
	}
	if before == nil && in.Status == coreapi.ItemClosed {
		return 0, httpapi.Wrong("status", "status_wrong", "a new record is a draft or active")
	}
	if before != nil && before.Status != coreapi.ItemDraft && in.Status == coreapi.ItemDraft {
		return 0, httpapi.Wrong("status", "was_active", "a record that was active cannot be a draft again; close it")
	}

	r := newReader(ctx, tx, in.Status != coreapi.ItemActive, id)
	if name == dataTable {
		if err := keepColumns(ctx, tx, id, before, in.Content); err != nil {
			return 0, err
		}
	}
	now, err := r.whole(k, in.Content)
	if err != nil {
		return 0, err
	}
	if before != nil && before.Status != coreapi.ItemDraft {
		for _, f := range k.stay() {
			if old := content(before.Content); old.has(f.Name) && old[f.Name] != now[f.Name] {
				return 0, httpapi.Wrong("content."+f.Name, "stays", f.Label+" stays as it is; make a new record")
			}
		}
	}
	var tested *coreapi.ItemTested
	if mustTry && k.try != nil && in.Status == coreapi.ItemActive {
		if in.Tested == nil {
			return 0, httpapi.Wrong("tested", "test_first", "try it on a sample account first")
		}
		sample, result, err := r.sample(k, now, in.Tested.Sample)
		if err != nil {
			return 0, err
		}
		if !same(result, in.Tested.Result) {
			return 0, httpapi.Wrong("tested", "test_first", "the terms are not the ones that were tried; try them again")
		}
		tested = &coreapi.ItemTested{Sample: coreapi.ItemContent(sample), Result: result}
	}

	version, err := record.Save(ctx, tx, c, audit.Line{Record: "products." + group, ID: id}, in.Version, byConstraint, func() (*map[string]any, error) {
		_, v, err := latest(ctx, tx, id)
		if err != nil || v == nil {
			return nil, err
		}
		return k.kept(*v), nil
	}, func() error { return write(ctx, tx, c, k, id, in, starts, now, tested, r) })
	if err != nil {
		return 0, err
	}
	return version, stillFits(ctx, tx, id)
}

func write(ctx context.Context, tx pgx.Tx, c change.Record, k *kind, id uuid.UUID, in coreapi.ItemInput, starts coreapi.Day, now content, tested *coreapi.ItemTested, r *reader) error {
	var code *int
	// The number of a product is a part of the account numbers. A type has none.
	if k.Group == GroupProduct && k.Kind != accountType && in.Version == 0 {
		var next int
		if err := tx.QueryRow(ctx, `SELECT coalesce(max(code), 0) + 1 FROM products.item`).Scan(&next); err != nil {
			return err
		}
		if fits, err := numbers.ProductFits(ctx, tx, next); err != nil {
			return err
		} else if !fits {
			return problem("product_codes_used", "account numbers have no room for one more product; give the product part of the account numbers more digits first")
		}
		code = &next
	}
	err := record.Write(ctx, tx, in.Version,
		`INSERT INTO products.item (id, kind, name, short_name, code, version) VALUES ($1, $2, $3, $4, $5, $6::integer + 1)`,
		`UPDATE products.item SET name = $3, short_name = $4, version = version + 1 WHERE id = $1 AND kind = $2 AND $5::integer IS NULL AND version = $6`,
		id, k.Kind, in.Name, in.ShortName, code)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO products.version (item_id, version, name, short_name, status, starts_on, content, tested, change_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, in.Version+1, in.Name, in.ShortName, in.Status, starts, now, tested, c.ID); err != nil {
		return err
	}
	for table, ids := range map[string]map[uuid.UUID]bool{"uses_item (item_id, version, used_id)": r.uses, "uses_account (item_id, version, account_id)": r.accounts} {
		for used := range ids {
			if _, err := tx.Exec(ctx, `INSERT INTO products.`+table+` VALUES ($1, $2, $3)`, id, in.Version+1, used); err != nil {
				return err
			}
		}
	}
	return nil
}

// stay lists the fields that others build on. They never change once the
// record was active.
func (k *kind) stay() (list []field) {
	for _, f := range k.fields() {
		if f.Type == coreapi.FieldCurrency || k.Kind == dataTable && (f.Name == "belongs_to" || f.Name == "many") || k.Kind == collateral && f.Name == "unit" {
			list = append(list, f)
		}
	}
	return list
}

// kept is a version as the second person and the audit trail read it.
func (k *kind) kept(v coreapi.Item) *map[string]any {
	out := map[string]any{"name": v.Name, "status": v.Status, "starts_on": v.StartsOn, "version": v.Version}
	if v.ShortName != nil {
		out["short_name"] = *v.ShortName
	}
	for label, text := range words(k.fields(), content(v.Content)) {
		out[label] = text
	}
	if v.Tested != nil {
		var with, result []string
		for label, text := range words(k.Sample, content(v.Tested.Sample)) {
			with = append(with, label+" "+text)
		}
		slices.Sort(with)
		for _, f := range v.Tested.Result.Facts {
			result = append(result, f.Name+" "+f.Value)
		}
		out["tested_with"], out["test_result"] = strings.Join(with, ", "), strings.Join(result, ", ")
	}
	return &out
}

// same compares two results as they travel.
func same(a, b coreapi.ItemResult) bool {
	x, errX := json.Marshal(a)
	y, errY := json.Marshal(b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}

// stillFits looks at all active records that point to this one. A change may
// not break them, and what is in use cannot close.
func stillFits(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	return fit(ctx, tx, `SELECT item_id, version FROM products.uses_item WHERE used_id = $1`, id)
}

// AccountFits refuses to switch off a ledger account, or to make it something
// else, while an active record books on it.
func AccountFits(ctx context.Context, tx pgx.Tx, account uuid.UUID) error {
	return fit(ctx, tx, `SELECT item_id, version FROM products.uses_account WHERE account_id = $1`, account)
}

func fit(ctx context.Context, tx pgx.Tx, users string, id uuid.UUID) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	list, err := collect(ctx, tx, `WHERE v.version = i.version AND v.status = 'active' AND (i.id, i.version) IN (`+users+`)`, id)
	if err != nil {
		return err
	}
	for _, u := range list {
		_, err := newReader(ctx, tx, false, u.Id).whole(find("", u.kind), u.Content)
		var why httpapi.Problem
		if errors.As(err, &why) {
			return problem("breaks_other", u.Name+" uses this record and would not fit any more: "+why.Message)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// CountActive counts the records of a kind that are in use today, or have a
// start day ahead.
func CountActive(ctx context.Context, q database.Querier, kind string) (n int, err error) {
	if find("", kind) == nil {
		return 0, record.NotFound
	}
	err = q.QueryRow(ctx, `SELECT count(*) FROM products.item i JOIN products.version v ON v.item_id = i.id AND v.version = i.version
		WHERE i.kind = $1 AND v.status = 'active'`, kind).Scan(&n)
	return n, err
}
