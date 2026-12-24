// Package coreapi is made from contracts/api/core.yaml, except this file.
package coreapi

import _ "embed"

// Spec is a copy of the agreement, so the program can check each request
// against it. Made by: make generate
//
//go:embed core.gen.yaml
var Spec []byte
