package imports

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
	if k.Many != nil {
		w.many = k.Many()
	}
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
	if database.Code(err) == database.CodeDeadlock {
		return nil // another file has the same offices; the next look goes on
	}
	// Not a wrong row but trouble. It is tried again, and then somebody must
	// look at it.
	text := "the server had trouble with this file"
	if p := (httpapi.Problem{}); errors.As(err, &p) {
		text = p.Message // for example no number format for clients
	}
	_, more := i.Pool.Exec(ctx, `UPDATE imports.file SET tries = tries + 1, error = $2, ended_at = CASE WHEN tries + 1 >= $3 AND state = 'trying' THEN clock_timestamp() END,
		state = CASE WHEN tries + 1 >= $3 AND state = 'trying' THEN 'failed' ELSE state END WHERE id = $1`, id, text, mostTries)
	return errors.Join(err, more)
}

type work struct {
	Module
	i    *program.Institution
	keys *personal.Keys
	kind Kind
	many Many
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
// fails.
func (w work) add(ctx context.Context, tx pgx.Tx, u unit) (out result, _ error) {
	out.unit = u
	err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		c, err := w.change(ctx, tx)
		if err != nil {
			return err
		}
		if out.record, err = w.kind.Add(ctx, tx, w.i, c, u.rows); err != nil {
			return err
		}
		return checked(ctx, tx)
	})
	if err != nil {
		if out.wrong = why(u, err); out.wrong == nil || ctx.Err() != nil {
			return out, err
		}
		out.record = uuid.Nil
	}
	return out, nil
}

// all makes many records in one such part. When the database itself refuses
// one of them, each half is done alone, until the wrong one is found.
func (w work) all(ctx context.Context, tx pgx.Tx, list []unit, trial bool) ([]result, error) {
	out, records, added := make([]result, len(list)), make([][]Row, len(list)), 0
	for n, u := range list {
		out[n].unit, records[n] = u, u.rows
	}
	err := pgx.BeginFunc(ctx, tx, func(tx pgx.Tx) error {
		c, err := w.change(ctx, tx)
		if err != nil {
			return err
		}
		made, err := w.many(ctx, tx, w.i, c, trial, records)
		if err != nil {
			return err
		}
		for n, m := range made {
			if m.Err == nil {
				out[n].record = m.ID
				added++
			} else if out[n].wrong = why(list[n], m.Err); out[n].wrong == nil {
				return m.Err
			}
		}
		if trial || added == 0 {
			return undo
		}
		return checked(ctx, tx)
	})
	switch {
	case err == nil || errors.Is(err, undo):
		return out, nil
	case ctx.Err() != nil || !refused(err):
		return nil, err
	case len(list) == 1:
		return []result{{unit: list[0], wrong: why(list[0], err)}}, nil
	}
	first, err := w.all(ctx, tx, list[:len(list)/2], trial)
	if err != nil {
		return nil, err
	}
	second, err := w.all(ctx, tx, list[len(list)/2:], trial)
	return append(first, second...), err
}

func (w work) change(ctx context.Context, tx pgx.Tx) (change.Record, error) {
	date, err := organisation.BusinessDate(ctx, tx)
	if err != nil {
		return change.Record{}, err
	}
	name := load
	if w.kind.Money {
		name = book
	}
	return change.OnServer(ctx, tx, name, date, change.ServerWork)
}

// checked lets the database check now what it otherwise checks at the end.
func checked(ctx context.Context, tx pgx.Tx) error {
	for _, sql := range []string{`SET CONSTRAINTS ALL IMMEDIATE`, `SET CONSTRAINTS ALL DEFERRED`} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			return err
		}
	}
	return nil
}

