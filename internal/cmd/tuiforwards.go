package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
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

// StopOtherForward asks the deck that holds the forward with the id to stop it, after the person said yes in the panel to
// the deck with the pid and port.
func (c *controller) StopOtherForward(ctx context.Context, id string, pid, port int) (string, error) {
	record, err := c.heldAs(ctx, id, pid, port)
	if err != nil {
		return "", err
	}
	results := c.newAsker(c.s.Locks).Ask(ctx, record)
	if results[0].Outcome == stopper.Unanswered {
		return "", fmt.Errorf("%w (pid %d)", tui.ErrNoAnswer, pid)
	}
	return stopSummary(results)
}

// StopOtherDeck ends the deck that holds the forward with the id, which did not answer.
func (c *controller) StopOtherDeck(ctx context.Context, id string, pid, port int) (string, error) {
	record, err := c.heldAs(ctx, id, pid, port)
	if err != nil {
		return "", err
	}
	return stopSummary(c.newStopper(c.s.Locks).Stop(ctx, record))
}

// heldAs is the record with the id, while the deck with the pid still holds it on the port.
func (c *controller) heldAs(ctx context.Context, id string, pid, port int) ([]lock.Record, error) {
	records := c.s.Locks.List(ctx)
	i := slices.IndexFunc(records, func(r lock.Record) bool { return r.Stem == id })
	if i < 0 {
		return nil, errors.New("that forward is no longer up")
	}
	if records[i].PID != pid || records[i].LocalPort != port {
		return nil, errors.New("another deck holds that forward now, so nothing was stopped; press s again")
	}
	return records[i : i+1], nil
}

// StoppedElsewhere says which forwards of this menu another terminal stopped since the last call.
func (c *controller) StoppedElsewhere() []string {
	var out []string
	for _, n := range c.s.TakeStopNotes() {
		out = append(out, sanitize.Line(n.Words()))
	}
	return out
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
