// Package imports brings old data into the system. It reads a file, tries
// every row, waits for a second person and adds the good rows in the
// background. It knows no offices and no money: what a row means is given to
// it, as with the steps of a job.
package imports

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/sheet"
)

const (
	See  action.Name = "imports.file.view"
	load action.Name = "imports.file.load"
	book action.Name = "imports.money.book"
)

func Actions() []action.Definition {
	return []action.Definition{
		{Name: See, Kind: action.View, Text: "Upload files with old data and see what became of them"},
		{Name: load, Kind: action.Change, Text: "Add the records of a file"},
		{Name: book, Kind: action.Money, Text: "Book the amounts of a file", Needs: []action.Name{See}},
	}
}

// Column of a file. Its name is the heading.
type Column struct {
	Name    string
	Type    coreapi.ImportColumnType
	Must    bool
	Hint    string
	Choices []string
}

// Row holds the values by the names of the columns. An empty one is not there.
type Row struct {
	Number int
	Values map[string]string
}

func (r Row) Text(column string) *string {
	if v, there := r.Values[column]; there {
		return &v
	}
	return nil
}
func (r Row) Yes(column string) bool { return r.Values[column] == "yes" }

// Kind is one kind of record that a file can hold.
type Kind struct {
	Name, Text string
	// Right is what somebody needs to add one such record by hand. Without it
	// nobody imports them.
	Right action.Name
	Money bool
	// Columns can depend on what is set up, for example on the levels.
	Columns func(ctx context.Context, q database.Querier) ([]Column, error)
	// Key names one record. Rows with the same key are an error, or with
	// Grouped the parts of one record.
	Key     []string
	Grouped bool
	// Together: a row may need an earlier one of the same file, so all are
	// tried in one go.
	Together bool
	// Once gives values that only one record of a file can have, by the column
	// that is to blame.
	Once func(r Row) map[string]string
	// Add makes one record of its rows and gives its key.
	Add func(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, rows []Row) (uuid.UUID, error)
	// Many takes the place of Add for records of which there are millions. It
	// is made once for each file, so what it learns in one go it can use in
	// the next.
	Many func() Many
	// Records is what the old system calls its records, such as persons, for
	// whoever compares the numbers.
	Records string
	// Sums adds up what the file says. Found gives the same from the records
	// that were added, read again from the database.
	Sums  func(r Row) map[string]decimal.Decimal
	Found func(ctx context.Context, q database.Querier, a Added) (count int, sums map[string]decimal.Decimal, err error)
}

// Added is what came of a file. All of its records and their parts have a
// change after the one that began.
type Added struct {
	Records []uuid.UUID
	Began   uuid.UUID
}

// Many adds the records of one go. It gives what became of each, in the same
// order. A trial writes nothing.
type Many func(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, trial bool, records [][]Row) ([]Made, error)

// Made is the key of a new record, or what is wrong with it.
type Made struct {
	ID  uuid.UUID
	Err error
}

// At says in which row of a record something is wrong.
type At struct {
	Row int
	httpapi.Problem
}

func (a At) Unwrap() error { return a.Problem }

// Wrong is a problem with one cell.
func Wrong(row int, column, code, message string) error {
	return At{Row: row, Problem: httpapi.Wrong(column, code, message)}
}

type Module struct {
	Kinds []Kind
	// Reach says where somebody may do something by hand.
	Reach func(ctx context.Context, i *program.Institution, name action.Name) (reach.Reach, error)
	// Names of users.
	Names func(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// Exported tells who watches over large files.
	Exported func(ctx context.Context, i *program.Institution, actor change.Actor, rows int) error
	// Waiting gives the open requests about records.
	Waiting func(ctx context.Context, q database.Querier, record string, ids []uuid.UUID) (map[uuid.UUID]coreapi.Waits, error)
}

const (
	// The limits that the plan gives. Rows that are tried together hold their
	// tables until the last one, so they are fewer.
	mostInExcel  = 100_000
	mostInCSV    = 1_000_000
	mostTogether = 20_000
	keptDays     = 90
)

func problem(status int, code, message string) error {
	return httpapi.Problem{Status: status, Code: code, Message: message}
}

func (m Module) kind(name string) (Kind, error) {
	n := slices.IndexFunc(m.Kinds, func(k Kind) bool { return k.Name == name })
	if n < 0 {
		return Kind{}, problem(http.StatusNotFound, "not_found", "this kind of file does not exist")
	}
	return m.Kinds[n], nil
}

// may refuses who cannot add such records by hand, or only for some offices.
func (m Module) may(ctx context.Context, i *program.Institution, k Kind) error {
	r, err := m.Reach(ctx, i, k.Right)
	if err == nil && !r.Everywhere {
		err = reach.ErrOutside
	}
	return err
}

func outer(list []Column) []coreapi.ImportColumn {
	out := make([]coreapi.ImportColumn, len(list))
	for n, c := range list {
		out[n] = coreapi.ImportColumn{Name: c.Name, Type: c.Type, Required: c.Must, Hint: c.Hint, Choices: append([]string{}, c.Choices...)}
	}
	return out
}

func (m Module) List(ctx context.Context, i *program.Institution) (out coreapi.ImportKindList, err error) {
	out.Items = make([]coreapi.ImportKind, len(m.Kinds))
	for n, k := range m.Kinds {
		columns, err := k.Columns(ctx, i.Pool)
		if err != nil {
			return out, err
		}
		out.Items[n] = coreapi.ImportKind{Kind: k.Name, Name: k.Text, Money: k.Money, May: m.may(ctx, i, k) == nil, Columns: outer(columns), RowsMost: m.most(k, false), Key: append([]string{}, k.Key...), Grouped: k.Grouped}
	}
	return out, nil
}

func (m Module) most(k Kind, excel bool) int {
	switch {
	case k.Together:
		return mostTogether
	case excel:
		return mostInExcel
	}
	return mostInCSV
}

// Template is an empty file with the headings.
func (m Module) Template(ctx context.Context, i *program.Institution, name string, form coreapi.FileForm) (coreapi.FileContent, error) {
	var out coreapi.FileContent
	k, err := m.kind(name)
	if err != nil {
		return out, err
	}
	columns, err := k.Columns(ctx, i.Pool)
	if err != nil {
		return out, err
	}
	t := sheet.Table{}
	for _, c := range columns {
		t.Columns = append(t.Columns, sheet.Column{Name: c.Name, Type: "text"})
	}
	out.Type, out.Name = "text/csv", strings.ReplaceAll(k.Name, "_", "-")+".csv"
	if form == coreapi.FileExcel {
		out.Type, out.Name = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", strings.ReplaceAll(k.Name, "_", "-")+".xlsx"
	}
	out.Content, err = sheet.Write(string(form), nil, t)
	return out, err
}

// rowText names a row for people.
func rowText(n int) string { return fmt.Sprintf("row %d", n) }
