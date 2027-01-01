// Package menus holds the menus with which each portal and channel begins.
// The file is a copy of contracts/menus/menus.json. Run: make generate
package menus

import _ "embed"

//go:embed menus.json
var Content []byte