// why says what is wrong with a record, or nothing when the trouble is not one
// of the record.
func why(u unit, err error) *At {
	var at At
	var p httpapi.Problem
	switch {
	case errors.As(err, &at):
		return &at
	case errors.As(err, &p):
		return &At{Row: u.first, Problem: p}
	case refused(err):
		return &At{Row: u.first, Problem: httpapi.Problem{Message: "the database refuses this (" + database.Constraint(err) + ")"}}
	}
	return nil
}

// refused: the database found a value that it does not take.
func refused(err error) bool {
	code := database.Code(err)
	return strings.HasPrefix(code, "22") || strings.HasPrefix(code, "23")
}

// write keeps what became of the rows.
func write(ctx context.Context, tx pgx.Tx, id uuid.UUID, list []result, good string) error {
	b := &pgx.Batch{}
	units, records := []int{}, []*uuid.UUID{}
	for _, r := range list {
		if r.wrong == nil {
			var record *uuid.UUID
			if good == "added" {
				record = &r.record
			}
			units, records = append(units, r.unit.first), append(records, record)
			continue
		}
		text := r.wrong.Message
		if text == "" {
			text = r.wrong.Code
		}
		b.Queue(`UPDATE imports.row SET state = 'wrong', field = CASE WHEN number = $3 THEN $4 ELSE '' END, error = CASE WHEN number = $3 THEN $5 ELSE 'row ' || $3::int || ' of the same record is wrong' END
			WHERE file_id = $1 AND unit = $2 AND state IN ('new', 'good')`, id, r.unit.first, r.wrong.Row, r.wrong.Field, text)
	}
	b.Queue(`UPDATE imports.row r SET state = $4, record_id = x.record FROM unnest($2::integer[], $3::uuid[]) x(unit, record)
		WHERE r.file_id = $1 AND r.unit = x.unit AND r.state IN ('new', 'good')`, id, units, records, good)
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

// some adds records until the time of one go is over. It gives what became of
// those that it came to.
func (w work) some(ctx context.Context, tx pgx.Tx, list []unit, trial bool) (done []result, err error) {
	if w.many != nil {
		return w.all(ctx, tx, list, trial)
	}
	for begin := time.Now(); len(done) < len(list) && (trial && w.kind.Together || time.Since(begin) <= holds); {
		r, err := w.add(ctx, tx, list[len(done)])
		if err != nil {
			return nil, err
		}
		done = append(done, r)
	}
	return done, nil
}

// size gives the rows of the next go. Many records at once cannot stop in the
// middle, so their number follows the time.
func (w work) size(now int, spent time.Duration) int {
	switch {
	case w.many != nil && spent > holds:
		return max(now/2, first)
	case w.many != nil && 2*spent > holds:
		return now
	}
	return min(now*2, inOneGo)
}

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
		var done []result
		err = pgx.BeginFunc(ctx, w.i.Pool, func(tx pgx.Tx) error {
			if done, err = w.some(ctx, tx, list, true); err != nil {
				return err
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
		size = w.size(size, time.Since(begin))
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
			done, err := w.some(ctx, tx, list, false)
			if err != nil {
				return err
			}
			after = done[len(done)-1].unit.first
			return write(ctx, tx, w.file.Id, done, "added")
		}); err != nil {
			return err
		}
		size = w.size(size, time.Since(begin))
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
	var a Added
	if a.Records, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID]); err != nil {
		return err
	}
	if err := w.i.Pool.QueryRow(ctx, `SELECT change_id FROM imports.file WHERE id = $1`, w.file.Id).Scan(&a.Began); err != nil {
		return err
	}
	count, sums, err := w.kind.Found(ctx, w.i.Pool, a)
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, w.i.Pool, func(tx pgx.Tx) error {
		f, err := read(ctx, tx, w.file.Id)
		if err != nil {
			return err
		}
		if count != len(a.Records) {
			return fmt.Errorf("imports: %d records were added and %d are there", len(a.Records), count)
		}
		for n, s := range f.Sums {
			there := decimal.NewFromInt(int64(count))
			if n > 0 {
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
