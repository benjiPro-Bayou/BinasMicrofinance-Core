package imports

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/day"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/money"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/sheet"
)

const place = "imports.row.content"

const longest = 2000 // bytes of one cell. A small Excel file can hold one long text in every cell

func fileProblem(code, message string) error {
	return httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: code, Message: message, Field: "file"}
}

// Upload reads a file and keeps its rows. Nothing is added yet; the
// background work tries them next.
func (m Module) Upload(ctx context.Context, i *program.Institution, actor change.Actor, kindName, name string, content io.Reader) (out coreapi.Import, err error) {
	if err := m.May(ctx, i, kindName); err != nil {
		return out, err
	}
	k, err := m.kind(kindName)
	if err != nil {
		return out, err
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return out, err
	}
	columns, err := k.Columns(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	name = path.Base(strings.ReplaceAll(strings.ToValidUTF8(name, ""), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 200 {
		name = string(r[len(r)-200:])
	}
	hash := sha256.New()
	next, excel, err := sheet.Open(io.TeeReader(content, hash))
	r := reader{kind: k, columns: columns, next: next, excel: excel, most: m.most(k, excel), units: map[[16]byte]int{}, once: map[uint64][2]int32{}, sums: map[string]decimal.Decimal{}}
	if err == nil {
		err = r.heading()
	}
	if err != nil {
		return out, unreadable(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		// A slow connection takes longer than a page of the portal may.
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '10min'`); err != nil {
			return err
		}
		// The number of rows is known at the end, so the rows wait in a table
		// of their own until the file is there.
		if _, err := tx.Exec(ctx, `CREATE TEMPORARY TABLE incoming (number integer, unit integer, content bytea, state text, field text, error text) ON COMMIT DROP`); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"incoming"}, []string{"number", "unit", "content", "state", "field", "error"}, pgx.CopyFromFunc(func() ([]any, error) {
			row, wrong, err := r.row()
			if err != nil || row == nil {
				return nil, err
			}
			text, err := json.Marshal(row.values)
			if err != nil {
				return nil, err
			}
			sealed, err := keys.Seal(place, id.String()+" "+strconv.Itoa(row.number), personal.New(string(text)))
			if err != nil {
				return nil, err
			}
			line := []any{row.number, row.unit, sealed, "new", nil, nil}
			if wrong != nil {
				line[3], line[4], line[5] = "wrong", wrong.Field, wrong.Message
			}
			return line, nil
		})); err != nil {
			return err
		}
		if r.rows == 0 {
			return fileProblem("file_empty", "this file has no rows below its headings")
		}
		// The rest of the file belongs to its hash.
		if _, err := io.Copy(io.Discard, io.TeeReader(content, hash)); err != nil {
			return err
		}
		if k.Grouped {
			if _, err := tx.Exec(ctx, `
				UPDATE incoming r SET state = 'wrong', field = '', error = 'row ' || w.number || ' of the same record is wrong'
				FROM (SELECT unit, min(number) AS number FROM incoming WHERE state = 'wrong' GROUP BY unit) w WHERE w.unit = r.unit AND r.state <> 'wrong'`); err != nil {
				return err
			}
		}
		sums, err := json.Marshal(r.told())
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO imports.file (id, kind, name, hash, user_id, columns, ignored, rows, records, wrong, sums)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, (SELECT count(*) FROM incoming WHERE state = 'wrong'), $10)`,
			id, k.Name, name, hash.Sum(nil), actor.ID, r.names(), r.ignored, r.rows, r.records, sums); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO imports.row (file_id, number, unit, content, state, field, error)
			SELECT $1, number, unit, content, state, field, error FROM incoming`, id); err != nil {
			return err
		}
		return audit.Noted(ctx, tx, audit.Look, See, actor, audit.Line{Record: "imports.file", ID: id, New: map[string]any{"kind": k.Name, "name": name, "rows": r.rows}})
	})
	if err != nil {
		return out, unreadable(err)
	}
	full, err := m.Read(ctx, i, id)
	return full.File, err
}

// unreadable tells what is wrong with the file. Everything else stays as it is.
func unreadable(err error) error {
	var form sheet.ErrForm
	var large *http.MaxBytesError
	var own httpapi.Problem
	switch {
	case errors.As(err, &own):
		return own
	case errors.As(err, &form):
		return fileProblem("file_unreadable", string(form))
	case errors.As(err, &large):
		return fileProblem("file_large", "this file is larger than 100 MB; divide it")
	}
	return err
}

// reader goes through the rows of a file.
type reader struct {
	kind    Kind
	columns []Column
	next    sheet.Next
	excel   bool
	most    int

	at      int   // the row of the sheet
	places  []int // of each column of the kind in the file, or -1
	ignored []string
	rows    int
	records int
	units   map[[16]byte]int
	once    map[uint64][2]int32 // the first row of the record, and the row
	sums    map[string]decimal.Decimal
}

func plain(heading string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.Trim(heading, "* ")), " "))
}

func (r *reader) names() []string {
	out := make([]string, len(r.columns))
	for n, c := range r.columns {
		out[n] = c.Name
	}
	return out
}

func (r *reader) heading() error {
	var head []string
	for strings.Join(head, "") == "" {
		var err error
		if head, err = r.next(); errors.Is(err, io.EOF) {
			return fileProblem("file_empty", "this file is empty")
		} else if err != nil {
			return err
		}
		r.at++
	}
	r.places, r.ignored = slices.Repeat([]int{-1}, len(r.columns)), []string{}
	for n, h := range head {
		if strings.TrimSpace(h) == "" {
			continue
		}
		at := slices.IndexFunc(r.columns, func(c Column) bool { return plain(c.Name) == plain(h) })
		if at < 0 {
			if len([]rune(h)) > 60 {
				h = string([]rune(h)[:60])
			}
			r.ignored = append(r.ignored, h)
			continue
		}
		if r.places[at] >= 0 {
			return fileProblem("column_twice", "the column "+r.columns[at].Name+" is there twice")
		}
		r.places[at] = n
	}
	var missing []string
	for n, c := range r.columns {
		if c.Must && r.places[n] < 0 {
			missing = append(missing, c.Name)
		}
	}
	if missing != nil {
		return fileProblem("column_missing", "these columns are missing: "+strings.Join(missing, ", ")+". The first row holds the headings of the template")
	}
	return nil
}

type raw struct {
	number, unit int
	values       []string // in the order of the columns of the kind
}

// row gives the next one that is not empty, or nil after the last.
func (r *reader) row() (*raw, *httpapi.Problem, error) {
	for {
		cells, err := r.next()
		if errors.Is(err, io.EOF) {
			return nil, nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		r.at++
		if strings.TrimSpace(strings.Join(cells, "")) == "" {
			continue
		}
		if r.rows++; r.rows > r.most {
			return nil, nil, fileProblem("too_many_rows_file", fmt.Sprintf("this file has more than %d rows; divide it", r.most))
		}
		out := &raw{number: r.at, unit: r.at, values: make([]string, len(r.columns))}
		var wrong *httpapi.Problem
		row := Row{Number: r.at, Values: map[string]string{}}
		for n, c := range r.columns {
			v := ""
			if p := r.places[n]; p >= 0 && p < len(cells) {
				v = strings.TrimSpace(cells[p])
			}
			good, why := r.value(c, v)
			if why != "" && wrong == nil {
				wrong = &httpapi.Problem{Field: c.Name, Message: why}
			}
			if why != "" {
				good = strings.ToValidUTF8(v[:min(len(v), longest)], "") // enough to find it in the file
			}
			out.values[n] = good
			if good != "" {
				row.Values[c.Name] = good
			}
		}
		if len(r.kind.Key) > 0 {
			var key []string
			for _, name := range r.kind.Key {
				key = append(key, strings.ToLower(row.Values[name]))
			}
			sum := sha256.Sum256([]byte(strings.Join(key, "\x00")))
			first, seen := r.units[[16]byte(sum[:16])]
			switch {
			case strings.Join(key, "") == "":
			case !seen:
				r.units[[16]byte(sum[:16])] = r.at
			case r.kind.Grouped:
				out.unit = first
			case wrong == nil:
				wrong = &httpapi.Problem{Field: r.kind.Key[0], Message: "the same is in " + rowText(first)}
			}
		}
		if out.unit == r.at {
			r.records++
		}
		if r.kind.Once != nil {
			values := r.kind.Once(row)
			for _, column := range slices.Sorted(maps.Keys(values)) {
				sum := sha256.Sum256([]byte(values[column]))
				key := binary.BigEndian.Uint64(sum[:])
				if first, seen := r.once[key]; !seen {
					r.once[key] = [2]int32{int32(out.unit), int32(r.at)}
				} else if int(first[0]) != out.unit && wrong == nil {
					wrong = &httpapi.Problem{Field: column, Message: "the same is in " + rowText(int(first[1]))}
				}
			}
		}
		if r.kind.Sums != nil {
			for name, v := range r.kind.Sums(row) {
				r.sums[name] = r.sums[name].Add(v)
			}
		}
		return out, wrong, nil
	}
}

var yes = map[string]string{"yes": "yes", "y": "yes", "true": "yes", "1": "yes", "no": "no", "n": "no", "false": "no", "0": "no"}

// value checks what can be checked without the database.
func (r *reader) value(c Column, v string) (good, why string) {
	if v == "" {
		if c.Must {
			return "", "this is empty"
		}
		return "", ""
	}
	if len(v) > longest || strings.ContainsRune(v, 0) || strings.ContainsRune(v, unicode.ReplacementChar) {
		return "", "this text is too long or has signs that cannot be read"
	}
	switch c.Type {
	case coreapi.ImportDate:
		d, ok := date(v, r.excel)
		if !ok {
			return "", "write the day as 2026-12-24"
		}
		return d, ""
	case coreapi.ImportNumber:
		d, err := money.ParseDecimal(strings.ReplaceAll(v, ",", ""))
		if err != nil {
			return "", "this is not a number"
		}
		return d.String(), ""
	case coreapi.ImportYesNo:
		if y, known := yes[strings.ToLower(v)]; known {
			return y, ""
		}
		return "", "write yes or no"
	case coreapi.ImportChoice:
		for _, x := range c.Choices {
			if plain(x) == plain(v) {
				return x, ""
			}
		}
		return "", "write one of: " + strings.Join(c.Choices, ", ")
	}
	return v, ""
}

// date reads a day. Excel keeps it as the number of days since 1900, where it
// counts a 29 February that did not exist.
var excelStart, _ = day.Parse("1899-12-30")

func date(v string, excel bool) (string, bool) {
	if d, err := day.Parse(v); err == nil {
		return d.String(), true
	}
	if n, err := strconv.ParseFloat(v, 64); excel && err == nil && n >= 61 && n < 200_000 {
		return excelStart.Add(int(n)).String(), true
	}
	return "", false
}

// told gives the sums of the file. The first one is always the number of its
// records.
func (r *reader) told() []coreapi.ImportSum {
	out := []coreapi.ImportSum{{Name: cmp.Or(r.kind.Records, "Records"), File: strconv.Itoa(r.records)}}
	for _, name := range slices.Sorted(maps.Keys(r.sums)) {
		out = append(out, coreapi.ImportSum{Name: name, File: r.sums[name].String()})
	}
	return out
}

// May says whether the person who asks can load files of this kind.
func (m Module) May(ctx context.Context, i *program.Institution, kindName string) error {
	k, err := m.kind(kindName)
	if err != nil {
		return err
	}
	return m.may(ctx, i, k)
}
