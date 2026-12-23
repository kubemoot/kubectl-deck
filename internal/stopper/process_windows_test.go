package stopper

import (
	"os"
	"testing"
)

// checkTerminated wants the process ended rather than finished by itself.
func checkTerminated(t *testing.T, state *os.ProcessState) {
	t.Helper()
	if state.Success() {
		t.Fatalf("%v", state)
	}
}
