package cmd

import (
	"context"
	"strconv"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// LiveForwards lists the forwards that are up in every terminal, for the f overlay.
func (c *controller) LiveForwards(ctx context.Context) tui.ForwardList {
	list := c.s.LiveForwards(ctx)
	out := tui.ForwardList{Stale: list.Stale, Starting: list.Starting, Up: make([]tui.ForwardLine, len(list.Up))}
	for i, f := range list.Up {
		out.Up[i] = forwardLine(f)
	}
	return out
}

func forwardLine(f session.LiveForward) tui.ForwardLine {
	holder := holderAnotherDeck
	if f.ThisTerminal {
		holder = holderThisTerminal
	}
	return tui.ForwardLine{
		Entry: sanitize.Line(f.Entry), Target: sanitize.Line(f.Namespace + "/" + f.Target), Context: sanitize.Line(f.Context),
		LocalPort: f.LocalPort, Holder: holder, Detail: holderDetail(f), Started: f.Started, Stoppable: f.Stoppable, ID: f.Stem,
	}
}

// holderDetail names the deck that holds a forward this deck does not: its pid and terminal.
func holderDetail(f session.LiveForward) string {
	if f.Stoppable {
		return ""
	}
	parts := []string{"pid " + strconv.Itoa(f.PID)}
	if f.Terminal != "" {
		parts = append(parts, sanitize.Line(f.Terminal))
	}
	return strings.Join(parts, ", ")
}

// StopForward stops the forward this deck holds.
func (c *controller) StopForward(id string) (string, error) {
	if err := c.s.StopForwardStem(id); err != nil {
		return "", err
	}
	return "forward stopped", nil
}
