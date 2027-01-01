// Package secrets changes the passwords and keys in the Vault. A new value
// goes straight into the Vault and never into the database. What waits for a
// second person, and what is written down, is only the place where it lies.
package secrets

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/program"
	"binascore.local/backend/platform/record"
	"binascore.local/backend/platform/vault"
)

const (
	// Save is the right to put a new value into the Vault and to use it.
	Save      action.Name = "secrets.secret.save"
	rotate    action.Name = "secrets.key.rotate"
	keyRecord             = "secrets.key"
)

func Actions() []action.Definition {
	return []action.Definition{
		{Name: "secrets.secret.view", Kind: action.View, Text: "See the secrets vault: names and dates, never a value"},
		{Name: Save, Kind: action.Change, Text: "Change a password or key in the secrets vault"},
		{Name: rotate, Kind: action.Change, Text: "Make a new version of an encryption key", Needs: []action.Name{"secrets.secret.view"}},
	}
}

const (
	// usual is how long a secret is used when nobody chose a time.
	usual = 90
	// soon is how many days before its day a change is asked for.
	soon = 14
	// overlap is what "stop at once" gives the programs to take over the new
	// value, and doorOverlap the time for a key between two programs.
	overlap     = 2 * time.Minute
	doorOverlap = time.Hour
)

// Secret is one that the system uses. The other modules say which there are.
type Secret struct {
	Name string
	Text string
	// Base is its first place in the Vault, where the script of the server
	// puts it. Later values lie below it.
	Base   string
	Fields []string // empty for a key that the core makes itself
	UsedBy []string
	// Needed is false while nothing uses it yet.
	Needed bool
}

func (s Secret) made() bool { return len(s.Fields) == 0 }

type saved struct {
	Place         string     `json:"place"`
	Previous      *string    `json:"previous,omitempty"`
	PreviousUntil *time.Time `json:"previous_until,omitempty"`
	EveryDays     int        `json:"every_days"`
	Reason        string     `json:"reason"`
	changedAt     time.Time
	changedBy     *uuid.UUID
	version       int
}

func read(ctx context.Context, q database.Querier) (map[string]saved, error) {
	rows, err := q.Query(ctx, `
		SELECT name, place, previous, previous_until, every_days, reason, changed_at, changed_by, version FROM secrets.secret`)
	if err != nil {
		return nil, err
	}
	all := map[string]saved{}
	var name string
	var s saved
	_, err = pgx.ForEachRow(rows, []any{&name, &s.Place, &s.Previous, &s.PreviousUntil, &s.EveryDays, &s.Reason, &s.changedAt, &s.changedBy, &s.version}, func() error {
		all[name] = s
		s = saved{}
		return nil
	})
	return all, err
}

// Places gives the place in use for each secret that was changed on the
// screen. The others are still where the script put them.
func Places(ctx context.Context, q database.Querier) (func(name, first string) string, error) {
	all, err := read(ctx, q)
	return func(name, first string) string {
		if s, changed := all[name]; changed {
			return s.Place
		}
		return first
	}, err
}

func find(list []Secret, name string) (Secret, error) {
	i := slices.IndexFunc(list, func(s Secret) bool { return s.Name == name })
	if i < 0 {
		return Secret{}, record.NotFound
	}
	return list[i], nil
}

// Names finds the names of users.
type Names func(context.Context, database.Querier, []uuid.UUID) (map[uuid.UUID]string, error)

func nobody(context.Context, database.Querier, []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, nil
}

