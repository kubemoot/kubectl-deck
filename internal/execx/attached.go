package execx

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// ErrLeftRunning is that of a second interrupt: the caller goes, and the program is left to end by itself.
var ErrLeftRunning = errors.New("a second interrupt arrived while the program was still running")

// Attached runs argv with the given streams and with env added to this process's environment, passes on to it the
// interrupts and termination requests that arrive on signals, and returns its exit status. A second interrupt returns
// ErrLeftRunning without waiting longer. Any other error means it did not run.
func Attached(argv, env []string, in io.Reader, out, errOut io.Writer, signals <-chan os.Signal) (int, error) {
	ctx := context.Background()
	cmd, err := Command(ctx, argv)
	if err != nil {
		return 0, err
	}
	cmd.Env = append(cmd.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	if err := cmd.Start(); err != nil {
		return 0, describe(ctx, argv[0], err)
	}
	err = wait(cmd, signals)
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
func wait(cmd *exec.Cmd, signals <-chan os.Signal) error {
	ended := make(chan error, 1)
	safego.Go(func() { ended <- cmd.Wait() })
	interrupts := 0
	for {
		select {
		case err := <-ended:
			return err
		case sig := <-signals:
			passOn(cmd, sig)
			if sig == os.Interrupt {
				interrupts++
			}
			if interrupts == 2 {
				return ErrLeftRunning
			}
		}
	}
}
