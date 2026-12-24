package kubeerr

import (
	"net"
	"net/url"
	"os"
	"syscall"
	"testing"
)

// socketError is a failed socket call as the HTTP client returns it, with words no rule matches: Windows words its own.
func socketError(op, call string, errno syscall.Errno) error {
	return &url.Error{Op: "Get", URL: "https://k.example", Err: &net.OpError{Op: op, Net: "tcp", Err: os.NewSyscallError(call, errno)}}
}

func TestASocketErrorIsClassifiedByItsNumberOnEverySystem(t *testing.T) {
	const (
		refused = "connection refused"
		reset   = "connection reset"
		closed  = "the connection was closed"
	)
	for name, c := range map[string]struct {
		err    error
		reason string
	}{
		"refused":                   {socketError("dial", "connect", syscall.ECONNREFUSED), refused},
		"refused on Windows":        {socketError("dial", "connectex", 10061), refused},
		"reset":                     {socketError("read", "read", syscall.ECONNRESET), reset},
		"reset on Windows":          {socketError("read", "wsarecv", 10054), reset},
		"aborted":                   {socketError("read", "read", syscall.ECONNABORTED), closed},
		"aborted on Windows":        {socketError("write", "wsasend", 10053), closed},
		"broken pipe":               {socketError("write", "write", syscall.EPIPE), closed},
		"a dial that fails any way": {socketError("dial", "connectex", 5), "unreachable"},
	} {
		if got := Reachability(c.err); got != NoAnswer {
			t.Errorf("%s: %v, want no answer", name, got)
		}
		if got := Cause(c.err); got != c.reason {
			t.Errorf("%s: %q, want %q", name, got, c.reason)
		}
	}
}

func TestASocketErrorThatDropsNothingIsNotAnUnansweredServer(t *testing.T) {
	if got := Reachability(socketError("read", "read", syscall.EINVAL)); got != Broken {
		t.Fatalf("%v", got)
	}
}
