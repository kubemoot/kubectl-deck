package execx

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// The ways an attached program ends other than by itself.
var (
	// ErrLeftRunning is that of a second interrupt: the caller goes, and the program is left to end by itself.
	ErrLeftRunning = errors.New("a second interrupt arrived while the program was still running")
	// ErrNotStarted is that of a signal that arrived before the program started, so it was not started.
	ErrNotStarted = errors.New("a signal arrived before the program started")
)

// Relay is what is passed on to an attached program.
type Relay struct {
	// Signals are the interrupts and termination requests this process receives; nil gives none.
	Signals <-chan os.Signal
	// FromTerminal says a terminal delivers an interrupt to the program without this process; nil asks the system.
	FromTerminal func(pid int) bool
	// running says whether the program has not ended; nil asks the system.
	running func(pid int) bool
}

// Attached runs argv with the given streams and with env added to this process's environment, passes on to it what
// relay hears, and returns its exit status. A second interrupt passed on returns ErrLeftRunning without waiting longer,
// and a signal already there returns ErrNotStarted. Any other error means it did not run.
func Attached(argv, env []string, in io.Reader, out, errOut io.Writer, relay Relay) (int, error) {
	ctx := context.Background()
	cmd, err := Command(ctx, argv)
	if err != nil {
		return 0, err
	}
	cmd.Env = append(cmd.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	// A signal already here stops the start. One that comes in the few instructions between this check and Start is
	// read by wait once the program runs; at a terminal it is then taken for one the terminal gave the program, which
	// had not started, so the program runs and a second Ctrl+C reaches it. That window is accepted: closing it would
	// pass on every interrupt that arrives just after Start, which the program already got from the terminal.
	select {
	case <-relay.Signals:
		return 0, ErrNotStarted
	default:
	}
	if err := cmd.Start(); err != nil {
		return 0, describe(ctx, argv[0], err)
	}
	err = relay.wait(cmd)
	var exit *exec.ExitError
	if errors.Is(err, ErrLeftRunning) {
		return 0, err
	}
	if err != nil && !errors.As(err, &exit) {
		return 0, describe(ctx, argv[0], err)
	}
	return exitCode(cmd.ProcessState), nil
}

// wait waits for the program to end, passing on each signal meanwhile.
func (r Relay) wait(cmd *exec.Cmd) error {
	ended := make(chan error, 1)
	safego.Go(func() { ended <- cmd.Wait() })
	interrupts := 0
	for {
		select {
		case err := <-ended:
			return err
		case sig := <-r.Signals:
			if !r.pass(cmd, sig) {
				continue
			}
			if sig == os.Interrupt {
				interrupts++
			}
			if interrupts < 2 {
				continue
			}
			// The second interrupt may arrive as the program ends; then its own status is the answer.
			if !r.stillRunning(cmd.Process.Pid) {
				return <-ended
			}
			return ErrLeftRunning
		}
	}
}

// pass passes the signal on, unless it is an interrupt the terminal gives the program itself, and says whether it did.
// At a terminal a repeated Ctrl+C is then the program's alone to read, as psql and a shell expect.
func (r Relay) pass(cmd *exec.Cmd, sig os.Signal) bool {
	fromTerminal := r.FromTerminal
	if fromTerminal == nil {
		fromTerminal = TerminalDelivers
	}
	if sig == os.Interrupt && fromTerminal(cmd.Process.Pid) {
		return false
	}
	passOn(cmd, sig)
	return true
}

func (r Relay) stillRunning(pid int) bool {
	if r.running != nil {
		return r.running(pid)
	}
	return running(pid)
}
