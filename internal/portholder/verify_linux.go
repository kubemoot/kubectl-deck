//go:build linux

package portholder

import "github.com/kubemoot/kubectl-deck/internal/execx"

// Verify reads a process from /proc.
func Verify(_ execx.Runner) Verifier { return ProcFS{Root: "/proc"} }
