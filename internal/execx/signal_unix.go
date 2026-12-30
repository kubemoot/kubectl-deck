//go:build !windows

package execx

import (
	"os"
	"os/exec"
	"syscall"
)

// passOn passes SIGINT or SIGTERM, and no other signal, to the program this package started as cmd and still holds. It
// is the one signal outside the stopper package the rule signals-only-a-verified-deck allows.
func passOn(cmd *exec.Cmd, sig os.Signal) {
	if sig != os.Interrupt && sig != syscall.SIGTERM {
		return
	}
	// A program that has ended takes none.
	_ = cmd.Process.Signal(sig)
}
