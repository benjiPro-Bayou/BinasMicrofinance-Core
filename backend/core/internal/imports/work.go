package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"

	"binascore.local/backend/core/internal/organisation"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

const (
	// One go holds what it touches, and other people wait for that.
	first, inOneGo = 20, 500
	holds          = 150 * time.Millisecond
	mostTries      = 3
)

// Work tries new files and adds approved ones, one file after the other. Only
// one server works on a file; when it stops, another goes on.
func (m Module) Work(ctx context.Context, i *program.Institution) error {
	for {
		found, err := m.next(ctx, i)
		if err != nil || !found {
			return err
		}
	}
}

func (m Module) next(ctx context.Context, i *program.Institution) (bool, error) {
	conn, err := i.Pool.Acquire(ctx)
	if err != nil {
		return false, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT id FROM imports.file WHERE state IN ('trying', 'loading') ORDER BY number`)
	if err != nil {
		return false, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		var mine bool
		if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('imports.file ' || $1::text, 0))`, id).Scan(&mine); err != nil {
			return false, err
		}
		if !mine {
			continue
		}
		err := m.one(ctx, i, id)
		if _, free := conn.Exec(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock(hashtextextended('imports.file ' || $1::text, 0))`, id); free != nil {
			// The lock ends with the connection.
			_ = conn.Conn().Close(context.WithoutCancel(ctx))
			err = errors.Join(err, free)
		}
		return true, err
	}
	return false, nil
}

func (m Module) one(ctx context.Context, i *program.Institution, id uuid.UUID) error {
	f, err := read(ctx, i.Pool, id)
	if err != nil || f.State != coreapi.ImportTrying && f.State != coreapi.ImportLoading {
		return err // somebody else was faster
	}
	k, err := m.kind(f.Kind)
	if err != nil {
		return err
	}
	w := work{Module: m, i: i, kind: k, file: f}
	if w.keys, err = i.Keys(ctx); err != nil {
		return err
	}
	if k.Money && f.State == coreapi.ImportLoading {
		if err := i.Vault.MoneyAllowed(); err != nil {
			return err
		}
	}
	if f.State == coreapi.ImportTrying {
		err = w.try(ctx)
	} else {
		err = w.load(ctx)
	}
	if err == nil || ctx.Err() != nil {
		return err
	}
	// Not a wrong row but trouble. It is tried again, and then somebody must
	// look at it.
	_, more := i.Pool.Exec(ctx, `UPDATE imports.file SET tries = tries + 1, error = $2, ended_at = CASE WHEN tries + 1 >= $3 AND state = 'trying' THEN clock_timestamp() END,
		state = CASE WHEN tries + 1 >= $3 AND state = 'trying' THEN 'failed' ELSE state END WHERE id = $1`, id, "the server had trouble with this file", mostTries)
	return errors.Join(err, more)
}

type work struct {
	Module
	i    *program.Institution
	keys *personal.Keys
	kind Kind
	file coreapi.Import
}

// unit is the rows of one record.
type unit struct {
	first int
	rows  []Row
}

// units gives the next records in the order of the file. The limit counts rows,
// and the record at the limit comes whole.
func (w work) units(ctx context.Context, state string, after, limit int) ([]unit, error) {
	rows, err := w.i.Pool.Query(ctx, `
		SELECT unit, number, content FROM imports.row
		WHERE file_id = $1 AND state = $2 AND unit > $3 AND unit <=
			(SELECT max(unit) FROM (SELECT unit FROM imports.row WHERE file_id = $1 AND state = $2 AND unit > $3 ORDER BY unit LIMIT $4) x)
		ORDER BY unit, number`, w.file.Id, state, after, limit)
	if err != nil {
		return nil, err
	}
	var out []unit
	var at, number int
	var sealed []byte
	_, err = pgx.ForEachRow(rows, []any{&at, &number, &sealed}, func() error {
		r, err := open(ctx, w.keys, w.file, number, sealed)
		if err != nil {
			return err
		}
		if len(out) == 0 || out[len(out)-1].first != at {
			out = append(out, unit{first: at})
		}
		out[len(out)-1].rows = append(out[len(out)-1].rows, r)
		return nil
	})
	return out, err
}

func open(ctx context.Context, keys *personal.Keys, f coreapi.Import, number int, sealed []byte) (Row, error) {
	r := Row{Number: number, Values: map[string]string{}}
	text, err := keys.Open(ctx, place, f.Id.String()+" "+strconv.Itoa(number), sealed)
	if err != nil {
		return r, err
	}
	var values []string
	if err := json.Unmarshal([]byte(text.Reveal()), &values); err != nil {
		return r, err
	}
	for n, v := range values {
		if v != "" && n < len(f.Columns) {
			r.Values[f.Columns[n]] = v
		}
	}
	return r, nil
}

// result says what became of a record: its key, or why not.
type result struct {
	unit   unit
	record uuid.UUID
	wrong  *At
}

// add makes one record in a part of the transaction that is undone when it
// fails. The database checks everything that it otherwise checks at the end.
func (w work) add(ctx context.Context, tx pgx.Tx, u unit) (out result, _ error) {
	out.unit = u
	err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		date, err := organisation.BusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		name := load
		if w.kind.Money {
			name = book
		}
		c, err := change.OnServer(ctx, tx, name, date, change.ServerWork)
		if err != nil {
			return err
		}
		if out.record, err = w.kind.Add(ctx, tx, w.i, c, u.rows); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `SET CONSTRAINTS ALL IMMEDIATE`)
		return errors.Join(err, later(ctx, tx, err))
	})
	if err == nil {
		return out, nil
	}
	var at At
	var p httpapi.Problem
	var pg *pgconn.PgError
	switch {
	case ctx.Err() != nil:
		return out, err
	case errors.As(err, &at):
	case errors.As(err, &p):
		at = At{Row: u.first, Problem: p}
	case errors.As(err, &pg) && (pg.Code[:2] == "22" || pg.Code[:2] == "23"):
		at = At{Row: u.first, Problem: httpapi.Problem{Message: "the database refuses this (" + pg.ConstraintName + ")"}}
	default:
		return out, err
	}
	out.record, out.wrong = uuid.Nil, &at
	return out, nil
}

// later puts the checks back to the end of the transaction for the next one.
func later(ctx context.Context, tx pgx.Tx, err error) error {
	if err != nil {
		return nil
	}
	_, err = tx.Exec(ctx, `SET CONSTRAINTS ALL DEFERRED`)
	return err
}

// write keeps what became of the rows.
func write(ctx context.Context, tx pgx.Tx, id uuid.UUID, list []result, good string) error {
	b := &pgx.Batch{}
	for _, r := range list {
		if r.wrong == nil {
			var record *uuid.UUID
			if good == "added" {
				record = &r.record
			}
			b.Queue(`UPDATE imports.row SET state = $3, record_id = $4 WHERE file_id = $1 AND unit = $2 AND state IN ('new', 'good')`, id, r.unit.first, good, record)
			continue
		}
		text := r.wrong.Message
		if text == "" {
			text = r.wrong.Code
		}
		b.Queue(`UPDATE imports.row SET state = 'wrong', field = CASE WHEN number = $3 THEN $4 ELSE '' END, error = CASE WHEN number = $3 THEN $5 ELSE 'row ' || $3::int || ' of the same record is wrong' END
			WHERE file_id = $1 AND unit = $2 AND state IN ('new', 'good')`, id, r.unit.first, r.wrong.Row, r.wrong.Field, text)
	}
	if err := tx.SendBatch(ctx, b).Close(); err != nil {
		return err
	}
	right, wrong := 0, 0
	for _, r := range list {
		if r.wrong != nil {
			wrong += len(r.unit.rows)
		} else {
			right += len(r.unit.rows)
		}
	}
	if good == "added" {
		_, err := tx.Exec(ctx, `UPDATE imports.file SET added = added + $2, good = good - $3, wrong = wrong + $3, tries = 0, error = NULL WHERE id = $1`, id, right, wrong)
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE imports.file SET good = good + $2, wrong = wrong + $3, tries = 0, error = NULL WHERE id = $1`, id, right, wrong)
	return err
}

