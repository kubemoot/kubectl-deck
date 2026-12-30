//go:build !windows

package execx

import (
	"os"
	"syscall"
	"testing"
)

func TestAProgramEndedByASignalExitsWithItsNumberAbove128(t *testing.T) {
	const killed = 128 + 9
	status, err := Attached(helper(t, "killed"), nil, nil, nil, nil, nil)
	if err != nil || status != killed {
		t.Fatalf("%d %v, want %d", status, err, killed)
	}
}

func TestOnlyInterruptAndTerminationArePassedToTheProgram(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		in, feed, err := os.Pipe() // a file: any other reader would keep the wait open until it ended
		if err != nil {
			t.Fatal(err)
		}
		signals := make(chan os.Signal, 2)
		signals <- syscall.SIGHUP // would end the program with another status, were it passed on
		signals <- sig
		status, err := Attached(helper(t, "stdin"), nil, in, nil, nil, signals)
		_ = feed.Close()
		if err != nil || status != 128+int(sig) {
			t.Errorf("%v: %d %v", sig, status, err)
		}
	}
}