// List says how each secret is doing. It never reads a value.
func List(ctx context.Context, i *program.Institution, list []Secret, names Names) ([]coreapi.Secret, error) {
	all, err := read(ctx, i.Pool)
	if err != nil {
		return nil, err
	}
	var people []uuid.UUID
	for _, s := range all {
		if s.changedBy != nil {
			people = append(people, *s.changedBy)
		}
	}
	who, err := names(ctx, i.Pool, people)
	if err != nil {
		return nil, err
	}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	away := false
	answer := make([]coreapi.Secret, 0, len(list))
	for _, s := range list {
		one := coreapi.Secret{Name: s.Name, Text: s.Text, Fields: append([]string{}, s.Fields...), UsedBy: s.UsedBy, EveryDays: usual, State: coreapi.Missing}
		if done, changed := all[s.Name]; changed {
			one.Version, one.EveryDays, one.ChangedAt, one.KeptUntil = done.version, done.EveryDays, &done.changedAt, done.PreviousUntil
			reason := coreapi.SecretReason(done.Reason)
			one.Reason = &reason
			if done.changedBy != nil {
				name := who[*done.changedBy]
				one.ChangedBy = &name
			}
		} else if !away {
			at, there, err := i.Vault.SavedAt(short, s.Base)
			if away = err != nil; away && !errors.Is(err, vault.ErrUnreachable) {
				return nil, err
			}
			if there {
				one.ChangedAt = &at
			}
		}
		switch {
		case one.ChangedAt != nil:
			next := one.ChangedAt.AddDate(0, 0, one.EveryDays)
			one.NextAt = &next
			one.State = coreapi.Good
			if days := time.Until(next); !s.made() && days < 0 {
				one.State = coreapi.Due
			} else if !s.made() && days < soon*24*time.Hour {
				one.State = coreapi.Soon
			}
		case away:
			one.State = coreapi.Unknown
		case !s.Needed:
			one.State = coreapi.NotNeeded
		}
		answer = append(answer, one)
	}
	return answer, nil
}

// Put saves a new value in the Vault, at a place that nothing uses. It starts
// to work when a second person has approved the change that points to it.
func Put(ctx context.Context, i *program.Institution, list []Secret, actor change.Actor, name string, id uuid.UUID, values map[string]string) error {
	s, err := find(list, name)
	if err != nil {
		return err
	}
	if s.made() {
		return httpapi.Problem{Status: http.StatusConflict, Code: "made_here", Message: "the system makes this key itself"}
	}
	if err := record.NewID(id, 0); err != nil {
		return err
	}
	for field := range values {
		if !slices.Contains(s.Fields, field) {
			return httpapi.Wrong(field, "field_wrong", "this secret has no such field")
		}
	}
	for _, field := range s.Fields {
		v := values[field]
		switch {
		case v == "":
			return httpapi.Wrong(field, "field_missing", "this field is empty")
		case v != strings.TrimSpace(v) || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }):
			return httpapi.Wrong(field, "field_wrong", "this text has spaces at an end or signs that cannot be read")
		case strings.HasPrefix(name, "hook-") && len(v) < 16:
			return httpapi.Wrong(field, "secret_short", "the key for a signature has at least 16 signs")
		}
	}
	// It is written down first: what is in the Vault can then always be found
	// and taken out again.
	place := s.Base + "/" + id.String()
	if _, err := i.Pool.Exec(ctx, `INSERT INTO secrets.value (place, secret, put_by) VALUES ($1, $2, $3)`, place, name, actor.ID); err != nil {
		if database.Code(err) == "23505" {
			return httpapi.Problem{Status: http.StatusConflict, Code: "value_there", Message: "this value was sent already"}
		}
		return err
	}
	err = i.Vault.Put(ctx, place, maps.Clone(values))
	if errors.Is(err, vault.ErrUnreachable) {
		return Away
	}
	return err
}

// Away: nothing can be changed while the Vault does not answer.
var Away = httpapi.Problem{Status: http.StatusServiceUnavailable, Code: "vault_away", Message: "the secrets vault does not answer; try again later"}

