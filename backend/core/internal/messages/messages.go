// Package messages owns which messages exist, their texts, the ways they are
// sent and the connections to other services. It saves a message together
// with the change it tells about; the message program collects and delivers
// it. No change ever waits for a message.
package messages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"binascore.local/backend/platform/action"
	"binascore.local/backend/platform/config"
	"binascore.local/backend/platform/database"
	"binascore.local/backend/platform/inside"
	"binascore.local/backend/platform/personal"
)

// Actions of this module for the role matrix.
func Actions() []action.Definition {
	return []action.Definition{
		{Name: Chooses, Kind: action.Guest, Text: "A client chooses how messages come"},
		{Name: "messages.rule.view", Kind: action.View, Text: "See message texts"},
		{Name: "messages.rule.save", Kind: action.Change, Text: "Change a message text and how it is sent"},
		{Name: "messages.quiet_hours.view", Kind: action.View, Text: "See the quiet hours"},
		{Name: "messages.quiet_hours.save", Kind: action.Change, Text: "Change the quiet hours"},
		{Name: "messages.delivery.view", Kind: action.View, Text: "See the delivery report"},
		{Name: "messages.connection.view", Kind: action.View, Text: "See the external services"},
		{Name: "messages.connection.save", Kind: action.Change, Text: "Change an external service"},
		{Name: "messages.connection.test", Kind: action.Change, Check: action.Apart, Text: "Send a test through an external service"},
		{Name: "messages.hook.view", Kind: action.View, Text: "See hooks"},
		{Name: "messages.hook.save", Kind: action.Change, Text: "Add or change a hook"},
	}
}

// Kind is one kind of message. The module that sends it describes it here,
// with a text to start with, in English.
type Kind struct {
	Kind   string // module.message, for example "access.sign_in_code"
	Name   string
	Group  string
	Class  inside.Class
	Fields []Field
	// The ways until somebody changes them.
	First       []string
	Second      string
	SecondAfter int // seconds
	Title, Body string
	// Optional says that the institution may switch it off.
	Optional bool
	own      bool // the words come with each message, so it is in no list
}

// Field stands in a text as [name].
type Field struct{ Name, Text, Sample string }

// EventType is something a hook can listen to.
type EventType struct{ Type, Text string }

type Module struct {
	kinds   []Kind
	events  []EventType
	message *inside.Other
	cfg     config.Config
}

var kindName = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)

// New refuses a kind that is described wrongly or twice.
func New(cfg config.Config, message *inside.Other, events []EventType, lists ...[]Kind) (*Module, error) {
	m := &Module{events: events, message: message, cfg: cfg}
	for _, k := range slices.Concat(lists...) {
		if _, twice := m.find(k.Kind); twice || !kindName.MatchString(k.Kind) {
			return nil, fmt.Errorf("message %q: a wrong name or used twice", k.Kind)
		}
		if err := k.check(k.First, k.Second, k.SecondAfter); err != nil {
			return nil, fmt.Errorf("message %s: %w", k.Kind, err)
		}
		if err := k.checkText(k.Title, k.Body); err != nil {
			return nil, fmt.Errorf("message %s: %w", k.Kind, err)
		}
		m.kinds = append(m.kinds, k)
	}
	return m, nil
}

func (m *Module) find(kind string) (Kind, bool) {
	i := slices.IndexFunc(m.kinds, func(k Kind) bool { return k.Kind == kind })
	if i < 0 {
		return Kind{}, false
	}
	return m.kinds[i], true
}

// To is who gets a message. Who has no phone or no address is left out there.
type To struct {
	Phone, Email personal.Text
	Language     string
}

const outgoing = "messages.outgoing"

type content struct {
	Phone  string            `json:"phone,omitempty"`
	Email  string            `json:"email,omitempty"`
	Values map[string]string `json:"values"`
}

// Send saves a message in the transaction of what it tells about. It goes out
// after that is saved, or never if it is not saved.
func (m *Module) Send(ctx context.Context, tx pgx.Tx, keys *personal.Keys, kind string, to To, values map[string]string) (uuid.UUID, error) {
	k, known := m.find(kind)
	if !known || k.Class == inside.CodeClass {
		return uuid.Nil, fmt.Errorf("messages: %q cannot be sent this way", kind)
	}
	names := map[string]bool{}
	for _, f := range k.Fields {
		names[f.Name] = true
	}
	for name := range maps.Keys(values) {
		if !names[name] {
			return uuid.Nil, fmt.Errorf("messages: %s has no field %q", kind, name)
		}
	}
	if len(values) != len(names) {
		return uuid.Nil, fmt.Errorf("messages: %s needs a value for each of its fields", kind)
	}
	if k.Optional {
		var off bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM messages.rule WHERE kind = $1 AND cardinality(first) = 0)`, kind).Scan(&off); err != nil || off {
			return uuid.Nil, err
		}
	}
	b, err := json.Marshal(content{to.Phone.Reveal(), to.Email.Reveal(), readable(values)})
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	sealed, err := keys.Seal(outgoing, id.String(), personal.New(string(b)))
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO messages.outgoing (id, kind, language, sealed) VALUES ($1, $2, $3, $4)`, id, kind, to.Language, sealed)
	return id, err
}

// Outgoing gives the next messages to the message program. Like events, it
// leaves out what is newer than a transaction that still runs.
func Outgoing(ctx context.Context, q database.Querier, keys *personal.Keys, after inside.Place, limit int) ([]inside.Message, error) {
	rows, err := q.Query(ctx, `
		SELECT transaction_id::text::bigint, position, id, kind, language, sealed, recorded_at, bulk_id FROM messages.outgoing
		WHERE (transaction_id, position) > ($1::bigint::text::xid8, $2) AND transaction_id < pg_snapshot_xmin(pg_current_snapshot())
		ORDER BY transaction_id, position LIMIT $3`, int64(after.Transaction), after.Position, limit)
	if err != nil {
		return nil, err
	}
	type row struct {
		inside.Message
		sealed []byte
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (m row, err error) {
		return m, r.Scan(&m.Place.Transaction, &m.Place.Position, &m.ID, &m.Kind, &m.Language, &m.sealed, &m.CreatedAt, &m.Bulk)
	})
	if err != nil {
		return nil, err
	}
	out := make([]inside.Message, 0, len(list))
	for _, m := range list {
		t, err := keys.Open(ctx, outgoing, m.ID.String(), m.sealed)
		if err != nil {
			return nil, err
		}
		var c content
		if err := json.Unmarshal([]byte(t.Reveal()), &c); err != nil {
			return nil, err
		}
		m.Phone, m.Email, m.Values = c.Phone, c.Email, c.Values
		out = append(out, m.Message)
	}
	return out, nil
}

// ErrNoCode: neither SMS company took the code. The person can use an
// authenticator app or a recovery code.
var ErrNoCode = errors.New("messages: the code could not be sent")
