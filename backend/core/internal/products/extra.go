package products

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/record"
)

// Target is a record that can have extra fields.
type Target string

const (
	OfOffice   Target = "office"
	OfEmployee Target = "employee"
	OfClient   Target = "client"
	OfGroup    Target = "group"
	OfCenter   Target = "center"
)

// ClientTable is a data table for clients.
type ClientTable struct {
	coreapi.ExtraTableValues        // without rows
	Kind                     string // all, person or company
	Needed                   bool   // it has a column that must be filled in
}

// ClientTables gives the data tables for clients, for a form.
func ClientTables(ctx context.Context, q database.Querier) (list []ClientTable, err error) {
	tables, err := tablesOf(ctx, q, OfClient)
	if err != nil {
		return nil, err
	}
	for _, t := range tables {
		c := content(t.Content)
		x := ClientTable{Kind: c.text("client_kind"), Needed: !c.yes("many") && slices.ContainsFunc(c.rows("columns"), func(r content) bool { return r.yes("required") }),
			ExtraTableValues: coreapi.ExtraTableValues{Id: t.Id, Name: t.Name, Many: c.yes("many"), Rows: []coreapi.ExtraRowValues{}}}
		if x.Fields, err = extraFields(ctx, q, t); err != nil {
			return nil, err
		}
		list = append(list, x)
	}
	return list, nil
}

// Choices gives the values of the lists that forms of the system use, by the
// key of the list. A list that is closed is not there, and a form then takes
// a free text.
func Choices(ctx context.Context, q database.Querier) (map[string][]string, error) {
	rows, err := q.Query(ctx, `SELECT i.key, v.content FROM products.item i JOIN products.version v ON v.item_id = i.id AND v.version = i.version WHERE i.key IS NOT NULL AND v.status = 'active'`)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	var name string
	var text []byte
	_, err = pgx.ForEachRow(rows, []any{&name, &text}, func() error {
		c, err := plainText(text)
		if err != nil {
			return err
		}
		values := []string{}
		for _, row := range content(c).rows("values") {
			if row.yes("active") {
				values = append(values, row.text("value"))
			}
		}
		out[name] = values
		return nil
	})
	return out, err
}

func checkTable(_ *reader, c content) error {
	columns := c.rows("columns")
	lower := func(r content) string { return strings.ToLower(r.text("name")) }
	if err := twice("content.columns.%d.name", column(columns, lower), "row_twice", "this column is there twice"); err != nil {
		return err
	}
	for n, row := range columns {
		if row.yes("in_list") && c.yes("many") {
			return wrong(fmt.Sprintf("content.columns.%d.in_list", n), "list_one_row", "a list shows only tables with one row for each record")
		}
	}
	return nil
}

// keepColumns gives each column a key that never changes, so its name may.
// Values are kept by the key. The type of a column with a key stays.
func keepColumns(ctx context.Context, tx pgx.Tx, id uuid.UUID, before *coreapi.Item, in map[string]any) error {
	types, last := map[string]string{}, 0
	if before != nil {
		versions, err := collect(ctx, tx, `WHERE i.id = $1`, id)
		if err != nil {
			return err
		}
		for _, v := range versions {
			for _, row := range content(v.Content).rows("columns") {
				types[row.text("key")] = row.text("type")
				var n int
				if _, err := fmt.Sscanf(row.text("key"), "c%d", &n); err == nil {
					last = max(last, n)
				}
			}
		}
	}
	seen := map[string]bool{}
	columns, _ := in["columns"].([]any)
	for n, x := range columns {
		row, isRow := x.(map[string]any)
		if !isRow {
			continue // read refuses it
		}
		k, _ := row["key"].(string)
		if k == "" {
			last++
			row["key"] = fmt.Sprint("c", last)
			continue
		}
		kind, known := types[k]
		if !known || seen[k] {
			return wrong(fmt.Sprintf("content.columns.%d.name", n), "column_unknown", "this column cannot be read; add it again")
		}
		if t, _ := row["type"].(string); t != kind {
			return wrong(fmt.Sprintf("content.columns.%d.type", n), "stays", "the type of a column stays; make a new column")
		}
		seen[k] = true
	}
	return nil
}

