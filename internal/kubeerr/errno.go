package kubeerr

import (
	"errors"
	"slices"
	"syscall"
)

// The Winsock error numbers. On Windows a socket fails with these, and the syscall package's ECONNREFUSED, ECONNRESET
// and ECONNABORTED are other values there that errors.Is does not match to them. No other system uses these numbers, so
// they are listed on every system and tested on every system.
const (
	wsaConnAborted = syscall.Errno(10053)
	wsaConnReset   = syscall.Errno(10054)
	wsaConnRefused = syscall.Errno(10061)
)

var (
	refusedErrnos = []error{syscall.ECONNREFUSED, wsaConnRefused}
	resetErrnos   = []error{syscall.ECONNRESET, wsaConnReset}
	// closedErrnos are how a write or a read fails on a connection the other side, or its host, gave up.
	closedErrnos = []error{syscall.ECONNABORTED, wsaConnAborted, syscall.EPIPE}
)

// isAny says the error is, or wraps, one of the errors.
func isAny(err error, targets []error) bool {
	return slices.ContainsFunc(targets, func(t error) bool { return errors.Is(err, t) })
}
