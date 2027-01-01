package inside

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
	Service string          `json:"service"`
	On      bool            `json:"on"`
	Method  string          `json:"method"`
	Path    string          `json:"path"`
	Fields  []PartnerField  `json:"fields"`
	Reads   []PartnerRead   `json:"reads"`
	Answers []PartnerAnswer `json:"answers"`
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
	Code        string `json:"code"` // of the partner; its secret has this name
	Test        bool   `json:"test"`
	Type        string `json:"type"`
	Address     string `json:"address"`
	SignIn      string `json:"sign_in"`
	KeyHeader   string `json:"key_header,omitempty"`
	TokenPath   string `json:"token_path,omitempty"`
	WaitSeconds int    `json:"wait_seconds"`
	Signed      bool   `json:"signed"`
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