// listValues gives the values of a code list that can be chosen.
func listValues(ctx context.Context, q database.Querier, id string) (values []string, err error) {
	key, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}
	kind, v, err := latest(ctx, q, key)
	if err != nil || v == nil || kind != codeList {
		return nil, err
	}
	for _, row := range content(v.Content).rows("values") {
		if row.yes("active") {
			values = append(values, row.text("value"))
		}
	}
	return values, nil
}

// extraFields makes the form of a data table.
func extraFields(ctx context.Context, q database.Querier, t coreapi.Item) ([]field, error) {
	var out []field
	for _, c := range content(t.Content).rows("columns") {
		f := field{Name: c.text("key"), Label: c.text("name")}
		longest, required := 500, c.yes("required")
		f.Required = &required
		least, most := "-999999999999", "999999999999"
		switch c.text("type") {
		case "text":
			if f.Type = coreapi.FieldText; c.has("length") {
				longest = c.number("length")
			}
			f.Longest = &longest
		case "number":
			f.Type, f.Least, f.Most = coreapi.FieldNumber, &least, &most
		case "decimal":
			f.Type, f.Least, f.Most = coreapi.FieldDecimal, &least, &most
		case "date":
			f.Type = coreapi.FieldDate
		case "yes_no":
			f.Type = coreapi.FieldYesNo
		case "list":
			f.Type, f.Of = coreapi.FieldList, ptr(c.text("list"))
			values, err := listValues(ctx, q, *f.Of)
			if err != nil {
				return nil, err
			}
			choices := make([]coreapi.ItemChoice, len(values))
			for n, v := range values {
				choices[n] = coreapi.ItemChoice{Value: v, Name: v}
			}
			f.Choices = &choices
		}
		out = append(out, f)
	}
	return out, nil
}

func tablesOf(ctx context.Context, q database.Querier, of Target) ([]coreapi.Item, error) {
	list, err := active(ctx, q, dataTable)
	return slices.DeleteFunc(list, func(t coreapi.Item) bool { return content(t.Content).text("belongs_to") != string(of) }), err
}

type extraRow struct {
	table, record uuid.UUID
	coreapi.ExtraRowValues
}

func extraRows(ctx context.Context, q database.Querier, records []uuid.UUID) ([]extraRow, error) {
	rows, err := q.Query(ctx, `SELECT table_id, record_id, row_id, content, version FROM products.extra WHERE record_id = ANY($1) ORDER BY record_id, row_id`, records)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e extraRow, err error) {
		var text []byte
		if err = r.Scan(&e.table, &e.record, &e.Id, &text, &e.Version); err != nil {
			return e, err
		}
		e.Content, err = plainText(text)
		return e, err
	})
}

