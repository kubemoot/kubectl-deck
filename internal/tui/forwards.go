package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const (
	keyForwards    = keys.Forwards
	keyStopForward = "s"
	forwardsTitle  = "Forwards that are up, in every terminal"
	startedLayout  = "2006-01-02 15:04"
)

// ForwardLine is one forward that is up, as the overlay shows it. The controller fills the strings from the lock
// records; the overlay cleans them again before it draws them.
type ForwardLine struct {
	Entry, Target, Context string
	LocalPort              int
	// Holder says who holds it: "this terminal", or "another deck" with Detail naming its pid and terminal.
	Holder, Detail string
	Started        time.Time
	// Stoppable is true when this deck started the forward and can stop it.
	Stoppable bool
	// ID names the forward to the controller.
	ID string
}

// ForwardList is what the overlay shows: the forwards that are up, and the count of records that are not live.
type ForwardList struct {
	Up    []ForwardLine
	Stale int
	// Starting counts forwards a deck holds whose port does not answer yet; they are not listed as up.
	Starting int
}

// ForwardLister is the part of a controller that knows the forwards of every terminal. A controller without it has no
// f key: the key says there is nothing to show.
type ForwardLister interface {
	LiveForwards(ctx context.Context) ForwardList
	// StopForward stops the forward this deck holds and says what it did.
	StopForward(id string) (string, error)
}

// forwardsView is the overlay.
type forwardsView struct {
	list   ForwardList
	cursor int
	notice string
}

// openForwards opens the overlay of every live forward.
func (m Model) openForwards() (tea.Model, tea.Cmd) {
	l, ok := m.ctl.(ForwardLister)
	if !ok {
		m.message = "this menu cannot list forwards"
		return m, nil
	}
	m.forwards = &forwardsView{list: l.LiveForwards(m.ctx)}
	return m, nil
}

// refreshForwards re-reads the list while the overlay is open, so a forward that came up or ended shows without a key.
func (m Model) refreshForwards() Model {
	l, ok := m.ctl.(ForwardLister)
	if m.forwards == nil || !ok {
		return m
	}
	v := *m.forwards
	v.list = l.LiveForwards(m.ctx)
	v.cursor = clampTo(v.cursor, len(v.list.Up))
	m.forwards = &v
	return m
}

// forwardsKey handles a key while the overlay has the screen.
func (m Model) forwardsKey(k string) (tea.Model, tea.Cmd) {
	v := *m.forwards
	m.forwards = &v
	switch k {
	case keyCtrlC:
		m.forwards, m.quitting = nil, true
		return m, tea.Quit
	case keyEsc, keyForwards, keyQuit:
		m.forwards = nil
	case keyUp, "k":
		v.cursor, v.notice = max(0, v.cursor-1), ""
	case keyDown, "j":
		v.cursor, v.notice = clampTo(v.cursor+1, len(v.list.Up)), ""
	case keyStopForward:
		m.stopSelected()
	}
	return m, nil
}

// stopSelected stops the selected forward when this deck holds it, and says why when it does not.
func (m *Model) stopSelected() {
	v := m.forwards
	if len(v.list.Up) == 0 {
		return
	}
	line := v.list.Up[clampTo(v.cursor, len(v.list.Up))]
	if !line.Stoppable {
		v.notice = notHeldHereText(line)
		return
	}
	l, ok := m.ctl.(ForwardLister)
	if !ok {
		return
	}
	text, err := l.StopForward(line.ID)
	if err != nil {
		v.notice = errorPrefix + sanitize.Clean(err.Error())
	} else {
		v.notice = sanitize.Clean(text)
	}
	v.list = l.LiveForwards(m.ctx)
	v.cursor = clampTo(v.cursor, len(v.list.Up))
	m.rows = m.ctl.Rows()
}

// notHeldHereText says why a forward cannot be stopped from this deck: it stops only the forwards it started.
func notHeldHereText(l ForwardLine) string {
	who := sanitize.Line(l.Holder)
	if l.Detail != "" {
		who += " (" + sanitize.Line(l.Detail) + ")"
	}
	return "This forward is held by " + who + ". A deck stops only the forwards it started, so stop it in that terminal."
}

// forwardsLines draws the overlay in place of the menu.
func (m Model) forwardsLines() []string {
	v := m.forwards
	lines := []string{"", "  " + m.th.title.Render(forwardsTitle), ""}
	if len(v.list.Up) == 0 {
		lines = append(lines, "  No forward is up.")
	}
	for i, f := range v.list.Up {
		cursor := "  "
		if i == v.cursor {
			cursor = "> "
		}
		lines = append(lines, "  "+cursor+m.forwardText(f))
	}
	if v.list.Stale > 0 {
		lines = append(lines, "", "  "+m.th.dim.Render(fmt.Sprintf("%d stale %s ignored: the deck that held %s ended.", v.list.Stale, noun(v.list.Stale, "record", "records"), noun(v.list.Stale, "it", "them"))))
	}
	if v.list.Starting > 0 {
		lines = append(lines, "", "  "+m.th.dim.Render(fmt.Sprintf("%d %s held but not answering yet, so not listed as up.", v.list.Starting, noun(v.list.Starting, "forward is", "forwards are"))))
	}
	if v.notice != "" {
		lines = append(lines, "", "  "+m.th.message(v.notice).Render(v.notice))
	}
	return append(lines, "", "  "+m.keyLine(keyPair{"↑↓", "Select"}, keyPair{keyStopForward, "Stop (this terminal's only)"}, keyPair{"esc", "Close"}))
}

func noun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// forwardText is one forward on a line: the entry, where it goes, the port, who holds it and since when.
func (m Model) forwardText(f ForwardLine) string {
	name := sanitize.Line(f.Entry)
	if name == "" {
		name = sanitize.Line(f.Target)
	}
	holder := sanitize.Line(f.Holder)
	if f.Detail != "" && !f.Stoppable {
		holder += " (" + sanitize.Line(f.Detail) + ")"
	}
	parts := []string{name, sanitize.Line(f.Target), "port " + strconv.Itoa(f.LocalPort), holder, "since " + f.Started.Local().Format(startedLayout)}
	if f.Context != "" {
		parts = append(parts, "context "+sanitize.Line(f.Context))
	}
	return strings.Join(parts, "   ")
}
