//go:build darwin

package portholder

import "github.com/kubemoot/kubectl-deck/internal/execx"

// OS looks the port up with lsof, which shows the user's own processes without root.
func OS(run execx.Runner) Finder { return Lsof{Run: run} }
