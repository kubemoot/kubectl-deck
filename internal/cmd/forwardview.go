package cmd

import (
	"strconv"
	"strings"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

const (
	holderThisTerminal = "this terminal"
	holderAnotherDeck  = "another deck"
	startedLayout      = "2006-01-02 15:04"
)

// forwardView is a live forward made safe to print, built once so the list command and the overlay say the same words:
// every text field is cleaned, and the holder is worded in one place.
type forwardView struct {
	ID                                                string
	Entry, Context, Namespace, Target, Remote, Holder string
	Terminal, Pod, State, Address                     string
	Port, PID                                         int
	Started                                           time.Time
	Stoppable                                         bool
}

func newForwardView(f session.LiveForward) forwardView {
	holder := holderAnotherDeck
	if f.ThisTerminal {
		holder = holderThisTerminal
	}
	target := f.Target
	if f.As != "" {
		target = f.As
	}
	address := ""
	if f.Changed {
		address = sanitize.Line(f.Address)
	}
	return forwardView{
		Address: address,
		ID:      f.Stem, Entry: sanitize.Line(f.Entry), Context: sanitize.Line(f.Context), Namespace: sanitize.Line(f.Namespace),
		Target: sanitize.Line(target), Pod: sanitize.Line(f.Pod), Remote: sanitize.Line(f.RemotePort), Holder: holder, Terminal: sanitize.Line(f.Terminal),
		State: forwardState(f.Info.State),
		Port:  f.LocalPort, PID: f.PID, Started: f.Started, Stoppable: f.Stoppable,
	}
}

// forwardState is the state of a live forward: up, or waiting for its first use.
func forwardState(recorded string) string {
	if recorded == lock.StateWaiting {
		return recorded
	}
	return string(forward.Up)
}

// name is the entry's name, or the target of a forward whose record has no name.
func (v forwardView) name() string {
	if v.Entry != "" {
		return v.Entry
	}
	return v.where()
}

// where is namespace/target.
func (v forwardView) where() string { return v.Namespace + "/" + v.Target }

// detail names the deck that holds a forward this deck does not: its pid and terminal.
func (v forwardView) detail() string {
	if v.Stoppable {
		return ""
	}
	parts := []string{"pid " + strconv.Itoa(v.PID)}
	if v.Terminal != "" {
		parts = append(parts, v.Terminal)
	}
	return strings.Join(parts, ", ")
}

// holderCell says who holds the forward: this terminal, or another deck with its pid.
func (v forwardView) holderCell() string {
	if v.Holder == holderThisTerminal {
		return v.Holder
	}
	return v.Holder + " (pid " + strconv.Itoa(v.PID) + ")"
}

func (v forwardView) line() tui.ForwardLine {
	return tui.ForwardLine{Entry: v.Entry, Target: v.where(), Context: v.Context, LocalPort: v.Port, Holder: v.Holder, Detail: v.detail(), Started: v.Started, Stoppable: v.Stoppable, ThisTerminal: v.Holder == holderThisTerminal, PID: v.PID, ID: v.ID}
}

func (v forwardView) json() forwardJSON {
	return forwardJSON{
		Entry: v.Entry, Context: v.Context, Namespace: v.Namespace, Target: v.Target, Pod: v.Pod, RemotePort: v.Remote, LocalPort: v.Port,
		Holder: v.Holder, PID: v.PID, Terminal: v.Terminal, Started: v.Started.UTC().Format(time.RFC3339), State: v.State, Address: v.Address,
	}
}

func (v forwardView) cells(wide bool) []string {
	cells := []string{cell(v.name()), cell(v.where()), cell(v.Pod), strconv.Itoa(v.Port), v.holderCell(), v.Started.Local().Format(startedLayout)}
	if !wide {
		return cells
	}
	return append(cells, cell(v.Context), cell(v.Remote), strconv.Itoa(v.PID), cell(v.Terminal), v.State)
}
