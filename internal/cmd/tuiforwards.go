package cmd

import (
	"context"
	"errors"
	"fmt"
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
		out.Up[i].StopsWith = len(lock.AlsoHeld(list.All, []lock.Record{f.Record}))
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

// StopOtherForward stops the forward with the id, which another deck holds, after the person said yes in the panel to the
// deck with the pid and port.
func (c *controller) StopOtherForward(ctx context.Context, id string, pid, port int) (string, error) {
	records := c.s.Locks.List(ctx)
	i := slices.IndexFunc(records, func(r lock.Record) bool { return r.Stem == id })
	if i < 0 {
		return "", errors.New("that forward is no longer up")
	}
	if records[i].PID != pid || records[i].LocalPort != port {
		return "", errors.New("another deck holds that forward now, so nothing was stopped; press s again")
	}
	return stopSummary(c.newStopper(c.s.Locks).Stop(ctx, records[i:i+1]))
}

// stopSummary is the panel's one line for the stop of a forward and of what its deck held with it; the first forward left
// running is the error.
func stopSummary(results []stopper.Result) (string, error) {
	if i := slices.IndexFunc(results, func(r stopper.Result) bool { return r.Outcome == stopper.NotStopped }); i >= 0 {
		return "", errors.New(stopWords(results[i]))
	}
	text := stopWords(results[0])
	if more := len(results) - 1; more > 0 {
		text += fmt.Sprintf(" (and %d more its deck held)", more)
	}
	return text, nil
}
