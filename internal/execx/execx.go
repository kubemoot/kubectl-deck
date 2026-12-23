// Package execx is the one place deck starts another program. A program is always named by an
// argument array: the first element is the program, the rest are its arguments, each one argument
// however it looks. Nothing is run through a shell and nothing is expanded, so a value with a
// semicolon, a quote or a dollar sign stays a plain argument. The architecture rule
// commands-never-run-through-a-shell is checked against this package.
package execx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// DefaultTimeout is the safety net for a program whose output deck waits for. The normal path ends
// when the program exits.
const DefaultTimeout = 60 * time.Second

// ErrNoProgram is returned for an empty argument array.
var ErrNoProgram = errors.New("no program given")

// ErrNotFound is matched by the error of a program that is not on PATH.
var ErrNotFound = errors.New("program not found on PATH")

// Runner starts a program and returns what it wrote to standard output. Its error never carries
// the program's output or arguments, which can hold a credential.
type Runner interface {
	Output(ctx context.Context, argv []string, stdin string) ([]byte, error)
	// Run starts the program with standard output and error discarded and waits for it to exit.
	// A program that hands its work to a background process (xclip) must not be run with its
	// output captured, because the background process keeps the pipe open.
	Run(ctx context.Context, argv []string, stdin string) error
}

// RunnerFunc adapts a function to Runner.
type RunnerFunc func(ctx context.Context, argv []string, stdin string) ([]byte, error)

// Output calls f.
func (f RunnerFunc) Output(ctx context.Context, argv []string, stdin string) ([]byte, error) {
	return f(ctx, argv, stdin)
}

// Run calls f and discards its output.
func (f RunnerFunc) Run(ctx context.Context, argv []string, stdin string) error {
	_, err := f(ctx, argv, stdin)
	return err
}

// OS runs programs on the machine.
type OS struct {
	// Timeout is the safety net; zero means DefaultTimeout.
	Timeout time.Duration
}

// LookPath finds a program on PATH. The result is only a path; nothing is run.
func LookPath(name string) (string, error) { return exec.LookPath(name) }

// Command builds the command for an argument array. It is the only constructor of an exec.Cmd in
// the program.
func Command(ctx context.Context, argv []string) (*exec.Cmd, error) {
	if len(argv) == 0 || argv[0] == "" {
		return nil, ErrNoProgram
	}
	return exec.CommandContext(ctx, argv[0], argv[1:]...), nil //nolint:forbidigo // the single constructor
}

// Output runs argv with stdin and returns standard output. Standard error is discarded.
func (o OS) Output(ctx context.Context, argv []string, stdin string) ([]byte, error) {
	limit := o.Timeout
	if limit == 0 {
		limit = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd, err := Command(ctx, argv)
	if err != nil {
		return nil, err
	}
	if stdin != "" {
		cmd.Stdin = bytes.NewBufferString(stdin)
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, describe(ctx, argv[0], err)
	}
	return out, nil
}

// Run runs argv with stdin and discards its output.
func (o OS) Run(ctx context.Context, argv []string, stdin string) error {
	limit := o.Timeout
	if limit == 0 {
		limit = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd, err := Command(ctx, argv)
	if err != nil {
		return err
	}
	if stdin != "" {
		cmd.Stdin = bytes.NewBufferString(stdin)
	}
	if err := cmd.Run(); err != nil {
		return describe(ctx, argv[0], err)
	}
	return nil
}

// Foreground runs argv attached to the given streams and waits for it to exit.
func Foreground(ctx context.Context, argv []string, in io.Reader, out, errOut io.Writer) error {
	cmd, err := Command(ctx, argv)
	if err != nil {
		return err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	if err := cmd.Run(); err != nil {
		return describe(ctx, argv[0], err)
	}
	return nil
}

// Start runs argv with no streams attached and does not wait for it. Cancelling ctx does not end it.
func Start(ctx context.Context, argv []string) error {
	cmd, err := Command(context.WithoutCancel(ctx), argv)
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return describe(ctx, argv[0], err)
	}
	safego.Go(func() { _ = cmd.Wait() })
	return nil
}

// missingError names a program that is not on PATH.
type missingError struct{ name string }

func (e missingError) Error() string { return e.name + " was not found on PATH" }

// Is matches ErrNotFound.
func (e missingError) Is(target error) bool { return target == ErrNotFound }

// describe names the program (its base name only) and the failure, never its output.
func describe(ctx context.Context, program string, err error) error {
	name := sanitize.Clean(filepath.Base(program))
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("%s did not finish in time", name)
	case errors.As(err, &exit):
		return fmt.Errorf("%s exited with status %d", name, exit.ExitCode())
	case errors.Is(err, exec.ErrNotFound):
		return missingError{name}
	default:
		cause := errors.Unwrap(err)
		if cause == nil {
			cause = err
		}
		return fmt.Errorf("%s could not run: %w", name, cause)
	}
}

// StartDetached starts argv in its own session, detached from this terminal, with stdin fed from
// the given text, and does not wait for it. The program outlives this process and ctx.
func StartDetached(ctx context.Context, argv []string, stdin string) error {
	cmd, err := Command(context.WithoutCancel(ctx), argv)
	if err != nil {
		return err
	}
	if stdin != "" {
		cmd.Stdin = bytes.NewBufferString(stdin)
	}
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return describe(ctx, argv[0], err)
	}
	return cmd.Process.Release()
}
