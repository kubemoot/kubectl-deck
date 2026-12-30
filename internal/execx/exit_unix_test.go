//go:build !windows

package execx

import (
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
)

func TestAProgramEndedByASignalExitsWithItsNumberAbove128(t *testing.T) {
	const killed = 128 + 9
	status, err := Attached(helper(t, "killed"), nil, nil, nil, nil, Relay{})
	if err != nil || status != killed {
		t.Fatalf("%d %v, want %d", status, err, killed)
	}
}

type result struct {
	status int
	err    error
}

// attached runs the helper in the mode given with the relay, and returns once it takes signals. feed is its input.
func attached(t *testing.T, mode string, relay Relay) (done chan result, feed *os.File) {
	t.Helper()
	in, feed := pipe(t) // files: any other reader would keep the wait open until it ended
	said, out := pipe(t)
	argv := helper(t, mode)
	done = make(chan result, 1)
	go func() {
		status, err := Attached(argv, nil, in, out, nil, relay)
		done <- result{status, err}
	}()
	if _, err := io.ReadFull(said, make([]byte, len("ready"))); err != nil {
		t.Fatal(err)
	}
	return done, feed
}

func pipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = r.Close(), w.Close() })
	return r, w
}

func atATerminal(yes bool) func(int) bool { return func(int) bool { return yes } }

func TestOnlyInterruptAndTerminationArePassedToTheProgram(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM} {
		signals := make(chan os.Signal)
		done, _ := attached(t, "ready", Relay{Signals: signals, FromTerminal: atATerminal(false)})
		signals <- syscall.SIGHUP // would end the program with another status, were it passed on
		signals <- sig
		if got := <-done; got.err != nil || got.status != 128+int(sig) {
			t.Errorf("%v: %+v", sig, got)
		}
	}
}

func TestAtATerminalAnInterruptIsNotSentAgainAndTerminationIs(t *testing.T) {
	signals := make(chan os.Signal)
	done, _ := attached(t, "ready", Relay{Signals: signals, FromTerminal: atATerminal(true)})
	signals <- os.Interrupt
	signals <- os.Interrupt
	signals <- syscall.SIGTERM
	if got := <-done; got.err != nil || got.status != 128+int(syscall.SIGTERM) {
		t.Errorf("%+v", got)
	}
}

func TestASecondInterruptLeavesOnlyAProgramThatStillRuns(t *testing.T) {
	for _, stillRunning := range []bool{true, false} {
		signals := make(chan os.Signal)
		relay := Relay{Signals: signals, FromTerminal: atATerminal(false), running: func(int) bool { return stillRunning }}
		done, feed := attached(t, "deaf", relay)
		signals <- os.Interrupt
		signals <- os.Interrupt
		if stillRunning {
			if got := <-done; !errors.Is(got.err, ErrLeftRunning) {
				t.Errorf("running: %+v", got)
			}
			continue
		}
		_ = feed.Close() // the program ends by itself, and its status is the answer
		if got := <-done; got.err != nil || got.status != 0 {
			t.Errorf("ended: %+v", got)
		}
	}
}

func TestASignalThatIsAlreadyThereKeepsTheProgramFromStarting(t *testing.T) {
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	var out strings.Builder
	_, err := Attached(helper(t, "args", "ran"), nil, nil, &out, &out, Relay{Signals: signals})
	if !errors.Is(err, ErrNotStarted) || out.Len() != 0 {
		t.Fatalf("%v %q", err, out.String())
	}
}

func TestTheTerminalReachesOnlyItsForegroundGroup(t *testing.T) {
	for _, c := range []struct {
		program, own, foreground int
		want                     bool
	}{{7, 7, 7, true}, {7, 7, 9, false}, {8, 7, 7, false}, {8, 7, 8, false}} {
		if got := inForeground(c.program, c.own, c.foreground); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestAProgramInAGroupOfItsOwnGetsNothingFromTheTerminal(t *testing.T) {
	argv := helper(t, "stdin")
	in, feed := pipe(t)
	cmd, err := Command(t.Context(), argv)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stdin, cmd.SysProcAttr = in, &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if TerminalDelivers(cmd.Process.Pid) {
		t.Error("the terminal cannot reach a program of another group")
	}
	_ = feed.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
