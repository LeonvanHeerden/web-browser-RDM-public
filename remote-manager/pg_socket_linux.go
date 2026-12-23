package main

import (
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// pgSocketOptions ends a connection to the database whose data was not confirmed for 30 seconds.
func pgSocketOptions(network, _ string, c syscall.RawConn) error {
	if strings.HasPrefix(network, "tcp") {
		return c.Control(func(fd uintptr) {
			_ = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, 30000) // #nosec G115 -- a file descriptor
		})
	}
	return nil
}
