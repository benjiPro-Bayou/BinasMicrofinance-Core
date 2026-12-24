// Package events saves what happened together with the change itself, so a
// crash cannot lose it. Other modules and programs read the events in order
// and remember how far they came, so one that was down continues where it
// stopped. An event can be read twice and must be recognised by its ID.
package events

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/day"
)

// Event has the same outer form for every program; see contracts/events.
type Event struct {
	ID uuid.UUID `json:"id"`
	// Type is module.record.happened, for example "ledger.journal_entry.posted".
	Type string `json:"type"`
	// Version goes up when the payload changes in a way that breaks a reader.
	// The old version is then sent as well until every reader has moved.
	Version      int             `json:"version"`
	ChangeID     uuid.UUID       `json:"change_id"`
	BusinessDate day.Date        `json:"business_date"`
	RecordedAt   time.Time       `json:"recorded_at"`
	Payload      json.RawMessage `json:"payload"`
	Cursor       Cursor          `json:"-"`
}

// Append saves an event in the transaction of the change.
func Append(ctx context.Context, tx pgx.Tx, c change.Record, kind string, version int, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO platform.event (type, version, change_id, business_date, payload)
		VALUES ($1, $2, $3, $4, $5)`, kind, version, c.ID, c.BusinessDate, body)
	return err
}

// Cursor is the place of the last event a reader has finished. The zero
// Cursor is the beginning.
type Cursor struct {
	Transaction uint64
	Position    int64
}

// After gives the next events. It leaves out events of transactions that are
// newer than one still running, because that one would otherwise be stepped
// over when it is saved.
func After(ctx context.Context, q database.Querier, c Cursor, limit int) ([]Event, error) {
	rows, err := q.Query(ctx, `
		SELECT transaction_id::text::bigint, position, id, type, version, change_id, business_date, recorded_at, payload
		FROM platform.event
		WHERE (transaction_id, position) > ($1::bigint::text::xid8, $2)
		  AND transaction_id < pg_snapshot_xmin(pg_current_snapshot())
		ORDER BY transaction_id, position
		LIMIT $3`, int64(c.Transaction), c.Position, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Event, error) {
		var e Event
		var transaction int64
		err := row.Scan(&transaction, &e.Cursor.Position, &e.ID, &e.Type, &e.Version, &e.ChangeID,
			&e.BusinessDate, &e.RecordedAt, &e.Payload)
		e.Cursor.Transaction = uint64(transaction)
		return e, err
	})
}

// Page gives the events of some types after a place, and the place to go on
// from, also when none of the events that happened is of these types.
func Page(ctx context.Context, q database.Querier, c Cursor, types map[string]bool, limit int) ([]Event, Cursor, error) {
	list, err := After(ctx, q, c, limit)
	if err != nil {
		return nil, c, err
	}
	var wanted []Event
	for _, e := range list {
		c = e.Cursor
		if types[e.Type] {
			wanted = append(wanted, e)
		}
	}
	return wanted, c, nil
}

// Now is the place of a reader who wants only what happens from here on.
func Now(ctx context.Context, q database.Querier) (Cursor, error) {
	var next int64
	err := q.QueryRow(ctx, `SELECT pg_snapshot_xmin(pg_current_snapshot())::text::bigint`).Scan(&next)
	return Cursor{Transaction: uint64(max(next-1, 0)), Position: 1<<63 - 1}, err
}
