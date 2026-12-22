package cmd

import (
	"context"

	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// LiveForwards lists the forwards that are up in every terminal, for the f overlay.
func (c *controller) LiveForwards(ctx context.Context) tui.ForwardList {
	list := c.s.LiveForwards(ctx)
	out := tui.ForwardList{Notes: list.Notes(), Up: make([]tui.ForwardLine, len(list.Up))}
	for i, f := range list.Up {
		out.Up[i] = newForwardView(f).line()
	}
	return out
}

// StopForward stops the forward this deck holds.
func (c *controller) StopForward(id string) (string, error) {
	if err := c.s.StopForwardStem(id); err != nil {
		return "", err
	}
	return "forward stopped", nil
}
