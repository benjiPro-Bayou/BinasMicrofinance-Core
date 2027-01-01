package inside

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"binascore.local/backend/platform/events"
)

// What the core and the message program tell each other. Both are released one
// after the other, so a field is only ever added.

// Class decides which line a message waits in and what may hold it back.
type Class string

const (
	CodeClass     Class = "code"     // never waits, never kept
	SecurityClass Class = "security" // first line, at any time
	PaymentClass  Class = "payment"  // second line
	ReminderClass Class = "reminder" // second line, not in the quiet hours
	BulkClass     Class = "bulk"     // last line, not in the quiet hours
)

// The channels. A second SMS company is used only when the first one fails.
const (
	SMS       = "sms"
	SMSSecond = "sms_second"
	Email     = "email"
)

type Text struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	Body     string `json:"body"`
}

// Rule says how one kind of message is sent.
type Rule struct {
	Kind        string   `json:"kind"`
	Class       Class    `json:"class"`
	First       []string `json:"first"`
	Second      string   `json:"second,omitempty"`
	SecondAfter int      `json:"second_after"` // seconds
	TextVersion int      `json:"text_version"`
	Texts       []Text   `json:"texts"`
}

// Connection is one way out. Passwords and keys are in the Vault only.
type Connection struct {
	Name        string `json:"name"` // sms, sms_second, email
	Sender      string `json:"sender"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	Encryption  string `json:"encryption"`
	FromName    string `json:"from_name"`
	FromAddress string `json:"from_address"`
	// Reports is true when the company says whether a message arrived.
	Reports bool `json:"reports"`
	// Secret is the place in the Vault of its password or key.
	Secret string `json:"secret"`
}

type Hook struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Address string    `json:"address"`
	Events  []string  `json:"events"`
	// Secret is the place in the Vault of the key for its signature.
	Secret string `json:"secret"`
}

// MessageSettings is everything the message program needs to know. It keeps
// the last one, so it goes on while the core is away.
type MessageSettings struct {
	MainLanguage string       `json:"main_language"`
	TimeZone     string       `json:"time_zone"`
	QuietFrom    string       `json:"quiet_from"` // 21:00
	QuietUntil   string       `json:"quiet_until"`
	Rules        []Rule       `json:"rules"`
	Connections  []Connection `json:"connections"`
	Hooks        []Hook       `json:"hooks"`
	// Held are messages to many people that were paused, Stopped those that
	// ended for good. What waits of them does not go out.
	Held    []uuid.UUID `json:"held,omitempty"`
	Stopped []uuid.UUID `json:"stopped,omitempty"`
}

// Place is how far a reader has come.
type Place struct {
	Transaction uint64 `json:"transaction"`
	Position    int64  `json:"position"`
}

// Message is one message that the core has saved with its change.
type Message struct {
	ID        uuid.UUID         `json:"id"`
	Place     Place             `json:"place"`
	Kind      string            `json:"kind"`
	Language  string            `json:"language"`
	Phone     string            `json:"phone,omitempty"`
	Email     string            `json:"email,omitempty"`
	Values    map[string]string `json:"values"`
	CreatedAt time.Time         `json:"created_at"`
	// Bulk is set when it is one of a message to many people.
	Bulk *uuid.UUID `json:"bulk,omitempty"`
}

// BulkCount is how the SMS or emails of a message to many people stand.
type BulkCount struct {
	Bulk       uuid.UUID `json:"bulk"`
	Connection string    `json:"connection"`
	State      string    `json:"state"`
	Count      int       `json:"count"`
}

// PlacedEvent is an event with its place.
type PlacedEvent struct {
	Place Place        `json:"place"`
	Event events.Event `json:"event"`
}

// Events is one page. Now is the place to go on from, also when no event of
// the page is for the reader.
type Events struct {
	Items []PlacedEvent `json:"items"`
	Now   Place         `json:"now"`
}

// Code is a one-time code on its way. The message program never saves it.
type Code struct {
	ID       uuid.UUID `json:"id"`
	Kind     string    `json:"kind"`
	Language string    `json:"language"`
	Phone    string    `json:"phone"`
	Email    string    `json:"email,omitempty"` // in place of the phone, when the email is what is proved
	Code     string    `json:"code"`
	EndsAt   time.Time `json:"ends_at"`
}

// Sent is the answer for a code or a test message.
type Sent struct {
	OK      bool   `json:"ok"`
	Problem string `json:"problem,omitempty"`
	// Test is true when the test sender took it, so nothing left the building.
	Test bool `json:"test"`
	// Text is what was sent, for a test message or by the test sender.
	Text  string `json:"text,omitempty"`
	Parts int    `json:"parts,omitempty"`
}

// NewCode is the answer when the first SMS company did not deliver a code.
type NewCode struct {
	// Needed is false when the code was used or ended meanwhile.
	Needed bool      `json:"needed"`
	Code   string    `json:"code,omitempty"`
	EndsAt time.Time `json:"ends_at"`
}

// TestMessage tries one connection.
type TestMessage struct {
	Connection string `json:"connection"`
	To         string `json:"to"`
	Title      string `json:"title"`
	Text       string `json:"text"`
}

// Delivery is one try to reach somebody, for the delivery report.
type Delivery struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	To         string     `json:"to"` // hidden digits
	Connection string     `json:"connection"`
	Second     bool       `json:"second"`
	State      string     `json:"state"`
	Problem    string     `json:"problem,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	SentAt     *time.Time `json:"sent_at,omitempty"`
	Delivered  *time.Time `json:"delivered_at,omitempty"`
	// Text is there only for the test sender, never for a code.
	Text string `json:"text,omitempty"`
}

type Deliveries struct {
	Items []Delivery `json:"items"`
	More  bool       `json:"more"`
}

// DayCount counts the messages since midnight, a moment ago.
type DayCount struct {
	Sent      int `json:"sent"`
	Delivered int `json:"delivered"`
	Second    int `json:"second"`
	Failed    int `json:"failed"`
}

// HookState is how a hook is doing.
type HookState struct {
	ID       uuid.UUID  `json:"id"`
	LastGood *time.Time `json:"last_good,omitempty"`
	Failing  *time.Time `json:"failing_since,omitempty"`
	Problem  string     `json:"problem,omitempty"`
}

// PlaceOf and the methods below keep the two forms of a place together.
func PlaceOf(c events.Cursor) Place { return Place{c.Transaction, c.Position} }

func (p Place) Cursor() events.Cursor {
	return events.Cursor{Transaction: p.Transaction, Position: p.Position}
}

// Text makes a place fit in an address.
func (p Place) Text() string { b, _ := json.Marshal(p); return string(b) }

func ReadPlace(text string) (p Place, err error) {
	if text == "" {
		return p, nil
	}
	err = json.Unmarshal([]byte(text), &p)
	return p, err
}

// SecretPlace is where a password or key lies in the Vault. A core of the release
// before does not say it; then it is where the script of the server put it.
func SecretPlace(told, institution, name string) string {
	if told == "" {
		return "message-" + institution + "/" + name
	}
	return told
}

// NewDataKey answers "POST /data-keys": the version of the new key with which
// the message program closes texts from now on.
type NewDataKey struct {
	Version int `json:"version"`
}
