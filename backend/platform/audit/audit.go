// Package audit keeps the record of who did what, when, with the values
// before and after. A line is saved in the same transaction as the change,
// and the database refuses a change without one.
package audit

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/reach"
)

// Line tells what happened to one record. Old is empty for a new record, New
// for one that is gone. Personal data goes in sealed; a plain personal.Text
// gives an error.
type Line struct {
	Record   string // module.record, for example "organisation.branch"
	ID       uuid.UUID
	Office   uuid.UUID
	Old, New any
}

func values(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}

func number(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// Changed saves what a change did to one record. A change that touches
// several records calls it for each. A change outside the offices for which
// the right counts is refused here, whatever the operation looked at before.
func Changed(ctx context.Context, tx pgx.Tx, c change.Record, l Line) error {
	if err := reach.Check(ctx, l.Office); err != nil {
		return err
	}
	before, err := values(l.Old)
	if err != nil {
		return err
	}
	after, err := values(l.New)
	if err != nil {
		return err
	}
	if before == nil && after == nil {
		return errors.New("audit: a change needs the values before or after")
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO platform.audit_line
			(kind, change_id, action, actor_kind, actor_id, office_id, origin, record_type, record_id, old_values, new_values)
		VALUES ('change', $1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		c.ID, c.Action, c.Actor.Kind, c.Actor.ID, number(l.Office), origin(c.Actor), l.Record, number(l.ID), before, after)
	return err
}

type Kind string

const (
	// Look: somebody opened hidden data, a report or an export.
	Look Kind = "look"
	// Refused: somebody tried what they may not do.
	Refused Kind = "refused"
)

// Noted saves something that changed no data. Details may be empty.
func Noted(ctx context.Context, q database.Querier, kind Kind, name action.Name, actor change.Actor, l Line) error {
	details, err := values(l.New)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `
		INSERT INTO platform.audit_line
			(kind, action, actor_kind, actor_id, office_id, origin, record_type, record_id, new_values)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		kind, name, actor.Kind, actor.ID, number(l.Office), origin(actor), l.Record, number(l.ID), details)
	return err
}

func origin(a change.Actor) *string {
	if a.Origin == "" {
		return nil
	}
	return &a.Origin
}
