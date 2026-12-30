//go:build !windows

package cmd

import (
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

// signalUp runs up beside a child in the mode given, and returns when the child takes signals.
func signalUp(t *testing.T, mode string, fromTerminal func(int) bool) (h *harness, done chan error) {
	t.Helper()
	h = upHarness(t)
	// Said by the test: a run of the tests at a terminal would else answer for itself.
	h.app.fromTerminal = fromTerminal
	t.Setenv(childEnv, mode)
	// A file, as the terminal or pipe of a real run is: any other reader would keep the wait open until it ended.
	in, feed, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = feed.Close() })
	done = make(chan error, 1)
	go func() { done <- h.runIn(t, in, "up", "Grafana", "--context", "c", "--", os.Args[0]) }()
	h.out.waitFor("child-ready")
	return h, done
}

// signalDeck sends the signal to this process, which is deck here.
func signalDeck(t *testing.T, sig syscall.Signal) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), sig); err != nil {
		t.Fatal(err)
	}
}

// bystander is a process deck did not start. The function returned says whether it is still unharmed.
func bystander(t *testing.T) func() {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0])
	cmd.Env = append(os.Environ(), childEnv+"=bystander")
	feed, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		_ = feed.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("a process deck did not start was harmed: %v", err)
		}
	}
}

func TestASignalToDeckReachesOnlyTheCommandAndDeckExitsWithItsStatus(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		unharmed := bystander(t)
		h, done := signalUp(t, "signal", noTerminal)
		signalDeck(t, sig)
		if err := <-done; exitStatus(err) != 7 {
			t.Fatalf("%v: %v", sig, err)
		}
		if want := "got " + sig.String() + "\n"; !strings.Contains(h.out.String(), want) {
			t.Errorf("%q lacks %q", h.out, want)
		}
		if !h.handle.isStopped() {
			t.Error("the forward is stopped when the command ends")
		}
		unharmed()
	}
}

func TestASecondInterruptEndsDeckWhileTheCommandRuns(t *testing.T) {
	h, done := signalUp(t, "stubborn", noTerminal)
	signalDeck(t, syscall.SIGINT)
	h.out.waitFor("got interrupt")
	signalDeck(t, syscall.SIGINT)
	if err := <-done; exitStatus(err) != exitInterrupted {
		t.Fatalf("%v", err)
	}
	if !h.handle.isStopped() || !strings.Contains(h.errOut.String(), "left running") {
		t.Errorf("stopped %v, err %q", h.handle.isStopped(), h.errOut)
	}
}

func noTerminal(int) bool { return false }

func TestDeckHearsBothSignalsForTheCommand(t *testing.T) {
	signals, stop := childSignals()
	defer stop()
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		signalDeck(t, sig)
		if got := <-signals; got != sig {
			t.Errorf("heard %v, want %v", got, sig)
		}
	}
}

func TestAtATerminalDeckDoesNotSendTheCommandAnInterruptAgain(t *testing.T) {
	asked := make(chan struct{}, 1)
	h, done := signalUp(t, "signal", func(int) bool {
		asked <- struct{}{}
		return true
	})
	signalDeck(t, syscall.SIGINT)
	<-asked
	signalDeck(t, syscall.SIGTERM)
	if err := <-done; exitStatus(err) != 7 {
		t.Fatal(err)
	}
	if out := h.out.String(); strings.Contains(out, "got interrupt") || !strings.Contains(out, "got terminated") {
		t.Errorf("%q", out)
	}
}
