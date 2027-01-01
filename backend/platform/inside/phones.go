package inside

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// CoreClient is the key between the core and the program for clients.
func CoreClient() *Keys {
	return &Keys{Name: func(institution string) string { return "inside-" + institution + "/core-client" }}
}

// PhoneFacts is what an app tells about the phone: nothing of contacts,
// photos, messages or other apps.
type PhoneFacts struct {
	Model         string `json:"model"`
	System        string `json:"system"` // android or ios
	SystemVersion string `json:"system_version"`
	AppVersion    string `json:"app_version"`
	Hint          string `json:"hint,omitempty"` // from the system, the same after the app was installed again
	ChangedSystem bool   `json:"changed_system,omitempty"`
	ChangedApp    bool   `json:"changed_app,omitempty"`
}

// PhoneChallenge is signed by a phone, once.
type PhoneChallenge struct {
	Nonce  string    `json:"nonce"`
	EndsAt time.Time `json:"ends_at"`
}

// PhoneProof is made with the key that never leaves the phone.
type PhoneProof struct {
	Nonce     string `json:"nonce"`
	Signature []byte `json:"signature"` // ECDSA with P-256 and SHA-256, in ASN.1
}

// What a phone signs for. A proof for one thing is of no use for another.
const (
	SignsJoin     = "join"
	SignsNewPhone = "new-phone"
	SignsIn       = "sign-in"
	SignsForgot   = "forgot"
	SignsLook     = "question"
	SignsAnswer   = "answer"
)

// PhoneText is what a phone signs: where, what for, the challenge, and what
// it is about.
func PhoneText(institution, what, nonce string, about ...string) []byte {
	return []byte(strings.Join(append([]string{"binas-core", institution, what, nonce}, about...), "\n"))
}

// PhoneKey reads the public key of a phone.
func PhoneKey(der []byte) (*ecdsa.PublicKey, error) {
	any, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, err
	}
	key, fits := any.(*ecdsa.PublicKey)
	if !fits || key.Curve != elliptic.P256() {
		return nil, errors.New("inside: the key of a phone must be P-256")
	}
	return key, nil
}

// Signed says whether the key of a phone made this signature.
func Signed(der, text, signature []byte) bool {
	key, err := PhoneKey(der)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(text)
	return ecdsa.VerifyASN1(key, sum[:], signature)
}

// PhoneJoin asks for access to the app. About: the account number and the
// user name, as they are written here.
type PhoneJoin struct {
	Key       []byte     `json:"key"`
	Phone     PhoneFacts `json:"phone"`
	Proof     PhoneProof `json:"proof"`
	Account   string     `json:"account"`
	FirstName string     `json:"first_name"`
	LastName  string     `json:"last_name"`
	Mobile    string     `json:"mobile"`
	Email     string     `json:"email,omitempty"`
	Username  string     `json:"username"`
	Password  string     `json:"password"`
	Language  string     `json:"language,omitempty"` // of the app, for the SMS
	Origin    string     `json:"origin,omitempty"`
}

// PhoneNew asks to use the app on another phone. About: the user name.
type PhoneNew struct {
	Key      []byte     `json:"key"`
	Phone    PhoneFacts `json:"phone"`
	Proof    PhoneProof `json:"proof"`
	Username string     `json:"username"`
	Password string     `json:"password"`
	Language string     `json:"language,omitempty"` // of the app, for the SMS
	Origin   string     `json:"origin,omitempty"`
}

// PhoneForgot asks for a new PIN or password on the phone in use, with the
// other one of the two. About: the number of the phone and what.
type PhoneForgot struct {
	Number   string     `json:"number"`
	Client   uuid.UUID  `json:"client"`
	Proof    PhoneProof `json:"proof"`
	What     string     `json:"what"` // pin or password
	Other    string     `json:"other"`
	Language string     `json:"language,omitempty"` // of the app, for the SMS
	Origin   string     `json:"origin,omitempty"`
}

// The steps of a try.
const (
	StepCode     = "code"
	StepPIN      = "pin"
	StepPassword = "password"
	StepProof    = "proof"
	StepWaiting  = "waiting"
	StepDone     = "done"
	StepRefused  = "refused"
)

// PhoneTry says what comes next. The token is given only once.
type PhoneTry struct {
	Token    string     `json:"token,omitempty"`
	Kind     string     `json:"kind"`
	Step     string     `json:"step"`
	Number   string     `json:"number"` // of the phone
	Client   uuid.UUID  `json:"client"`
	Proof    string     `json:"proof,omitempty"`
	Proofs   []string   `json:"proofs,omitempty"`    // what the client can choose
	Shown    int        `json:"shown,omitempty"`     // the same number stands on the old phone
	Until    *time.Time `json:"until,omitempty"`     // for the code, or for the yes of the old phone
	Visit    bool       `json:"visit,omitempty"`     // the client is asked to come to a branch
	TestCode string     `json:"test_code,omitempty"` // only in a test copy
}

