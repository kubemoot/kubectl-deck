//go:build windows

package execx

import (
	"os"
	"os/exec"
)

// passOn does nothing on Windows: the console delivers Ctrl+C, Ctrl+Break and its closing to every program attached to
// it, the one deck started included, and Windows has no signal to hand on beyond that.
func passOn(*exec.Cmd, os.Signal) {
	// Nothing to pass on: see above.
}
