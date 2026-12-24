package database

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// giveUp ends a connection whose server took nothing for so long. Without it,
// a request to a server that lost its power would wait for a quarter of an hour.
func giveUp(_, _ string, c syscall.RawConn) error {
	var problem error
	err := c.Control(func(fd uintptr) {
		problem = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, int(silence.Milliseconds()))
	})
	if err != nil {
		return err
	}
	return problem
}
