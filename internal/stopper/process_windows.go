//go:build windows

package stopper

import "os"

type process struct{ p *os.Process }

// openProcess opens a handle to the process, which fails when no process has the id.
func openProcess(pid int) (Process, bool) {
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil, false
	}
	return process{p}, true
}

// Terminate ends that process alone. Windows has no polite signal to a process in another console, so the deck does not
// run its own cleanup: the system releases its lock and ports, and the record is removed by the stop that asked.
func (h process) Terminate() error { return h.p.Kill() }

// Release frees the handle.
func (h process) Release() { _ = h.p.Release() }
