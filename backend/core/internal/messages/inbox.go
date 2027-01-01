package messages

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/audit"
	"binascore.local/backend/platform/change"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/listing"
	"binascore.local/backend/platform/personal"
	"binascore.local/backend/platform/record"
)

// Chooses is how a client says on which ways messages come.
const Chooses action.Name = "messages.own.choice"

const inbox = "messages.inbox"

// Letter is one message in the app of a client.
type Letter struct {
	ID        uuid.UUID
	Kind      string
	Title     string
	Text      string
	CreatedAt time.Time
	Read      bool
}

// Keep puts a message into the inbox of a client, with the words of the SMS.
func (m *Module) Keep(ctx context.Context, tx pgx.Tx, k *personal.Keys, client uuid.UUID, language, kind string, values map[string]string) error {
	t, _, err := m.Text(ctx, tx, kind, language, values)
	if err != nil {
		return err
	}
	b, err := json.Marshal([2]string{t.Title, t.Body})
	if err != nil {
		return err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	sealed, err := k.Seal(inbox, id.String(), personal.New(string(b)))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO messages.inbox (id, client_id, kind, sealed) VALUES ($1, $2, $3, $4)`, id, client, kind, sealed)
	return err
}

// Inbox gives the messages of a client, the newest first.
func Inbox(ctx context.Context, q database.Querier, k *personal.Keys, client uuid.UUID, cursor *string) (out []Letter, next *string, err error) {
	_, before, err := listing.ReadCursor(cursor)
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.Query(ctx, `SELECT id, kind, sealed, created_at, read_at IS NOT NULL FROM messages.inbox WHERE client_id = $1 AND ($2::uuid IS NULL OR id < $2) ORDER BY id DESC LIMIT $3`, client, before, noticesPerPage+1)
	if err != nil {
		return nil, nil, err
	}
	sealed := [][]byte{}
	out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (l Letter, err error) {
		var s []byte
		err = r.Scan(&l.ID, &l.Kind, &s, &l.CreatedAt, &l.Read)
		sealed = append(sealed, s)
		return l, err
	})
	if err != nil {
		return nil, nil, err
	}
	if len(out) > noticesPerPage {
		out = out[:noticesPerPage]
		next = listing.Cursor{ID: out[noticesPerPage-1].ID}.Text()
	}
	for n := range out {
		t, err := k.Open(ctx, inbox, out[n].ID.String(), sealed[n])
		if err != nil {
			return nil, nil, err
		}
		var words [2]string
		if err := json.Unmarshal([]byte(t.Reveal()), &words); err != nil {
			return nil, nil, err
		}
		out[n].Title, out[n].Text = words[0], words[1]
	}
	return out, next, nil
}

// Waiting counts what a client did not read yet, to 100 at most.
func Waiting(ctx context.Context, q database.Querier, client uuid.UUID) (n int, err error) {
	return n, q.QueryRow(ctx, `SELECT count(*) FROM (SELECT FROM messages.inbox WHERE client_id = $1 AND read_at IS NULL LIMIT 100) x`, client).Scan(&n)
}

// ReadInbox says that a client has seen everything up to a message.
func ReadInbox(ctx context.Context, q database.Querier, client, until uuid.UUID) error {
	_, err := q.Exec(ctx, `UPDATE messages.inbox SET read_at = clock_timestamp() WHERE client_id = $1 AND id <= $2 AND read_at IS NULL`, client, until)
	return err
}

// Ways are how messages reach a client besides the inbox.
type Ways struct {
	SMS   bool `json:"sms"`
	Email bool `json:"email"`
}

func WaysOf(ctx context.Context, q database.Querier, client uuid.UUID) (w Ways, err error) {
	w = Ways{true, true}
	err = q.QueryRow(ctx, `SELECT sms, email FROM messages.choice WHERE client_id = $1`, client).Scan(&w.SMS, &w.Email)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return w, err
}

func SaveWays(ctx context.Context, tx pgx.Tx, c change.Record, client uuid.UUID, w Ways) error {
	line := func() (*Ways, error) {
		now, err := WaysOf(ctx, tx, client)
		return &now, err
	}
	_, err := record.Save(ctx, tx, c, audit.Line{Record: "messages.choice", ID: client}, 0, nil, line, func() error {
		_, err := tx.Exec(ctx, `INSERT INTO messages.choice (client_id, sms, email, change_id) VALUES ($1, $2, $3, $4) ON CONFLICT (client_id) DO UPDATE SET sms = $2, email = $3, change_id = $4`, client, w.SMS, w.Email, c.ID)
		return err
	})
	return err
}

// MustGo says whether a message goes out whatever a client chose: codes and
// what is about safety.
func (m *Module) MustGo(kind string) bool {
	k, known := m.find(kind)
	return known && slices.Contains([]inside.Class{inside.CodeClass, inside.SecurityClass}, k.Class)
}

// Code says whether a message carries a code. Codes never stand in the inbox.
func (m *Module) Code(kind string) bool {
	k, known := m.find(kind)
	return known && k.Class == inside.CodeClass
}
