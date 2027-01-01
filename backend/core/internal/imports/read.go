package imports

import (
	"context"
	"encoding/csv"
	"io"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/reach"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/sheet"
)

const columnsOfFile = `id, number, kind, name, uploaded_at, columns, ignored, rows, records, state, good, wrong, added, sums, error, ended_at, rows_kept, user_id`

func scan(r pgx.CollectableRow) (f coreapi.Import, err error) {
	err = r.Scan(&f.Id, &f.Number, &f.Kind, &f.Name, &f.UploadedAt, &f.Columns, &f.Ignored, &f.Rows, &f.Records, &f.State, &f.Good, &f.Wrong, &f.Added, &f.Sums, &f.Error, &f.EndedAt, &f.RowsKept, &f.By.Id)
	return f, err
}

func read(ctx context.Context, q database.Querier, id uuid.UUID) (coreapi.Import, error) {
	rows, err := q.Query(ctx, `SELECT `+columnsOfFile+` FROM imports.file WHERE id = $1`, id)
	if err != nil {
		return coreapi.Import{}, err
	}
	f, err := pgx.CollectOneRow(rows, scan)
	if err == pgx.ErrNoRows {
		err = record.NotFound
	}
	return f, err
}

// complete adds the names and the open requests.
func (m Module) complete(ctx context.Context, q database.Querier, list []coreapi.Import) error {
	var ids, users []uuid.UUID
	for _, f := range list {
		ids, users = append(ids, f.Id), append(users, f.By.Id)
	}
	names, err := m.Names(ctx, q, users)
	if err != nil {
		return err
	}
	open, err := m.Waiting(ctx, q, "imports.file", ids)
	if err != nil {
		return err
	}
	for n := range list {
		list[n].By.Name = names[list[n].By.Id]
		if w, there := open[list[n].Id]; there && list[n].State == coreapi.ImportTried {
			list[n].Waits = &w
		}
	}
	return nil
}

func (m Module) Files(ctx context.Context, i *program.Institution, p coreapi.ListImportsParams) (out coreapi.ImportList, err error) {
	_, after, err := listing.ReadCursor(p.Cursor)
	if err != nil {
		return out, err
	}
	limit := listing.Limit(p.Limit)
	rows, err := i.Pool.Query(ctx, `SELECT `+columnsOfFile+` FROM imports.file
		WHERE ($1::text IS NULL OR kind = $1) AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, p.Kind, after, limit+1)
	if err != nil {
		return out, err
	}
	if out.Items, err = pgx.CollectRows(rows, scan); err != nil {
		return out, err
	}
	if out.Items == nil {
		out.Items = []coreapi.Import{}
	}
	if len(out.Items) > limit {
		out.Items = out.Items[:limit]
		out.Next = listing.Cursor{ID: out.Items[limit-1].Id}.Text()
	}
	return out, m.complete(ctx, i.Pool, out.Items)
}

const mostShown = 100

// Read gives one file with its first wrong rows.
func (m Module) Read(ctx context.Context, i *program.Institution, id uuid.UUID) (out coreapi.ImportFull, err error) {
	f, err := read(ctx, i.Pool, id)
	if err != nil {
		return out, err
	}
	list := []coreapi.Import{f}
	if err := m.complete(ctx, i.Pool, list); err != nil {
		return out, err
	}
	out.File = list[0]
	rows, err := i.Pool.Query(ctx, `SELECT coalesce(field, ''), error, number FROM imports.row WHERE file_id = $1 AND state = 'wrong' ORDER BY number LIMIT $2`, id, mostShown)
	if err != nil {
		return out, err
	}
	out.Wrong, err = pgx.CollectRows(rows, pgx.RowToStructByPos[coreapi.ImportWrong])
	if out.Wrong == nil {
		out.Wrong = []coreapi.ImportWrong{}
	}
	return out, err
}

var words = map[string]string{"new": "Not tried yet", "good": "Good, not added yet", "wrong": "Wrong", "added": "Added"}

// Result writes the file again, each row with what became of it. It holds what
// somebody brought into the system, so it goes to this person, or to who may
// take data out.
func (m Module) Result(ctx context.Context, i *program.Institution, actor change.Actor, id uuid.UUID, onlyWrong bool) (io.Reader, string, error) {
	f, err := read(ctx, i.Pool, id)
	if err != nil {
		return nil, "", err
	}
	if r, _ := reach.Of(ctx); f.By.Id != actor.ID && !r.Exports {
		return nil, "", httpapi.Problem{Status: 403, Code: "no_exports", Message: "only who uploaded this file, or a role that may take data out, gets it"}
	}
	if !f.RowsKept {
		return nil, "", problem(409, "rows_gone", "the rows of this file were removed after 90 days")
	}
	keys, err := i.Keys(ctx)
	if err != nil {
		return nil, "", err
	}
	if err := audit.Noted(ctx, i.Pool, audit.Look, See, actor, audit.Line{Record: "imports.file", ID: id, New: map[string]any{"result": f.Name}}); err != nil {
		return nil, "", err
	}
	rows := f.Rows
	if onlyWrong {
		rows = f.Wrong
	}
	if err := m.Exported(ctx, i, actor, rows); err != nil {
		return nil, "", err
	}
	out, in := io.Pipe()
	go func() {
		_, err := io.WriteString(in, "\ufeff")
		w := csv.NewWriter(in)
		line := append([]string{"Row"}, f.Columns...)
		_ = w.Write(append(line, "Result", "Column", "Reason"))
		after := 0
		for more := true; more && err == nil; {
			more, err = func() (bool, error) {
				rows, err := i.Pool.Query(ctx, `SELECT number, content, state, coalesce(field, ''), coalesce(error, '') FROM imports.row
					WHERE file_id = $1 AND number > $2 AND (NOT $3 OR state = 'wrong') ORDER BY number LIMIT 1000`, id, after, onlyWrong)
				if err != nil {
					return false, err
				}
				n := 0
				var sealed []byte
				var state, field, why string
				_, err = pgx.ForEachRow(rows, []any{&after, &sealed, &state, &field, &why}, func() error {
					n++
					r, err := open(ctx, keys, f, after, sealed)
					if err != nil {
						return err
					}
					line = append(line[:0], strconv.Itoa(after))
					for _, c := range f.Columns {
						line = append(line, sheet.Safe(r.Values[c]))
					}
					return w.Write(append(line, words[state], field, sheet.Safe(why)))
				})
				return n == 1000, err
			}()
		}
		w.Flush()
		if err == nil {
			err = w.Error()
		}
		_ = in.CloseWithError(err)
	}()
	name := f.Name
	if at := strings.LastIndexByte(name, '.'); at > 0 {
		name = name[:at]
	}
	return out, name + "-result.csv", nil
}

// FileNames gives the names of the files among these keys.
func FileNames(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM imports.file WHERE id = ANY($1)`, ids)
}

// Loaded counts the files that were brought in completely.
func Loaded(ctx context.Context, q database.Querier) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FROM imports.file WHERE state = 'done'`).Scan(&n)
	return n, err
}
