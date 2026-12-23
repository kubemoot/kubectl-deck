//go:build !linux && !darwin && !windows

package portholder

import (
	"context"

	"github.com/kubemoot/kubectl-deck/internal/execx"
)

// Verify has no way to read a process here, so deck signals none.
func Verify(_ execx.Runner) Verifier { return unread{} }

type unread struct{}

func (unread) Program(context.Context, int) (string, error) { return "", ErrCannotVerify }

func (unread) Holds(context.Context, int, int) (bool, error) { return false, ErrCannotVerify }
