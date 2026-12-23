//go:build !windows

package stopper

import (
	"errors"
	"os"
	"syscall"
)

type process struct{ p *os.Process }

// openProcess opens the process and says whether it is alive. Signal 0 delivers nothing.
func openProcess(pid int) (Process, bool) {
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil, false
	}
	if err := p.Signal(syscall.Signal(0)); err != nil && !errors.Is(err, syscall.EPERM) {
		_ = p.Release()
		return nil, false
	}
	return process{p}, true
}

// Terminate asks the process to end, so it stops its forwards as it does on any termination.
func (h process) Terminate() error { return h.p.Signal(syscall.SIGTERM) }

// Release frees the handle.
func (h process) Release() { _ = h.p.Release() }
