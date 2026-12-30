//go:build windows

package execx

import "os"

// exitCode is the exit status of a program that ran.
func exitCode(state *os.ProcessState) int { return state.ExitCode() }
