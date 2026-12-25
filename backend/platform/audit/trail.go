package audit

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
)

// Actions of the audit trail for the role matrix.
func Actions() []action.Definition {
	return []action.Definition{
		{Name: "audit.line.view", Kind: action.View, Text: "See the audit trail"},
		{Name: "audit.line.export", Kind: action.View, Text: "Take the audit trail out as a file"},
	}
}

// Filter chooses lines; what is empty does not count. The time is needed: it
// says which parts of the table are read.
type Filter struct {
	From, Until time.Time
	Kind        *string
	Action      *string
	Record      *string
	RecordID    *uuid.UUID
	Actors      []uuid.UUID
	Offices     []uuid.UUID // nothing: all, also lines without an office
	Before      *uuid.UUID  // the last line of the page before
	Values      bool        // also the values before and after
	Secret      []string    // records of which nobody may hear here
}

// Entry is a saved line.
type Entry struct {
	ID       uuid.UUID
	At       time.Time
	Kind     Kind
	Action   action.Name
	Actor    change.Actor
	Office   *uuid.UUID
	Record   string
	RecordID *uuid.UUID
	Name     *string // of the record, when its values hold one
	Reason   *string
	Old, New []byte
}

const entry = `
	SELECT l.id, l.recorded_at, l.kind, l.action, l.actor_kind, l.actor_id, coalesce(l.origin, ''), l.office_id, l.record_type, l.record_id,
		coalesce(v.x->>'username', v.x->>'name', nullif(concat_ws(' ', v.x->>'first_name', v.x->>'last_name'), ''))`

const lines = ` FROM platform.audit_line l CROSS JOIN LATERAL (SELECT coalesce(l.new_values, l.old_values) AS x) v `

func scan(r pgx.CollectableRow, more ...any) (e Entry, err error) {
	return e, r.Scan(append([]any{&e.ID, &e.At, &e.Kind, &e.Action, &e.Actor.Kind, &e.Actor.ID, &e.Actor.Origin, &e.Office, &e.Record, &e.RecordID, &e.Name}, more...)...)
}

// Find gives the newest lines first.
func Find(ctx context.Context, q database.Querier, f Filter, limit int) ([]Entry, error) {
	rows, err := q.Query(ctx, entry+`, CASE WHEN $11 THEN l.old_values END, CASE WHEN $11 THEN l.new_values END`+lines+`
		WHERE l.id >= platform.first_key_of($1) AND l.id < platform.first_key_of($2)
			AND ($3::text IS NULL OR l.kind = $3) AND ($4::text IS NULL OR l.action = $4) AND ($5::text IS NULL OR l.record_type = $5)
			AND ($6::uuid IS NULL OR l.record_id = $6) AND ($7::uuid[] IS NULL OR l.actor_id = ANY($7)) AND ($8::uuid[] IS NULL OR l.office_id = ANY($8))
			AND ($9::uuid IS NULL OR l.id < $9)
			AND NOT EXISTS (SELECT FROM unnest($12::text[]) s WHERE l.record_type = s OR starts_with(l.action, s || '.')
				OR l.record_type = 'approvals.request' AND starts_with(l.new_values->>'action', s || '.'))
		ORDER BY l.id DESC LIMIT $10`, f.From, f.Until, f.Kind, f.Action, f.Record, f.RecordID, f.Actors, f.Offices, f.Before, limit, f.Values, f.Secret)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, withValues)
}

func withValues(r pgx.CollectableRow) (Entry, error) {
	var old, new []byte
	e, err := scan(r, &old, &new)
	e.Old, e.New = old, new
	return e, err
}

