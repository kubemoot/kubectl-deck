//go:build !windows

package execx

import (
	"os"
	"syscall"
)

const (
	// endedByBase is added to the number of what ended a program to give its exit status, as a shell does.
	endedByBase = 128
	// endedByMask is the part of a Unix wait status that holds that number.
	endedByMask = 0x7f
)

// exitCode is the exit status of a program that ran.
func exitCode(state *os.ProcessState) int {
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return endedByBase + int(ws)&endedByMask
	}
	return state.ExitCode()
}
