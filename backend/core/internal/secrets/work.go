package secrets

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"binascore.local/backend/gen/coreapi"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/httpapi"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/program"
)

// Worker does what the Vault must do after an approval, and what is due.
type Worker struct {
	List func(ctx context.Context, i *program.Institution) ([]Secret, error)
	// NewDataKey makes the message program close new texts with a new key.
	NewDataKey func(ctx context.Context, i *program.Institution) error
	// Due tells those who can change a secret that its day comes.
	Due func(ctx context.Context, i *program.Institution, about, name string, on time.Time) error
	// Begin starts a change that nobody asked for.
	Begin func(ctx context.Context, tx pgx.Tx, name string) (change.Record, error)
}

// Work does all that waits. Several servers may run it at the same time.
func (w Worker) Work(ctx context.Context, i *program.Institution) error {
	for {
		more, err := w.next(ctx, i)
		if err != nil {
			return err
		}
		if !more {
			break
		}
	}
	return clean(ctx, i)
}

// next does one step. When the answer of the Vault is lost, the step is done
// again: one more version of a key does no harm.
func (w Worker) next(ctx context.Context, i *program.Institution) (more bool, err error) {
	return more, pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		var id, what, name string
		var step int
		err := tx.QueryRow(ctx, `
			SELECT id::text, what, name, step FROM secrets.work WHERE done_at IS NULL ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &what, &name, &step)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		more = true
		last := true
		switch {
		case what == "door":
			err = i.Vault.RenewDoor(ctx, doorPlace(i.Code, name))
		case step == 0:
			for _, k := range keys {
				if k.name == name {
					err = i.Vault.Rotate(ctx, k.inVault(i.Code))
				}
			}
			last = name == "core-audit"
		case name == "message-data":
			err = w.NewDataKey(ctx, i)
		default:
			err = w.dataKey(ctx, tx, i)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE secrets.work SET step = step + 1, done_at = CASE WHEN $2 THEN clock_timestamp() END WHERE id = $1::uuid`, id, last)
		return err
	})
}

// dataKey closes new personal data with a new key. The other servers take it
// over within a minute, and old values keep theirs.
func (w Worker) dataKey(ctx context.Context, tx pgx.Tx, i *program.Institution) error {
	version, err := personal.AddKey(ctx, tx, i.Vault, keys[0].inVault(i.Code))
	if err != nil {
		return err
	}
	c, err := w.Begin(ctx, tx, "platform.data_key.create")
	if err != nil {
		return err
	}
	return audit.Changed(ctx, tx, c, audit.Line{Record: "platform.data_key", New: map[string]int{"version": version}})
}

// doorPlace is where the key between two programs lies.
func doorPlace(institution, name string) string { return "inside-" + institution + "/" + name }

// Doors are the keys between the programs.
func Doors(institution string) []Secret {
	return []Secret{
		{Name: "core-message", Text: "Key between core and messages", Base: doorPlace(institution, "core-message"), UsedBy: []string{"core", "message"}, Needed: true},
		{Name: "core-report", Text: "Key between core and reports", Base: doorPlace(institution, "core-report"), UsedBy: []string{"core", "report"}, Needed: true},
		{Name: "core-client", Text: "Key between core and the client app", Base: doorPlace(institution, "core-client"), UsedBy: []string{"core", "client"}, Needed: true},
		{Name: "core-partner", Text: "Key between core and partners", Base: doorPlace(institution, "core-partner"), UsedBy: []string{"core", "partner"}, Needed: true},
	}
}

// clean takes out what nothing uses any more: a value whose time is over, one
// that a newer one replaced, and one whose change nobody approved.
func clean(ctx context.Context, i *program.Institution) error {
	if err := pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT place FROM secrets.secret WHERE previous = place AND previous_until < clock_timestamp() FOR UPDATE SKIP LOCKED`)
		if err != nil {
			return err
		}
		doors, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, place := range doors {
			if err := i.Vault.SettleDoor(ctx, place); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE secrets.secret SET previous = NULL, previous_until = NULL WHERE place = ANY($1) AND previous = place`, doors)
		return err
	}); err != nil {
		return err
	}
	if _, err := i.Pool.Exec(ctx, `
		UPDATE secrets.secret SET previous = NULL, previous_until = NULL WHERE previous <> place AND previous_until < clock_timestamp()`); err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT v.place FROM secrets.value v LEFT JOIN secrets.secret s ON s.name = v.secret
			WHERE v.gone_at IS NULL AND v.place IS DISTINCT FROM s.place AND v.place IS DISTINCT FROM s.previous
				AND (v.put_at < s.changed_at OR v.put_at < clock_timestamp() - interval '30 days')
			LIMIT 50 FOR UPDATE OF v SKIP LOCKED`)
		if err != nil {
			return err
		}
		gone, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, place := range gone {
			if err := i.Vault.Remove(ctx, place); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE secrets.value SET gone_at = clock_timestamp() WHERE place = ANY($1)`, gone)
		return err
	})
}

// LookAtDates reminds of a secret whose day comes, and changes the keys
// between the programs, which need no person.
func (w Worker) LookAtDates(ctx context.Context, i *program.Institution) error {
	list, err := w.List(ctx, i)
	if err != nil {
		return err
	}
	states, err := List(ctx, i, list, nobody)
	if err != nil {
		return err
	}
	for n, s := range states {
		if s.NextAt == nil || !list[n].Needed {
			continue
		}
		if list[n].made() {
			if s.NextAt.Before(time.Now()) {
				err = pgx.BeginFunc(ctx, i.Pool, func(tx pgx.Tx) error {
					c, err := w.Begin(ctx, tx, string(Save))
					if err != nil {
						return err
					}
					_, err = renew(ctx, tx, c, list[n], s.Version, s.EveryDays, string(coreapi.Planned))
					return err
				})
				var p httpapi.Problem
				if errors.As(err, &p) { // another server was faster
					err = nil
				}
			}
		} else if s.State != coreapi.Good {
			err = w.Due(ctx, i, "secret "+s.Name+" "+s.ChangedAt.UTC().Format(time.DateOnly), s.Text, *s.NextAt)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
