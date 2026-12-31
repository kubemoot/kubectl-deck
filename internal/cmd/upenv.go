package cmd

import (
	"fmt"
	"io"
)

const (
	outputEnv = "env"
	// envReady is the line that says every variable has been written.
	envReady = "# " + upReady
)

// writeEnvLine writes the variable of the address of a forward that is up, or waits for its first use; a line of
// anything else writes nothing, and the ready line is a comment.
func writeEnvLine(w io.Writer, l upLine) error {
	var err error
	switch l.State {
	case upReady:
		_, err = fmt.Fprintln(w, envReady)
	case upUp, upReused, string(upWaiting):
		_, err = fmt.Fprintf(w, "%s%s%s=%s\n", envPrefix, envName(l.Name), envURL, envAddress(l.Address))
	}
	return err
}
