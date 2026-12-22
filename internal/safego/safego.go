// Package safego starts goroutines that cannot print a panic value. A panic value can carry text from a credential
// path, and Go prints it, with its stack, when a goroutine panics unrecovered. Every goroutine in deck starts through
// Go, and main recovers through Recover, so the value never reaches the terminal: the person sees one generic line.
package safego

import (
	"errors"
	"os"
	"sync"
)

// Message is all deck prints for a panic.
const Message = "kubectl-deck: internal error (the details are withheld because they could hold a credential)\n"

// ExitCode is the process exit status after a panic.
const ExitCode = 2

// report and exit are replaced by tests.
var (
	mu     sync.Mutex
	report = func() { _, _ = os.Stderr.WriteString(Message) }
	exit   = os.Exit
)

// Recover is deferred at the top of a goroutine or of main. A panic is reported as the generic message and ends the
// process with ExitCode; the panic value is dropped, never formatted.
func Recover() {
	if recover() == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	report()
	exit(ExitCode)
}

// Go runs f in a new goroutine with Recover deferred.
func Go(f func()) {
	go func() {
		defer Recover()
		f()
	}()
}

// ErrPanic is the error a recovered command reports. It carries no panic value.
var ErrPanic = errors.New("internal error (the details are withheld because they could hold a credential)")

// Cmd wraps the function a Bubble Tea command runs. Bubble Tea runs commands in its own goroutines and prints a
// recovered panic with its value and stack, so a command that calls into the session or the credentials goes through
// Cmd: a panic becomes the message onPanic builds from ErrPanic, with no value and no stack.
func Cmd[M any](f func() M, onPanic func(error) M) func() M {
	return func() (msg M) {
		defer func() {
			if recover() != nil {
				msg = onPanic(ErrPanic)
			}
		}()
		return f()
	}
}