// Use makes a saved value the one that counts.
func Use(ctx context.Context, tx pgx.Tx, i *program.Institution, list []Secret, c change.Record, name string, in coreapi.SecretInput) (int, error) {
	s, err := find(list, name)
	if err != nil {
		return 0, err
	}
	if s.made() {
		if in.Value != nil {
			return 0, httpapi.Problem{Status: http.StatusConflict, Code: "made_here", Message: "the system makes this key itself"}
		}
		return renew(ctx, tx, c, s, in.Version, in.EveryDays, string(in.Reason))
	}
	if in.Value == nil {
		return 0, httpapi.Wrong("value", "field_missing", "this field is empty")
	}
	all, err := read(ctx, tx)
	if err != nil {
		return 0, err
	}
	now, changed := all[name]
	if !changed { // the one from the script, if there is one, is now the previous
		_, there, err := i.Vault.SavedAt(ctx, s.Base)
		if errors.Is(err, vault.ErrUnreachable) {
			return 0, Away
		}
		if err != nil {
			return 0, err
		}
		if there {
			now.Place = s.Base
		}
		if _, err := tx.Exec(ctx, `INSERT INTO secrets.value (place, secret, put_at) VALUES ($1, $2, '-infinity') ON CONFLICT DO NOTHING`, s.Base, name); err != nil {
			return 0, err
		}
	}
	place := s.Base + "/" + in.Value.String()
	var fits bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT FROM secrets.value WHERE place = $1 AND secret = $2 AND put_by = $3 AND gone_at IS NULL)`,
		place, name, c.Actor.ID).Scan(&fits); err != nil {
		return 0, err
	}
	if !fits || place == now.Place {
		return 0, httpapi.Wrong("value", "value_gone", "this value is not in the vault any more; type it again")
	}
	keep := time.Duration(in.KeepHours) * time.Hour
	next := saved{Place: place, EveryDays: in.EveryDays, Reason: string(in.Reason)}
	if now.Place != "" {
		next.Previous, next.PreviousUntil = &now.Place, until(max(keep, overlap))
	}
	return point(ctx, tx, c, name, in.Version, next)
}

func until(d time.Duration) *time.Time { t := time.Now().Add(d); return &t }

// Back uses the value before again, as long as it is kept.
func Back(ctx context.Context, tx pgx.Tx, c change.Record, name string, version int) (int, error) {
	all, err := read(ctx, tx)
	if err != nil {
		return 0, err
	}
	s, changed := all[name]
	if !changed {
		return 0, record.NotFound
	}
	if s.Previous == nil || *s.Previous == s.Place || !s.PreviousUntil.After(time.Now()) {
		return 0, httpapi.Problem{Status: http.StatusConflict, Code: "value_gone", Message: "the value before is not in the vault any more"}
	}
	return point(ctx, tx, c, name, version, saved{Place: *s.Previous, EveryDays: s.EveryDays, Reason: s.Reason})
}

func point(ctx context.Context, tx pgx.Tx, c change.Record, name string, version int, to saved) (int, error) {
	var who *uuid.UUID
	if c.Actor.Kind != change.System {
		who = &c.Actor.ID
	}
	return record.Save(ctx, tx, c, audit.Line{Record: "secrets.secret"}, version, map[string]error{"secret_pkey": record.Changed},
		func() (*named, error) {
			all, err := read(ctx, tx)
			if s, there := all[name]; there {
				return &named{name, s}, err
			}
			return nil, err
		}, func() error {
			return record.Write(ctx, tx, version, `
				INSERT INTO secrets.secret (name, place, previous, previous_until, every_days, reason, changed_by, change_id, version)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9 + 1)`, `
				UPDATE secrets.secret SET place = $2, previous = $3, previous_until = $4, every_days = $5, reason = $6, changed_by = $7,
					change_id = $8, changed_at = clock_timestamp(), version = version + 1 WHERE name = $1 AND version = $9`,
				name, to.Place, to.Previous, to.PreviousUntil, to.EveryDays, to.Reason, who, c.ID)
		})
}

type named struct {
	Name string `json:"name"`
	saved
}

// renew asks the background work for a new key between two programs. The
// value before stays beside it in the same place.
func renew(ctx context.Context, tx pgx.Tx, c change.Record, s Secret, version, days int, reason string) (int, error) {
	if err := ask(ctx, tx, c, "door", s.Name); err != nil {
		return 0, err
	}
	return point(ctx, tx, c, s.Name, version, saved{Place: s.Base, Previous: &s.Base, PreviousUntil: until(doorOverlap), EveryDays: days, Reason: reason})
}

var errWaits = httpapi.Problem{Status: http.StatusConflict, Code: "already_waits", Message: "this is being done at the moment"}

func ask(ctx context.Context, tx pgx.Tx, c change.Record, what, name string) error {
	added, err := tx.Exec(ctx, `INSERT INTO secrets.work (what, name, change_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, what, name, c.ID)
	if err == nil && added.RowsAffected() == 0 {
		return errWaits
	}
	return err
}