var undo = errors.New("imports: only a trial")

// try adds every record and takes it back again.
func (w work) try(ctx context.Context) error {
	size, after := first, 0
	if w.kind.Together {
		size = mostTogether
	}
	for {
		list, err := w.units(ctx, "new", after, size)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			break
		}
		begin := time.Now()
		done := make([]result, 0, len(list))
		err = pgx.BeginFunc(ctx, w.i.Pool, func(tx pgx.Tx) error {
			for _, u := range list {
				r, err := w.add(ctx, tx, u)
				if err != nil {
					return err
				}
				if done = append(done, r); !w.kind.Together && time.Since(begin) > holds {
					break
				}
			}
			return undo
		})
		if !errors.Is(err, undo) {
			return err
		}
		if err := pgx.BeginFunc(ctx, w.i.Pool, func(tx pgx.Tx) error { return write(ctx, tx, w.file.Id, done, "good") }); err != nil {
			return err
		}
		after = done[len(done)-1].unit.first
		size = min(size*2, max(size, inOneGo))
	}
	_, err := w.i.Pool.Exec(ctx, `UPDATE imports.file SET state = 'tried', ended_at = clock_timestamp() WHERE id = $1 AND state = 'trying'`, w.file.Id)
	return err
}

func (w work) load(ctx context.Context) error {
	size, after := first, 0
	for {
		list, err := w.units(ctx, "good", after, size)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			break
		}
		begin := time.Now()
		if err := pgx.BeginFunc(ctx, w.i.Pool, func(tx pgx.Tx) error {
			// The business date must not move under a change.
			if _, err := organisation.HoldBusinessDate(ctx, tx); err != nil {
				return err
			}
			done := make([]result, 0, len(list))
			for _, u := range list {
				r, err := w.add(ctx, tx, u)
				if err != nil {
					return err
				}
				if done = append(done, r); time.Since(begin) > holds {
					break
				}
			}
			after = done[len(done)-1].unit.first
			return write(ctx, tx, w.file.Id, done, "added")
		}); err != nil {
			return err
		}
		size = min(size*2, inOneGo)
	}
	return w.finish(ctx)
}

