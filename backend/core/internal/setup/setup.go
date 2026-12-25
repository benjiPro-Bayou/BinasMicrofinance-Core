// Package setup leads a new institution through its 19 steps. It knows the
// steps and their order. What each one has and misses comes from outside, read
// from the records each time, so the wizard can be left and opened again at
// any time and never says something old.
package setup

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/record"
)

const Record = "setup.step"

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "setup.step.view", Kind: action.View, Text: "See the setup wizard"},
		{Name: "setup.step.save", Kind: action.Change, Text: "Say that a step of the setup is right"},
	}
}

// Facts are what the records say about one step now.
type Facts struct {
	// Found says what there is, in a few words.
	Found string
	// Missing says what still has to be done, one sentence for each thing.
	Missing []string
	// Look: two people must say that it is right, because it began with sample
	// values, or because nothing at all can be right too.
	Look bool
	// Later names what must be built first.
	Later string
}

func (f *Facts) Miss(format string, args ...any) {
	f.Missing = append(f.Missing, fmt.Sprintf(format, args...))
}

// Step is one of the wizard. Read looks at the records.
type Step struct {
	Name, Text, Area string
	// Question is what people say yes to.
	Question string
	Read     func(ctx context.Context, q database.Querier) (Facts, error)
}

type answer struct {
	Name      string `json:"-"`
	Text      string `json:"name"` // for the second person and the audit trail
	Confirmed bool   `json:"confirmed"`
	Found     string `json:"found"`
	by        uuid.UUID
	at        time.Time
	Version   int `json:"version"`
}

func read(ctx context.Context, q database.Querier) (map[string]answer, error) {
	rows, err := q.Query(ctx, `SELECT name, confirmed, found, changed_by, changed_at, version FROM setup.step`)
	if err != nil {
		return nil, err
	}
	all := map[string]answer{}
	var a answer
	_, err = pgx.ForEachRow(rows, []any{&a.Name, &a.Confirmed, &a.Found, &a.by, &a.at, &a.Version}, func() error {
		all[a.Name] = a
		return nil
	})
	return all, err
}

// Names finds the names of users.
type Names func(context.Context, database.Querier, []uuid.UUID) (map[uuid.UUID]string, error)

// Waiting gives the open requests about records of a kind, by their names.
type Waiting func(ctx context.Context, q database.Querier, record string) (map[string]coreapi.Waits, error)

// State says how far the setup is.
func State(ctx context.Context, q database.Querier, steps []Step, names Names, waiting Waiting) (coreapi.Setup, error) {
	out := coreapi.Setup{Steps: make([]coreapi.SetupStep, 0, len(steps))}
	saved, err := read(ctx, q)
	if err != nil {
		return out, err
	}
	ids := []uuid.UUID{}
	for _, a := range saved {
		ids = append(ids, a.by)
	}
	people, err := names(ctx, q, ids)
	if err != nil {
		return out, err
	}
	open, err := waiting(ctx, q, Record)
	if err != nil {
		return out, err
	}
	for _, s := range steps {
		f, err := s.Read(ctx, q)
		if err != nil {
			return out, fmt.Errorf("setup step %s: %w", s.Name, err)
		}
		one := coreapi.SetupStep{Step: s.Name, Text: s.Text, Area: s.Area, Found: f.Found, Missing: f.Missing, Look: f.Look, Question: s.Question}
		if one.Missing == nil {
			one.Missing = []string{}
		}
		a := saved[s.Name]
		one.Version = a.Version
		if a.Confirmed {
			by := people[a.by]
			one.ConfirmedAt, one.ConfirmedBy = &a.at, &by
		}
		if w, waits := open[s.Text]; waits {
			one.Waits = &w
		}
		switch {
		case f.Later != "":
			one.State, one.Later = coreapi.SetupLater, &f.Later
		case len(f.Missing) > 0:
			one.State = coreapi.SetupMissing
		case f.Look && !a.Confirmed:
			one.State = coreapi.SetupToConfirm
		default:
			one.State = coreapi.SetupDone
			out.Done++
		}
		if out.Next == nil && (one.State == coreapi.SetupMissing || one.State == coreapi.SetupToConfirm && one.Waits == nil) {
			out.Next = &one.Step
		}
		out.Steps = append(out.Steps, one)
	}
	return out, nil
}

func problem(code, message string) error {
	return httpapi.Problem{Status: http.StatusConflict, Code: code, Message: message}
}

// Confirm keeps that people looked at a step and found it right, or opens the
// step again.
func Confirm(ctx context.Context, tx pgx.Tx, c change.Record, steps []Step, name string, in coreapi.SetupStepInput) (int, error) {
	n := slices.IndexFunc(steps, func(s Step) bool { return s.Name == name })
	if n < 0 {
		return 0, record.NotFound
	}
	s := steps[n]
	f, err := s.Read(ctx, tx)
	switch {
	case err != nil:
		return 0, err
	case !in.Confirmed:
	case len(f.Missing) > 0 || f.Later != "":
		return 0, problem("step_not_ready", "something of this step is still missing")
	case !f.Look:
		return 0, problem("step_by_itself", "this step is done by itself when nothing is missing")
	}
	return record.Save(ctx, tx, c, audit.Line{Record: Record}, in.Version, map[string]error{"step_pkey": record.Changed},
		func() (*answer, error) {
			all, err := read(ctx, tx)
			if a, there := all[name]; there {
				a.Text = s.Text
				return &a, err
			}
			return nil, err
		}, func() error {
			return record.Write(ctx, tx, in.Version, `
				INSERT INTO setup.step (name, confirmed, found, changed_by, change_id, version) VALUES ($1, $2, $3, $4, $5, $6 + 1)`, `
				UPDATE setup.step SET confirmed = $2, found = $3, changed_by = $4, change_id = $5, changed_at = clock_timestamp(), version = version + 1
				WHERE name = $1 AND version = $6`,
				name, in.Confirmed, f.Found, c.Actor.ID, c.ID)
		})
}
