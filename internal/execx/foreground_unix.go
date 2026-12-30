//go:build !windows

package execx

import (
	"os"

	"golang.org/x/sys/unix"
)

// TerminalDelivers says whether the terminal gives the program its Ctrl+C itself: the terminal interrupts every process
// of its foreground process group, so that is so when the program is in this process's group and that group is in the
// foreground, whatever the streams are redirected to. Who sent a signal cannot be told portably, so an interrupt sent
// some other way to this process alone, while it is in the foreground, is not passed on either; and a signal sent to the
// whole group from elsewhere, other than an interrupt in the foreground, reaches the program twice.
func TerminalDelivers(pid int) bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false // no controlling terminal
	}
	defer func() { _ = tty.Close() }()
	foreground, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return false
	}
	group, err := unix.Getpgid(pid)
	return err == nil && inForeground(group, unix.Getpgrp(), foreground)
}

// inForeground says the program's group is this process's, and the terminal's foreground one.
func inForeground(program, own, foreground int) bool { return program == own && own == foreground }
