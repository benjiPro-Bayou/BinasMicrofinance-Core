// Package record saves one record of a form: with its version, its audit line
// and its event, all in the transaction of the change.
package record

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/events"
	"binascore.local/backend/platform/httpapi"
)

var (
	NotFound = httpapi.Problem{Status: http.StatusNotFound, Code: "not_found", Message: "this record does not exist"}
	Changed  = httpapi.Problem{Status: http.StatusConflict, Code: "changed_meanwhile",
		Message: "somebody else changed this record; read it again and repeat your change"}
)

// ErrVersion: the record has another version than the one read.
var ErrVersion = errors.New("somebody else changed this record")

// Write runs an INSERT for version 0 and an UPDATE for a later one. The
// UPDATE has the version, the last argument, in its condition, so an old form
// changes nothing.
func Write(ctx context.Context, tx pgx.Tx, version int, insert, update string, args ...any) error {
	sql := update
	if version == 0 {
		sql = insert
	}
	done, err := tx.Exec(ctx, sql, append(args, version)...)
	if err != nil {
		return err
	}
	if done.RowsAffected() == 0 {
		return ErrVersion
	}
	return nil
}

// Event is the payload of "<module>.<record>.saved". It holds no values; who
// wants them reads the record.
type Event struct {
	ID      *uuid.UUID `json:"id,omitempty"`
	Version int        `json:"version"`
}

// Save writes one record and its audit line with the values before and after.
// read gives nothing for a record that does not exist yet. rules turns the
// rules that the database itself holds into words for the form.
func Save[T any](ctx context.Context, tx pgx.Tx, c change.Record, l audit.Line, version int, rules map[string]error,
	read func() (*T, error), write func() error) (int, error) {

	before, err := read()
	if err != nil {
		return 0, err
	}
	if before == nil && version > 0 {
		return 0, NotFound
	}
	if err := write(); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && rules[pg.ConstraintName] != nil {
			return 0, rules[pg.ConstraintName]
		}
		if errors.Is(err, ErrVersion) {
			return 0, Changed
		}
		return 0, err
	}
	after, err := read()
	if err != nil {
		return 0, err
	}
	if before != nil {
		l.Old = before
	}
	l.New = after
	if err := audit.Changed(ctx, tx, c, l); err != nil {
		return 0, err
	}
	happened := Event{Version: version + 1}
	if l.ID != uuid.Nil {
		happened.ID = &l.ID
	}
	return version + 1, events.Append(ctx, tx, c, l.Record+".saved", 1, happened)
}

// Texts takes spaces off both ends and refuses an empty or unreadable text.
// The agreement holds the lengths.
func Texts(fields map[string]*string) error {
	for field, t := range fields {
		if t == nil {
			continue
		}
		*t = strings.TrimSpace(*t)
		if *t == "" {
			return httpapi.Wrong(field, "field_missing", "this field is empty")
		}
		if strings.ContainsFunc(*t, func(r rune) bool { return unicode.IsControl(r) || r == unicode.ReplacementChar }) {
			return httpapi.Wrong(field, "field_wrong", "this text has signs that cannot be read")
		}
	}
	return nil
}

// NewID checks the number that the sender made for a new record.
func NewID(id uuid.UUID, version int) error {
	if version == 0 && (id.Version() != 7 || id.Variant() != uuid.RFC4122) {
		return httpapi.Wrong("id", "id_form", "a new record needs a UUID of version 7")
	}
	return nil
}
