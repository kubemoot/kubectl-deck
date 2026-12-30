package execx

import (
	"context"
	"errors"
	"io"
	"os/exec"
)

// Attached runs argv with the given streams and with env added to this process's environment, and returns its exit
// status. Nothing but the program itself ends it: what a terminal or a console sends to deck it sends to the program
// too. An error means it did not run.
func Attached(argv, env []string, in io.Reader, out, errOut io.Writer) (int, error) {
	ctx := context.Background()
	cmd, err := Command(ctx, argv)
	if err != nil {
		return 0, err
	}
	cmd.Env = append(cmd.Environ(), env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = in, out, errOut
	err = cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return 0, describe(ctx, argv[0], err)
	}
	return exitCode(cmd.ProcessState), nil
}
