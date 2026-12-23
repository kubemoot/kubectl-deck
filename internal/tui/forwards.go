package tui

import (
	"context"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/safego"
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
	Up []ForwardLine
	// Notes say what the list leaves out, such as stale records.
	Notes []string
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
	// loading is true until the first list arrives.
	loading bool
	// stopping is true from the s that starts a stop until the list that follows it arrives: a second s is ignored.
	stopping bool
}

// forwardsMsg delivers a list read in a command, with what to say about the stop that came before it.
type forwardsMsg struct {
	list   ForwardList
	notice string
}

// forwardsCmd reads the list, after stopping the forward with the id when stop is set. Reading the records dials each
// forward's port and stopping waits for the forward to end, so both run in a command and the menu never waits for them.
func (m Model) forwardsCmd(l ForwardLister, stop string) tea.Cmd {
	ctx := m.ctx
	return tea.Cmd(safego.Cmd(func() tea.Msg {
		notice := ""
		if stop != "" {
			notice = stopNotice(l, stop)
		}
		return forwardsMsg{list: l.LiveForwards(ctx), notice: notice}
	}, func(error) tea.Msg { return forwardsMsg{notice: errorPrefix + "the forwards could not be read"} }))
}

// stopNotice stops the forward and says what happened.
func stopNotice(l ForwardLister, id string) string {
	text, err := l.StopForward(id)
	if err != nil {
		return errorPrefix + sanitize.Clean(err.Error())
	}
	return sanitize.Clean(text)
}

// openForwards opens the overlay of every live forward and reads the list in a command.
func (m Model) openForwards() (tea.Model, tea.Cmd) {
	l, ok := m.ctl.(ForwardLister)
	if !ok {
		m.message = "this menu cannot list forwards"
		return m, nil
	}
	m.forwards = &forwardsView{loading: true}
	return m, m.forwardsCmd(l, "")
}

// refreshForwards re-reads the list while the overlay is open, so a forward that came up or ended shows without a key.
func (m Model) refreshForwards() tea.Cmd {
	l, ok := m.ctl.(ForwardLister)
	if m.forwards == nil || !ok {
		return nil
	}
	return m.forwardsCmd(l, "")
}

// gotForwards takes a list a command read. It is dropped when the overlay was closed meanwhile.
func (m Model) gotForwards(msg forwardsMsg) Model {
	if m.forwards == nil {
		return m
	}
	v := *m.forwards
	v.list, v.loading, v.stopping = msg.list, false, false
	if msg.notice != "" {
		v.notice = msg.notice
	}
	v.cursor = clampTo(v.cursor, len(v.list.Up))
	m.forwards = &v
	m.rows = m.ctl.Rows()
	return m
}

// forwardsKey handles a key while the panel has the screen.
func (m Model) forwardsKey(k string) (tea.Model, tea.Cmd) {
	v := *m.forwards
	m.forwards = &v
	switch k {
	case keyCtrlC:
		m.forwards, m.quitting = nil, true
		return m, tea.Quit
	case keyEsc, keyForwards, keyQuit:
		m.forwards = nil
	case keyStopForward:
		return m, m.stopSelected()
	default:
		if by, ok := m.panelMove(k, m.forwardsPanel()); ok {
			v.cursor, v.notice = clampTo(v.cursor+by, len(v.list.Up)), ""
		}
	}
	return m, nil
}

// panelMove is how far a key moves the selection of the panel: a row, or a page.
func (m Model) panelMove(k string, p panelSpec) (int, bool) {
	switch k {
	case keyUp, "k":
		return -1, true
	case keyDown, "j":
		return 1, true
	case keyPgUp:
		return -m.panelPage(p), true
	case keyPgDown:
		return m.panelPage(p), true
	}
	return 0, false
}

// stopSelected stops the selected forward, in a command, when this deck holds it, and says why when it does not.
func (m *Model) stopSelected() tea.Cmd {
	v := m.forwards
	l, ok := m.ctl.(ForwardLister)
	if len(v.list.Up) == 0 || !ok || v.stopping {
		return nil
	}
	line := v.list.Up[clampTo(v.cursor, len(v.list.Up))]
	if !line.Stoppable {
		v.notice = notHeldHereText(line)
		return nil
	}
	v.notice, v.stopping = "stopping...", true
	return m.forwardsCmd(l, line.ID)
}

// notHeldHereText says why a forward cannot be stopped from this deck: it stops only the forwards it started.
func notHeldHereText(l ForwardLine) string {
	who := sanitize.Line(l.Holder)
	if l.Detail != "" {
		who += " (" + sanitize.Line(l.Detail) + ")"
	}
	return "This forward is held by " + who + ". A deck stops only the forwards it started, so stop it in that terminal."
}

// forwardsPanel is the list of forwards as a panel over the menu.
func (m Model) forwardsPanel() panelSpec {
	v := m.forwards
	spec := panelSpec{title: forwardsTitle, cursor: v.cursor}
	if v.loading {
		spec.empty = "Looking at the forwards..."
	} else if len(v.list.Up) == 0 {
		spec.empty = "No forward is up."
	}
	for _, f := range v.list.Up {
		spec.items = append(spec.items, m.forwardText(f))
	}
	for _, n := range v.list.Notes {
		spec.bottom = append(spec.bottom, m.th.dim.Render(sanitize.Line(n)+"."))
	}
	if v.notice != "" {
		spec.bottom = append(spec.bottom, m.th.message(v.notice).Render(v.notice))
	}
	if len(spec.bottom) > 0 {
		spec.bottom = append(spec.bottom, "")
	}
	spec.bottom = append(spec.bottom, m.keyLine(keyPair{"↑↓ PgUp/PgDn", "Select"}, keyPair{keyStopForward, "Stop (this terminal's only)"}, keyPair{"esc", "Close"}))
	return spec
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