// PhoneStep goes one step on, with what this step asks for.
type PhoneStep struct {
	Token    string       `json:"token"`
	Code     string       `json:"code,omitempty"`
	PIN      string       `json:"pin,omitempty"`
	Password string       `json:"password,omitempty"`
	Proof    string       `json:"proof,omitempty"` // old_phone, papers or branch
	Papers   []PhonePaper `json:"papers,omitempty"`
}

// PhonePaper is a picture: the front and the back of the ID, and the face.
type PhonePaper struct {
	Name    string `json:"name"`
	Content []byte `json:"content"`
}

// PhoneSignIn opens the app. About: the number of the phone and the client.
type PhoneSignIn struct {
	Number string     `json:"number"`
	Client uuid.UUID  `json:"client"`
	Phone  PhoneFacts `json:"phone"`
	Proof  PhoneProof `json:"proof"`
	PIN    string     `json:"pin"`
	Origin string     `json:"origin,omitempty"`
}

// PhoneStart is what the app needs before anybody signs in.
type PhoneStart struct {
	Name         string          `json:"name"`
	Color        string          `json:"color"`
	Logo         string          `json:"logo,omitempty"`
	MainLanguage string          `json:"main_language"`
	Languages    []PhoneLanguage `json:"languages"`
	OldestApp    string          `json:"oldest_app"`
	Test         bool            `json:"test"`
}

type PhoneLanguage struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// PhoneSpeaks sets the language in which the client gets messages.
type PhoneSpeaks struct {
	Token    string `json:"token"`
	Language string `json:"language"`
}

// PhoneToken names a session.
type PhoneToken struct {
	Token string `json:"token"`
}

// PhoneUser is who is signed in, and for how long without doing anything.
type PhoneUser struct {
	Token        string    `json:"token,omitempty"`
	Client       uuid.UUID `json:"client"`
	Registration uuid.UUID `json:"registration"`
	Name         string    `json:"name"`
	Number       string    `json:"number"`
	IdleSeconds  int       `json:"idle_seconds"`
	LowerMost    string    `json:"lower_most,omitempty"` // in a day, in this currency
	LowerUntil   string    `json:"lower_until,omitempty"`
	Currency     string    `json:"currency,omitempty"`
}

// PhoneLook is the phone in use, which asks whether another one wants to come
// in. It needs no PIN. About: the number of the phone.
type PhoneLook struct {
	Number string     `json:"number"`
	Proof  PhoneProof `json:"proof"`
}

type PhoneQuestions struct {
	Items []PhoneQuestion `json:"items"`
}

type PhoneQuestion struct {
	ID       uuid.UUID `json:"id"`
	Client   uuid.UUID `json:"client"`
	Shown    int       `json:"shown"`
	Model    string    `json:"model"`
	AskedAt  time.Time `json:"asked_at"`
	YesUntil time.Time `json:"yes_until"`
	MayYes   bool      `json:"may_yes"` // the new phone waits for this yes
}

// PhoneAnswer lets the new phone in or stops it. About: the number of the
// phone, the question, and yes or no.
type PhoneAnswer struct {
	Number   string     `json:"number"`
	Proof    PhoneProof `json:"proof"`
	Question uuid.UUID  `json:"question"`
	Yes      bool       `json:"yes"`
}

type PhoneDone struct {
	Done bool `json:"done"`
}

// PhoneList is the phones of the client who is signed in.
type PhoneList struct {
	Items []PhoneOfClient `json:"items"`
}

type PhoneOfClient struct {
	Registration uuid.UUID  `json:"registration"`
	This         bool       `json:"this"`
	Model        string     `json:"model"`
	Number       string     `json:"number"` // whole for this phone, the last signs for others
	State        string     `json:"state"`
	Since        *time.Time `json:"since,omitempty"`
	Until        *time.Time `json:"until,omitempty"`
}

// PhoneStop blocks a phone that is lost, or takes this one out. The PIN is
// asked again.
type PhoneStop struct {
	Token        string    `json:"token"`
	Registration uuid.UUID `json:"registration"`
	Reason       string    `json:"reason"` // lost, stolen, sold, or by_client to take this phone out
	PIN          string    `json:"pin"`
}

// PhoneSecret changes the PIN or the password while signed in.
type PhoneSecret struct {
	Token string `json:"token"`
	What  string `json:"what"` // pin or password
	Old   string `json:"old"`
	New   string `json:"new"`
}

// PhoneAccounts is what may be seen in the app.
type PhoneAccounts struct {
	Items []PhoneAccount `json:"items"`
}

type PhoneAccount struct {
	ID       uuid.UUID `json:"id"`
	Number   string    `json:"number"`
	Product  string    `json:"product"`
	Currency string    `json:"currency"`
	Free     string    `json:"free"`
}
