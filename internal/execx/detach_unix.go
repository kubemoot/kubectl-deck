//go:build !windows

package execx

import (
	"os/exec"
	"syscall"
)

// detach puts the program in its own session, so closing the terminal does not end it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
