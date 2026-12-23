//go:build darwin

package portholder

import "github.com/kubemoot/kubectl-deck/internal/execx"

// Verify reads a process with ps and lsof, which macOS ships.
func Verify(run execx.Runner) Verifier { return Lsof{Run: run} }
