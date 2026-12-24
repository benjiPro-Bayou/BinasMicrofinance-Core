// Package watch compares names with lists, for example of sanctions or of
// people with a public office. Every client is compared at the beginning, and
// all of them again when a list changes. Who is a client, others say.
package watch

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/core/internal/messages"
	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/record"
)

// Decide is the right of those who hear about a name.
const Decide action.Name = "watch.hit.decide"

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "watch.list.view", Kind: action.View, Text: "See the watch lists and read a new file"},
		{Name: "watch.list.save", Kind: action.Change, Text: "Add and change watch lists and when names are alike"},
		{Name: "watch.names.use", Kind: action.Change, Text: "Use the names of a new file", Needs: []action.Name{"watch.list.view"}},
		{Name: "watch.hit.view", Kind: action.View, Text: "See clients with a name like one on a list, and check a name"},
		{Name: Decide, Kind: action.Change, Text: "Decide whether it is the same person"},
	}
}

// Found is the message to the compliance office.
const Found = "watch.found"

func Messages() []messages.Kind {
	return []messages.Kind{{Kind: Found, Name: "Names to look at", Group: "Compliance", Class: inside.SecurityClass,
		Fields: []messages.Field{{Name: "count", Text: "How many wait", Sample: "3"}},
		First:  []string{inside.Email}, Title: "Names on a watch list", Body: "[count] names like one on a watch list wait for your decision. Please look under Watch list."}}
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

var byConstraint = map[string]error{
	"list_name": httpapi.Wrong("name", "name_used", "another list has this name"),
	"list_pkey": record.Changed,
	"rule_pkey": record.Changed,
}

// Comparing a client and bringing in new names never overlap, so no client is
// left out by both.
func lockNames(ctx context.Context, tx pgx.Tx, change bool) error {
	sql := `SELECT pg_advisory_xact_lock_shared(7310040)`
	if change {
		sql = `SELECT pg_advisory_xact_lock(7310040)`
	}
	_, err := tx.Exec(ctx, sql)
	return err
}

// Lists gives all lists, the rules and how far the last comparison is.
func Lists(ctx context.Context, q database.Querier) (out coreapi.WatchLists, err error) {
	rows, err := q.Query(ctx, `
		SELECT l.id, l.version, l.name, l.kind, l.needed, l.status, coalesce(f.names, 0), f.used_at
		FROM watch.list l LEFT JOIN watch.load f ON f.id = l.load_id ORDER BY l.status, lower(l.name)`)
	if err != nil {
		return out, err
	}
	out.Items, err = pgx.AppendRows([]coreapi.WatchList{}, rows, func(r pgx.CollectableRow) (l coreapi.WatchList, err error) {
		return l, r.Scan(&l.Id, &l.Version, &l.Name, &l.Kind, &l.Needed, &l.Status, &l.Names, &l.LoadedAt)
	})
	if err != nil {
		return out, err
	}
	if out.Rules, err = rules(ctx, q); err != nil {
		return out, err
	}
	var round coreapi.WatchRound
	err = q.QueryRow(ctx, `SELECT started_at, ended_at, checked FROM watch.round ORDER BY id DESC LIMIT 1`).Scan(&round.StartedAt, &round.EndedAt, &round.Checked)
	if err == nil {
		out.Round = &round
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return out, err
	}
	return out, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM watch.hit WHERE state = 'open' LIMIT $1) x`, listing.MostCounted).Scan(&out.Open)
}

func list(ctx context.Context, q database.Querier, id uuid.UUID) (*coreapi.WatchListInput, *uuid.UUID, error) {
	var l coreapi.WatchListInput
	var load *uuid.UUID
	err := q.QueryRow(ctx, `SELECT version, name, kind, needed, status, load_id FROM watch.list WHERE id = $1`, id).Scan(&l.Version, &l.Name, &l.Kind, &l.Needed, &l.Status, &load)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	return &l, load, err
}

func SaveList(ctx context.Context, tx pgx.Tx, c change.Record, id uuid.UUID, in coreapi.WatchListInput) (int, error) {
	if err := errors.Join(record.NewID(id, in.Version), record.Texts(map[string]*string{"name": &in.Name}), lockNames(ctx, tx, true)); err != nil {
		return 0, err
	}
	before, _, err := list(ctx, tx, id)
	if err != nil {
		return 0, err
	}
	version, err := record.Save(ctx, tx, c, audit.Line{Record: "watch.list", ID: id}, in.Version, byConstraint, func() (*coreapi.WatchListInput, error) {
		l, _, err := list(ctx, tx, id)
		return l, err
	}, func() error {
		return record.Write(ctx, tx, in.Version,
			`INSERT INTO watch.list (id, name, kind, needed, status, version) VALUES ($1, $2, $3, $4, $5, $6::integer + 1)`,
			`UPDATE watch.list SET name = $2, kind = $3, needed = $4, status = $5, version = version + 1 WHERE id = $1 AND version = $6`,
			id, in.Name, in.Kind, in.Needed, in.Status)
	})
	// Nobody was compared with a list while it was closed.
	if err == nil && before != nil && before.Status == coreapi.WatchListInputClosed && in.Status == coreapi.WatchListInputActive {
		if _, err = tx.Exec(ctx, `UPDATE watch.spelling SET fresh = true WHERE name_id IN (SELECT id FROM watch.name WHERE list_id = $1)`, id); err == nil {
			err = again(ctx, tx)
		}
	}
	return version, err
}

// startLeast is the score that counts until somebody chooses another one.
const startLeast = 85

func rules(ctx context.Context, q database.Querier) (coreapi.WatchRules, error) {
	r := coreapi.WatchRules{Least: startLeast}
	err := q.QueryRow(ctx, `SELECT version, least FROM watch.rule ORDER BY version DESC LIMIT 1`).Scan(&r.Version, &r.Least)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return r, err
}

func SaveRules(ctx context.Context, tx pgx.Tx, c change.Record, in coreapi.WatchRulesInput) (int, error) {
	if err := lockNames(ctx, tx, true); err != nil {
		return 0, err
	}
	before, err := rules(ctx, tx)
	if err != nil {
		return 0, err
	}
	if before.Version != in.Version {
		return 0, record.Changed
	}
	if _, err := tx.Exec(ctx, `INSERT INTO watch.rule (version, least, change_id) VALUES ($1, $2, $3)`, in.Version+1, in.Least, c.ID); err != nil {
		return 0, err
	}
	if err := audit.Changed(ctx, tx, c, audit.Line{Record: "watch.rule",
		Old: map[string]any{"name": "Names are alike", "percent": before.Least}, New: map[string]any{"name": "Names are alike", "percent": in.Least}}); err != nil {
		return 0, err
	}
	if in.Least < before.Least {
		if _, err := tx.Exec(ctx, `UPDATE watch.spelling SET fresh = true WHERE NOT fresh`); err != nil {
			return 0, err
		}
		if err := again(ctx, tx); err != nil {
			return 0, err
		}
	}
	return in.Version + 1, nil
}

// Start names the lists of a new institution.
type Start []struct {
	Name   string                `json:"name"`
	Kind   coreapi.WatchListKind `json:"kind"`
	Needed bool                  `json:"needed"`
}

// Install adds the lists of the start file. They have no names yet.
func Install(ctx context.Context, tx pgx.Tx, c change.Record, s Start) error {
	for _, l := range s {
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := SaveList(ctx, tx, c, id, coreapi.WatchListInput{Name: l.Name, Kind: l.Kind, Needed: l.Needed, Status: coreapi.WatchListInputActive}); err != nil {
			return err
		}
	}
	return nil
}

// Names gives the names of the lists among these keys.
func Names(ctx context.Context, q database.Querier, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return database.Names(ctx, q, `SELECT id, name FROM watch.list WHERE id = ANY($1)`, ids)
}
