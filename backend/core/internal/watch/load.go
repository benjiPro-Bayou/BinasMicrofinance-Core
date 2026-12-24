package watch

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/names"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/sheet"
)

// Upload reads a file and keeps only what it changes. Nothing is in use yet.
func Upload(ctx context.Context, i *program.Institution, actor change.Actor, id uuid.UUID, name string, content io.Reader) (out coreapi.WatchLoad, err error) {
	l, inUse, err := list(ctx, i.Pool, id)
	if err != nil {
		return out, err
	}
	if l == nil {
		return out, record.NotFound
	}
	hash := sha256.New()
	in := io.TeeReader(content, hash)
	f, err := read(in)
	var form sheet.ErrForm
	if errors.As(err, &form) {
		return out, httpapi.Problem{Status: http.StatusUnprocessableEntity, Code: "file_wrong", Message: form.Error(), Field: "file"}
	}
	if err != nil {
		return out, err
	}
	if _, err := io.Copy(io.Discard, in); err != nil {
		return out, err
	}
	load, err := uuid.NewV7()
	if err != nil {
		return out, err
	}
	err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '5min'`); err != nil {
			return err
		}
		now := map[string][]byte{}
		rows, err := tx.Query(ctx, `SELECT key, content FROM watch.name WHERE list_id = $1 AND until_id IS NULL`, id)
		if err != nil {
			return err
		}
		var key string
		var text []byte
		if _, err := pgx.ForEachRow(rows, []any{&key, &text}, func() error { now[key] = text; return nil }); err != nil {
			return err
		}
		var plan [][]any
		added, changed := 0, 0
		for _, key := range f.order {
			before, there := now[key]
			delete(now, key)
			if there {
				var old coreapi.WatchName
				if err := json.Unmarshal(before, &old); err != nil {
					return err
				}
				if same(old, *f.names[key]) {
					continue
				}
				changed++
			} else {
				added++
			}
			plan = append(plan, []any{load, key, f.names[key], !there})
		}
		for _, key := range slices.Sorted(maps.Keys(now)) { // what the file does not have any more
			plan = append(plan, []any{load, key, nil, false})
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO watch.load (id, list_id, after_id, file_name, hash, names, added, changed, removed, skipped, user_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			load, id, inUse, name, hash.Sum(nil), len(f.names), added, changed, len(now), f.skipped, actor.ID); err != nil {
			return err
		}
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"watch", "planned"}, []string{"load_id", "key", "content", "is_new"}, pgx.CopyFromRows(plan)); err != nil {
			return err
		}
		return audit.Noted(ctx, tx, audit.Look, "watch.list.view", actor, audit.Line{Record: "watch.load", ID: load, New: map[string]any{"name": name, "list": l.Name, "names": len(f.names)}})
	})
	if err != nil {
		return out, err
	}
	full, err := Load(ctx, i.Pool, load)
	return full.Load, err
}

func same(a, b coreapi.WatchName) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// loads reads files of lists. The name of the user comes from outside.
func loads(ctx context.Context, q database.Querier, rest string, args ...any) ([]coreapi.WatchLoad, error) {
	rows, err := q.Query(ctx, `
		SELECT f.id, l.id, l.name, f.file_name, f.names, f.added, f.changed, f.removed, f.skipped, f.user_id::text, f.read_at, f.used_at,
			CASE WHEN f.id = l.load_id THEN 'in_use' WHEN f.used_at IS NOT NULL THEN 'replaced' WHEN f.after_id IS NOT DISTINCT FROM l.load_id THEN 'ready' ELSE 'old' END
		FROM watch.load f JOIN watch.list l ON l.id = f.list_id `+rest, args...)
	if err != nil {
		return nil, err
	}
	return pgx.AppendRows([]coreapi.WatchLoad{}, rows, func(r pgx.CollectableRow) (f coreapi.WatchLoad, err error) {
		return f, r.Scan(&f.Id, &f.List.Id, &f.List.Name, &f.FileName, &f.Names, &f.Added, &f.Changed, &f.Removed, &f.Skipped, &f.By, &f.At, &f.UsedAt, &f.State)
	})
}

// Loads gives the last files of a list. By holds the key of the user.
func Loads(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.WatchLoadList, err error) {
	out.Items, err = loads(ctx, q, `WHERE f.list_id = $1 ORDER BY f.id DESC LIMIT 100`, id)
	return out, err
}

func Load(ctx context.Context, q database.Querier, id uuid.UUID) (out coreapi.WatchLoadFull, err error) {
	found, err := loads(ctx, q, `WHERE f.id = $1`, id)
	if err != nil {
		return out, err
	}
	if len(found) == 0 {
		return out, record.NotFound
	}
	out.Load, out.Some = found[0], []coreapi.WatchDifference{}
	rows, err := q.Query(ctx, `
		SELECT CASE WHEN p.is_new THEN 'added' WHEN p.content IS NULL THEN 'removed' ELSE 'changed' END,
			coalesce(p.content, (SELECT n.content FROM watch.name n WHERE n.list_id = $2 AND n.key = p.key AND n.until_id IS NULL))
		FROM watch.planned p WHERE p.load_id = $1 ORDER BY p.is_new DESC, p.content IS NULL, p.key LIMIT 200`, id, out.Load.List.Id)
	if err != nil {
		return out, err
	}
	out.Some, err = pgx.AppendRows(out.Some, rows, func(r pgx.CollectableRow) (d coreapi.WatchDifference, err error) {
		var text []byte
		if err = r.Scan(&d.What, &text); err != nil || text == nil {
			return d, err
		}
		return d, json.Unmarshal(text, &d.Name)
	})
	return out, err
}

var errOld = problem("load_old", "another file was used since this one was read; read it again")

// Use puts the names of a file in place of those of the file before.
func Use(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID) error {
	if err := lockNames(ctx, tx, true); err != nil {
		return err
	}
	found, err := loads(ctx, tx, `WHERE f.id = $1`, id)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return record.NotFound
	}
	f := found[0]
	if f.State != coreapi.WatchLoadReady {
		return errOld
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "watch.names", ID: f.List.Id, New: map[string]any{
		"name": f.List.Name, "file": f.FileName, "names": f.Names, "added": f.Added, "changed": f.Changed, "removed": f.Removed}}); err != nil {
		return err
	}
	if c.Trial() { // a long list takes seconds, and nothing else can go wrong
		return nil
	}
	if _, err := tx.Exec(ctx, `SET LOCAL statement_timeout = '2min'`); err != nil {
		return err
	}
	for _, sql := range []string{
		`DELETE FROM watch.spelling s USING watch.name n, watch.planned p WHERE s.name_id = n.id AND n.list_id = $2 AND n.until_id IS NULL AND n.key = p.key AND p.load_id = $1`,
		`UPDATE watch.name n SET until_id = $1 FROM watch.planned p WHERE n.list_id = $2 AND n.until_id IS NULL AND n.key = p.key AND p.load_id = $1`,
	} {
		if _, err := tx.Exec(ctx, sql, id, f.List.Id); err != nil {
			return err
		}
	}
	rows, err := tx.Query(ctx, `INSERT INTO watch.name (list_id, key, content, load_id) SELECT $2, key, content, $1 FROM watch.planned WHERE load_id = $1 AND content IS NOT NULL RETURNING id, content`, id, f.List.Id)
	if err != nil {
		return err
	}
	var spellings [][]any
	var name uuid.UUID
	var text []byte
	if _, err := pgx.ForEachRow(rows, []any{&name, &text}, func() error {
		var n coreapi.WatchName
		if err := json.Unmarshal(text, &n); err != nil {
			return err
		}
		seen := map[string]bool{}
		for _, written := range n.Names {
			if normal := names.Normal(written); names.Latin(normal) && !seen[normal] {
				seen[normal] = true
				spellings = append(spellings, []any{name, normal, names.Sound(normal), true})
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"watch", "spelling"}, []string{"name_id", "normal", "sound", "fresh"}, pgx.CopyFromRows(spellings)); err != nil {
		return err
	}
	for _, sql := range []string{
		`UPDATE watch.load SET used_at = clock_timestamp(), change_id = $3 WHERE id = $1 AND list_id = $2`,
		`UPDATE watch.list SET load_id = $1, version = version + 1 WHERE id = $2 AND $3::uuid IS NOT NULL`,
		`DELETE FROM watch.planned WHERE load_id IN (SELECT id FROM watch.load WHERE list_id = $2) AND $1::uuid IS NOT NULL AND $3::uuid IS NOT NULL`,
	} {
		if _, err := tx.Exec(ctx, sql, id, f.List.Id, c.ID); err != nil {
			return err
		}
	}
	if len(spellings) == 0 {
		return nil
	}
	return again(ctx, tx)
}

// Forget removes what files would change that nobody took in time.
func Forget(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `DELETE FROM watch.planned WHERE load_id IN (SELECT id FROM watch.load WHERE used_at IS NULL AND read_at < now() - interval '100 days')`)
	return err
}
