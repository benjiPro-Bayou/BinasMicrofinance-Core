package inside

import (
	"time"

	"github.com/google/uuid"
)

// What is set for a partner, as the partner program needs it. The names in the
// JSON are those of the agreement (contracts/api/core.yaml), so the core hands
// its settings over as they are.

// PartnerField fills one field of the partner, either with one of our values
// or with the same text in every message.
type PartnerField struct {
	Ours   string  `json:"ours,omitempty"`
	Fixed  *string `json:"fixed,omitempty"`
	Theirs string  `json:"theirs"`
	Change string  `json:"change,omitempty"`
	Length int     `json:"length,omitempty"`
}

// PartnerRead says where something stands in the answer.
type PartnerRead struct {
	What   string `json:"what"`
	Theirs string `json:"theirs"`
}

// PartnerAnswer says what a code of the partner means.
type PartnerAnswer struct {
	Theirs string `json:"theirs"`
	Result string `json:"result"`
	Why    string `json:"why,omitempty"`
}

// PartnerService is one thing the partner can do for us.
type PartnerService struct {
	Service    string          `json:"service"`
	On         bool            `json:"on"`
	Method     string          `json:"method"`
	Path       string          `json:"path"`
	AnswerPath string          `json:"answer_path,omitempty"` // where the partner leaves the answer to a file
	Fields     []PartnerField  `json:"fields"`
	Reads      []PartnerRead   `json:"reads"`
	Answers    []PartnerAnswer `json:"answers"`
}

// What became of a message to a partner.
const (
	ResultPaid    = "paid"
	ResultFailed  = "failed"
	ResultUnknown = "unknown"  // it may have arrived, so nothing is sent again
	ResultNotSent = "not_sent" // the partner surely did not get it
)

// PartnerLine is how a partner is reached, for tests or for real payments.
type PartnerLine struct {
	Code        string `json:"code"`   // of the partner
	Secret      string `json:"secret"` // its place in the Vault
	Test        bool   `json:"test"`
	Type        string `json:"type"`
	Address     string `json:"address"`
	SignIn      string `json:"sign_in"`
	KeyHeader   string `json:"key_header,omitempty"`
	TokenPath   string `json:"token_path,omitempty"`
	WaitSeconds int    `json:"wait_seconds"`
	Signed      bool   `json:"signed"`
	HostKey     string `json:"host_key,omitempty"` // of a server for files
}

// PartnerFetch asks for a file of the day that a partner left for us.
type PartnerFetch struct {
	Line PartnerLine `json:"line"`
	Path string      `json:"path"`
}

// PartnerFile is its content, or a short word why there is none.
type PartnerFile struct {
	Content []byte `json:"content,omitempty"`
	Problem string `json:"problem,omitempty"`
}

// PartnerResult is what came of one message.
type PartnerResult struct {
	Result string            `json:"result"`
	Code   string            `json:"code,omitempty"`
	Why    string            `json:"why,omitempty"`
	Found  map[string]string `json:"found,omitempty"`
	// Problem is a short word of ours when there was no readable answer.
	Problem string `json:"problem,omitempty"`
	TookMs  int    `json:"took_ms"`
}

// PartnerCall asks the partner program to send one message. The number makes it
// safe to ask twice: the second time the answer is what came of the first.
type PartnerCall struct {
	ID         uuid.UUID         `json:"id"`
	PartnerID  uuid.UUID         `json:"partner_id"`
	Line       PartnerLine       `json:"line"`
	Service    PartnerService    `json:"service"`
	MovesMoney bool              `json:"moves_money"`
	Tries      int               `json:"tries"` // for a question that moves no money
	Reference  string            `json:"reference"`
	Amount     string            `json:"amount"`
	Values     map[string]string `json:"values"`
}

// PartnerPreview asks how a message would look. It sends nothing.
type PartnerPreview struct {
	Type    string            `json:"type"`
	Service PartnerService    `json:"service"`
	Values  map[string]string `json:"values"`
}

type PartnerPreviewed struct {
	Head string `json:"head"`
	Body string `json:"body"`
}

