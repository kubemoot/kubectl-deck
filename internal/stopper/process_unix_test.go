//go:build !windows

package stopper

import (
	"os"
	"syscall"
	"testing"
)

// checkTerminated wants the polite signal, so the deck runs its own cleanup.
func checkTerminated(t *testing.T, state *os.ProcessState) {
	t.Helper()
	status, ok := state.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGTERM {
		t.Fatalf("%v", state)
	}
}