// Extra gives the extra fields of one record with their values.
func Extra(ctx context.Context, q database.Querier, of Target, id uuid.UUID) (out coreapi.ExtraTables, err error) {
	out.Items = []coreapi.ExtraTableValues{}
	tables, err := tablesOf(ctx, q, of)
	if err != nil || len(tables) == 0 {
		return out, err
	}
	rows, err := extraRows(ctx, q, []uuid.UUID{id})
	if err != nil {
		return out, err
	}
	for _, t := range tables {
		v := coreapi.ExtraTableValues{Id: t.Id, Name: t.Name, Many: content(t.Content).yes("many"), Rows: []coreapi.ExtraRowValues{}}
		if v.Fields, err = extraFields(ctx, q, t); err != nil {
			return out, err
		}
		for _, r := range rows {
			if r.table == t.Id {
				v.Rows = append(v.Rows, r.ExtraRowValues)
			}
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// InList gives the extra columns that a list shows, with the values of these
// records as texts.
func InList(ctx context.Context, q database.Querier, of Target, ids []uuid.UUID) ([]coreapi.ExtraColumn, map[uuid.UUID]map[string]string, error) {
	tables, err := tablesOf(ctx, q, of)
	if err != nil {
		return nil, nil, err
	}
	var columns []coreapi.ExtraColumn
	fields := map[string]field{}
	for _, t := range tables {
		all, err := extraFields(ctx, q, t)
		if err != nil {
			return nil, nil, err
		}
		for n, row := range content(t.Content).rows("columns") {
			if row.yes("in_list") {
				key := t.Id.String() + "." + all[n].Name
				fields[key], columns = all[n], append(columns, coreapi.ExtraColumn{Key: key, Name: all[n].Label})
			}
		}
	}
	if columns == nil {
		return nil, nil, nil
	}
	rows, err := extraRows(ctx, q, ids)
	if err != nil {
		return nil, nil, err
	}
	out := map[uuid.UUID]map[string]string{}
	for _, r := range rows {
		for name, v := range r.Content {
			key := r.table.String() + "." + name
			if f, shown := fields[key]; shown {
				if out[r.record] == nil {
					out[r.record] = map[string]string{}
				}
				out[r.record][key] = inWords(f, v)
			}
		}
	}
	return columns, out, nil
}

// SaveExtra keeps the extra fields of a record. The caller has checked that
// the record is there and that the user may change it.
func SaveExtra(ctx context.Context, tx pgx.Tx, c change.Record, of Target, office, id, table, row uuid.UUID, in coreapi.ExtraInput) (int, error) {
	if err := lock(ctx, tx); err != nil {
		return 0, err
	}
	kind, t, err := latest(ctx, tx, table)
	if err != nil {
		return 0, err
	}
	if t == nil || kind != dataTable || t.Status != coreapi.ItemActive || content(t.Content).text("belongs_to") != string(of) {
		return 0, record.NotFound
	}
	if content(t.Content).yes("many") {
		if err := record.NewID(row, in.Version); err != nil {
			return 0, err
		}
	} else if row != id {
		return 0, record.NotFound
	}
	fields, err := extraFields(ctx, tx, *t)
	if err != nil {
		return 0, err
	}
	given, err := plain(in.Content)
	if err != nil {
		return 0, err
	}
	now, err := newReader(ctx, tx, false, table).read("content.", fields, given)
	if err != nil {
		return 0, err
	}
	for n, column := range content(t.Content).rows("columns") {
		f := fields[n]
		if !column.yes("unique") || !now.has(f.Name) {
			continue
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM products.extra WHERE table_id = $1 AND (record_id, row_id) <> ($2, $3) AND lower(content->>$4) = lower($5))`,
			table, id, row, f.Name, fmt.Sprint(now[f.Name])).Scan(&taken); err != nil {
			return 0, err
		}
		if taken {
			return 0, wrong("content."+f.Name, "value_used", "another record has this value")
		}
	}
	read := func() (map[string]any, int, error) {
		var text []byte
		var version int
		err := tx.QueryRow(ctx, `SELECT content, version FROM products.extra WHERE table_id = $1 AND record_id = $2 AND row_id = $3`, table, id, row).Scan(&text, &version)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, 0, nil
		}
		if err != nil {
			return nil, 0, err
		}
		values, err := plainText(text)
		return values, version, err
	}
	old, _, err := read()
	if err != nil {
		return 0, err
	}
	for name, v := range old {
		// The values of a column that was taken away stay.
		if !slices.ContainsFunc(fields, func(f field) bool { return f.Name == name }) {
			now[name] = v
		}
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "products.extra", ID: id, Office: office}, in.Version, byConstraint, func() (*map[string]any, error) {
		values, version, err := read()
		if err != nil || values == nil {
			return nil, err
		}
		kept := map[string]any{"name": t.Name, "version": version}
		for label, text := range words(fields, values) {
			kept[label] = text
		}
		return &kept, nil
	}, func() error {
		text, err := json.Marshal(now)
		if err != nil {
			return err
		}
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO products.extra (table_id, record_id, row_id, content, change_id, version) VALUES ($1, $2, $3, $4, $5, $6::integer + 1)`,
			`UPDATE products.extra SET content = $4, change_id = $5, version = version + 1 WHERE table_id = $1 AND record_id = $2 AND row_id = $3 AND version = $6`,
			table, id, row, text, c.ID)
	})
}
