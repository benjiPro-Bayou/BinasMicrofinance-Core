package inside

import "github.com/google/uuid"

// What the app asks about aliases and private names. Who is signed in comes
// with the token.

// OwnAlias gives the client an alias or changes one. ID is made by the app, and
// Version is 0 for a new one. The PIN is asked because it says where money goes.
type OwnAlias struct {
	Token    string      `json:"token"`
	PIN      string      `json:"pin"`
	ID       uuid.UUID   `json:"id"`
	Version  int         `json:"version"`
	Kind     string      `json:"kind"`
	Value    string      `json:"value,omitempty"`
	Accounts []uuid.UUID `json:"accounts"`
	Wide     bool        `json:"wide"`
}

// OwnAliasStep does something with an alias: a new state, or the code.
type OwnAliasStep struct {
	Token   string    `json:"token"`
	PIN     string    `json:"pin,omitempty"`
	ID      uuid.UUID `json:"id"`
	Version int       `json:"version,omitempty"`
	State   string    `json:"state,omitempty"`
	Code    string    `json:"code,omitempty"`
}

// OwnSearch looks for who is paid with an alias.
type OwnSearch struct {
	Token    string `json:"token"`
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

// OwnNames are the names that only the client sees.
type OwnNames struct {
	Accounts  map[uuid.UUID]string `json:"accounts"`
	Receivers []Receiver           `json:"receivers"`
}

// Receiver is somebody who gets money again: an alias, a number here, or a
// number at another bank.
type Receiver struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name,omitempty"`
	Alias  string    `json:"alias,omitempty"`
	Bank   uuid.UUID `json:"bank"`
	Number string    `json:"number,omitempty"`
	Shown  string    `json:"shown,omitempty"` // the name that the search or the bank gave
}

// OwnName names an own account; an empty name takes it away.
type OwnName struct {
	Token   string    `json:"token"`
	Account uuid.UUID `json:"account"`
	Name    string    `json:"name"`
}

type OwnReceiver struct {
	Token    string   `json:"token"`
	Receiver Receiver `json:"receiver"`
	Remove   bool     `json:"remove,omitempty"`
}
