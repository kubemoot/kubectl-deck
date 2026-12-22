//go:build !linux && !darwin && !windows

package portholder

import "github.com/kubemoot/kubectl-deck/internal/execx"

// OS shows nothing on a system deck has no way to read: the holder stays "a process deck cannot see".
func OS(_ execx.Runner) Finder { return nil }
