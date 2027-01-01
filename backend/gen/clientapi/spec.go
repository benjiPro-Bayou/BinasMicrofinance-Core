// Package clientapi is made from contracts/api/client.yaml, except this file.
package clientapi

import _ "embed"

// Spec is a copy of the agreement, so the program can check each request
// against it. Made by: make generate
//
//go:embed client.gen.yaml
var Spec []byte
