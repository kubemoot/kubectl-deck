package cmd

import (
	"context"
	"errors"
	"slices"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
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

// StopOtherForward stops the forward with the id, which another deck holds, after the person said yes in the panel.
func (c *controller) StopOtherForward(ctx context.Context, id string) (string, error) {
	records := c.s.Locks.List(ctx)
	i := slices.IndexFunc(records, func(r lock.Record) bool { return r.Stem == id })
	if i < 0 {
		return "", errors.New("that forward is no longer up")
	}
	var s stopper.Stopper
	if c.newStopper != nil {
		s = c.newStopper(c.s.Locks)
	} else {
		s = stopper.New(c.s.Locks)
	}
	result := s.Stop(ctx, records[i:i+1])[0]
	if result.Outcome == stopper.NotStopped {
		return "", errors.New(stopWords(result))
	}
	return stopWords(result), nil
}
