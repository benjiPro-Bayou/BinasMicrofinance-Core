//go:build !linux

package database

import "syscall"

// The servers run Linux. On the computer of a developer it does not matter.
func giveUp(_, _ string, _ syscall.RawConn) error { return nil }
