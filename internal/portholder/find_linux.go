//go:build linux

package portholder

import "github.com/kubemoot/kubectl-deck/internal/execx"

// OS looks the port up in /proc, for the user's own processes.
func OS(_ execx.Runner) Finder { return ProcFS{Root: "/proc"} }