// finish reads what was added from the database again and puts it beside what
// the file says.
func (w work) finish(ctx context.Context) error {
	rows, err := w.i.Pool.Query(ctx, `SELECT DISTINCT record_id FROM imports.row WHERE file_id = $1 AND state = 'added'`, w.file.Id)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	count, sums, err := w.kind.Found(ctx, w.i.Pool, ids)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, w.i.Pool, func(tx pgx.Tx) error {
		f, err := read(ctx, tx, w.file.Id)
		if err != nil {
			return err
		}
		if count != len(ids) {
			return fmt.Errorf("imports: %d records were added and %d are there", len(ids), count)
		}
		for n, s := range f.Sums {
			there := decimal.NewFromInt(int64(count))
			if s.Name != recordsName {
				there = sums[s.Name]
			}
			text := there.String()
			f.Sums[n].Loaded = &text
		}
		told, err := json.Marshal(f.Sums)
		if err != nil {
			return err
		}
		date, err := organisation.HoldBusinessDate(ctx, tx)
		if err != nil {
			return err
		}
		c, err := change.OnServer(ctx, tx, load, date, change.ServerWork)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE imports.file SET state = 'done', sums = $2, ended_at = clock_timestamp() WHERE id = $1`, f.Id, told); err != nil {
			return err
		}
		return audit.Changed(ctx, tx, c, audit.Line{Record: "imports.file", ID: f.Id, Old: map[string]any{"state": f.State}, New: map[string]any{"state": "done", "added": f.Added, "wrong": f.Wrong, "sums": inWords(f.Sums)}})
	})
}

func inWords(sums []coreapi.ImportSum) (out []string) {
	for _, s := range sums {
		t := s.Name + ": file " + s.File
		if s.Old != nil {
			t += ", old system " + *s.Old
		}
		if s.Loaded != nil {
			t += ", here " + *s.Loaded
		}
		out = append(out, t)
	}
	return out
}

// Load is the approved change: from now on the background work adds the rows.
func (m Module) Load(ctx context.Context, tx pgx.Tx, i *program.Institution, c change.Record, id uuid.UUID, in coreapi.ImportLoad) error {
	f, err := read(ctx, tx, id)
	if err != nil {
		return err
	}
	k, err := m.kind(f.Kind)
	if err != nil {
		return err
	}
	if err := m.may(ctx, i, k); err != nil {
		return err
	}
	if k.Money != (c.Action == book) {
		return httpapi.Wrong("kind", "field_wrong", "this file goes the other way")
	}
	if f.State != coreapi.ImportTried {
		return problem(409, "import_state", "only a file that was tried and is not loaded yet can be loaded")
	}
	if f.Good == 0 {
		return problem(409, "import_nothing", "this file has no good row")
	}
	for n, s := range f.Sums {
		at := slices.IndexFunc(in.Old, func(o coreapi.ImportOld) bool { return o.Name == s.Name })
		if at < 0 || in.Old[at].Value == "" {
			return httpapi.Wrong("old."+s.Name, "field_missing", "write what the old system says")
		}
		d, err := decimal.NewFromString(in.Old[at].Value)
		if err != nil || d.Exponent() < -10 || d.Exponent() > 20 {
			return httpapi.Wrong("old."+s.Name, "number_wrong", "this is not a number")
		}
		text := d.String()
		f.Sums[n].Old = &text
	}
	told, err := json.Marshal(f.Sums)
	if err != nil {
		return err
	}
	if k.Money {
		c.Moves(change.Unvalued) // several entries in one yes: the strictest rule
	}
	if _, err := tx.Exec(ctx, `UPDATE imports.file SET state = 'loading', change_id = $2, sums = $3, ended_at = NULL WHERE id = $1`, id, c.ID, told); err != nil {
		if database.Constraint(err) == "file_once" {
			return problem(409, "file_twice", "this file was loaded before")
		}
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "imports.file", ID: id, Old: map[string]any{"state": f.State},
		New: map[string]any{"state": "loading", "name": f.Name, "kind": k.Text, "good": f.Good, "wrong": f.Wrong, "sums": inWords(f.Sums)}})
}

// Forget takes the content of old files away. What became of them stays.
func Forget(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT id FROM imports.file WHERE rows_kept AND state IN ('tried', 'done', 'failed') AND uploaded_at < clock_timestamp() - make_interval(days => $1)
		ORDER BY number LIMIT 20 FOR UPDATE SKIP LOCKED`, keptDays)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(ids) == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM imports.row WHERE file_id = ANY($1)`, ids); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE imports.file SET rows_kept = false, state = CASE state WHEN 'tried' THEN 'failed' ELSE state END, error = CASE state WHEN 'tried' THEN 'this file waited for more than 90 days' ELSE error END
		WHERE id = ANY($1)`, ids)
	return err
}
