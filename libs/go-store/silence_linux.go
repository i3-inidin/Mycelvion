// How the kernel ends a connection on which nothing is confirmed any more.

package store

import (
	"errors"
	"syscall"
)

// userTimeout is TCP_USER_TIMEOUT of the kernel, which the package syscall does not name.
const userTimeout = 18

// endInSilence lets the kernel end a connection when the other side does not confirm for a while what it
// was sent. Without it that takes about a quarter of an hour.
func endInSilence(_, _ string, connection syscall.RawConn) error {
	var refused error
	err := connection.Control(func(descriptor uintptr) {
		refused = syscall.SetsockoptInt(
			int(descriptor), syscall.IPPROTO_TCP, userTimeout, int(silence.Milliseconds()))
	})
	return errors.Join(err, refused)
}