// PartnerMessage is one line of the record. An empty result is on its way.
type PartnerMessage struct {
	ID        uuid.UUID `json:"id"`
	At        time.Time `json:"at"`
	Service   string    `json:"service"`
	Test      bool      `json:"test"`
	Came      bool      `json:"came"` // the partner asked us
	Reference string    `json:"reference"`
	Amount    string    `json:"amount"`
	TookMs    *int      `json:"took_ms"`
	Result    *string   `json:"result"`
	Code      string    `json:"code"`
	Problem   string    `json:"problem"`
	Sent      string    `json:"sent"`
	Answered  string    `json:"answered"`
}

type PartnerMessages struct {
	Items []PartnerMessage `json:"items"`
	More  bool             `json:"more"`
}

// PartnerHealth counts the payments since a moment, without tests.
type PartnerHealth struct {
	Payments int         `json:"payments"`
	Paid     int         `json:"paid"`
	Failed   int         `json:"failed"`
	Unknown  int         `json:"unknown"` // with those on their way
	UsualMs  *int        `json:"usual_ms"`
	Hours    map[int]int `json:"hours"` // since the moment: 0 is the first hour
}

// CorePartner is the key between the core and the partner program.
func CorePartner() *Keys {
	return &Keys{Name: func(institution string) string { return "inside-" + institution + "/core-partner" }}
}

// PartnerAccess is how a partner may ask us. The partner program reads it from
// the core and opens its door to the outside by it.
type PartnerAccess struct {
	ID         uuid.UUID `json:"id"`
	On         bool      `json:"on"` // real payments may come
	Addresses  []string  `json:"addresses"`
	May        []string  `json:"may"`
	PerMinute  int       `json:"per_minute"`
	TestSecret string    `json:"test_secret"` // their places in the Vault
	LiveSecret string    `json:"live_secret"`
}

// PartnerArrival is money that a partner brings for a client.
type PartnerArrival struct {
	Test       bool   `json:"test"`
	Reference  string `json:"reference"`
	Number     string `json:"number"`
	Amount     string `json:"amount"`
	Currency   string `json:"currency"`
	FromName   string `json:"from_name"`
	FromNumber string `json:"from_number,omitempty"`
	FromBank   string `json:"from_bank,omitempty"`
	Note       string `json:"note,omitempty"`
}

// PartnerArrived says that the money is in the account.
type PartnerArrived struct {
	Reference string `json:"reference"` // ours
	Status    string `json:"status"`
}

// PartnerAsksName asks who owns an account of ours.
type PartnerAsksName struct {
	Test     bool   `json:"test"`
	Number   string `json:"number"`
	Currency string `json:"currency,omitempty"`
}

type PartnerHearsName struct {
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

// PartnerBalance is what the partner has with us.
type PartnerBalance struct {
	Currency string `json:"currency"`
	Balance  string `json:"balance"`
	Free     string `json:"free"`
}

// PartnerReturn is money that a partner gives back for a payment of ours.
type PartnerReturn struct {
	Test           bool   `json:"test"`
	Reference      string `json:"reference"`
	FirstReference string `json:"first_reference"` // ours, of the payment
	Amount         string `json:"amount"`
	Reason         string `json:"reason"`
}

// PartnerAsksPerson changes a ticket of a mini app into a code for the client.
type PartnerAsksPerson struct {
	Test   bool   `json:"test"`
	Ticket string `json:"ticket"`
}

type PartnerHearsPerson struct {
	Person uuid.UUID `json:"person"`
	Name   string    `json:"name,omitempty"` // only when the client agreed
	Phone  string    `json:"phone,omitempty"`
}

// PartnerOrder is what a client will pay in a mini app.
type PartnerOrder struct {
	Test     bool       `json:"test"`
	Number   string     `json:"number"`
	Amount   string     `json:"amount"`
	Currency string     `json:"currency"`
	Text     string     `json:"text"`
	Person   *uuid.UUID `json:"person,omitempty"`
	Minutes  int        `json:"minutes,omitempty"`
}

type PartnerOrderState struct {
	Number    string `json:"number"`
	State     string `json:"state"`
	Reference string `json:"reference,omitempty"` // ours, of the payment
	Returned  string `json:"returned"`
}