// Read gives one line with its values, or false.
func Read(ctx context.Context, q database.Querier, id uuid.UUID) (e Entry, known bool, err error) {
	rows, err := q.Query(ctx, entry+`, l.old_values, l.new_values, c.no_approval_reason`+lines+`LEFT JOIN platform.change c ON c.id = l.change_id WHERE l.id = $1`, id)
	if err != nil {
		return e, false, err
	}
	e, err = pgx.CollectExactlyOneRow(rows, func(r pgx.CollectableRow) (Entry, error) {
		var old, new []byte
		var reason *string
		e, err := scan(r, &old, &new, &reason)
		e.Old, e.New, e.Reason = old, new, reason
		return e, err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return e, false, nil
	}
	return e, err == nil, err
}

// Tells says whether a line is about one of these records, also when it is a
// request about one.
func (e Entry) Tells(secret []string) bool {
	var asked struct{ Action string }
	if e.Record == "approvals.request" {
		_ = json.Unmarshal(e.New, &asked)
	}
	return slices.ContainsFunc(secret, func(s string) bool {
		return e.Record == s || strings.HasPrefix(string(e.Action), s+".") || strings.HasPrefix(asked.Action, s+".")
	})
}

// Of gives what a change did, in the transaction of the change itself.
func Of(ctx context.Context, tx pgx.Tx, changeID uuid.UUID) ([]Entry, error) {
	rows, err := tx.Query(ctx, entry+`, l.old_values, l.new_values`+lines+`
		WHERE l.change_id = $1 AND l.id >= platform.first_key_of(clock_timestamp() - interval '1 hour') ORDER BY l.id`, changeID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, withValues)
}

// Difference is one field before and after.
type Difference struct {
	Field    string
	Old, New *string
}

// Differences compares the values field by field. What is sealed stays out;
// a change of it shows only that it changed.
func (e Entry) Differences() ([]Difference, error) {
	old, new := map[string]string{}, map[string]string{}
	for text, to := range map[*[]byte]map[string]string{&e.Old: old, &e.New: new} {
		if len(*text) == 0 {
			continue
		}
		d := json.NewDecoder(strings.NewReader(string(*text)))
		d.UseNumber() // an amount keeps every digit
		var v any
		if err := d.Decode(&v); err != nil {
			return nil, err
		}
		flat("", v, to)
	}
	fields := map[string]bool{}
	for _, side := range []map[string]string{old, new} {
		for f := range side {
			fields[f] = true
		}
	}
	list, sealed := []Difference{}, []Difference{}
	for f := range fields {
		a, hadOld := old[f]
		b, hasNew := new[f]
		if hadOld && hasNew && a == b {
			continue
		}
		d := Difference{Field: f}
		name, hidden := strings.CutSuffix(f, "_sealed")
		if hidden {
			d.Field = name
			a, b = "hidden", "hidden, changed"
			if !hadOld {
				b = "hidden"
			}
		}
		if hadOld {
			d.Old = &a
		}
		if hasNew {
			d.New = &b
		}
		if hidden {
			sealed = append(sealed, d)
		} else {
			list = append(list, d)
		}
	}
	// The visible end of a sealed number comes first and is the one that stays.
	list = append(list, sealed...)
	slices.SortStableFunc(list, func(a, b Difference) int { return strings.Compare(a.Field, b.Field) })
	return slices.CompactFunc(list, func(a, b Difference) bool { return a.Field == b.Field }), nil
}

func flat(path string, v any, to map[string]string) {
	switch v := v.(type) {
	case map[string]any:
		for name, x := range v {
			if path != "" {
				name = path + "." + name
			}
			flat(name, x, to)
		}
	case []any:
		simple := make([]string, 0, len(v))
		for _, x := range v {
			switch x.(type) {
			case map[string]any, []any:
				b, _ := json.Marshal(x)
				simple = append(simple, string(b))
			default:
				one := map[string]string{}
				flat("x", x, one)
				simple = append(simple, one["x"])
			}
		}
		to[path] = strings.Join(simple, "; ")
	case nil:
	case string:
		to[path] = v
	case json.Number:
		to[path] = v.String()
	case bool:
		to[path] = map[bool]string{true: "Yes", false: "No"}[v]
	}
}
