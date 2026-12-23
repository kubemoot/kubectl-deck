package portholder

import (
	"context"
	"errors"
)

// Verifier answers two questions about one process, before deck signals it: what program it runs, and whether it listens
// on a port. An error means the system did not say, which is neither a yes nor a no.
type Verifier interface {
	// Program is the path or name of the program the process runs.
	Program(ctx context.Context, pid int) (string, error)
	// Holds says whether the process listens on the local port.
	Holds(ctx context.Context, pid, port int) (bool, error)
}

// ErrCannotVerify says this system gives deck no way to read a process.
var ErrCannotVerify = errors.New("this system does not say what a process is")
