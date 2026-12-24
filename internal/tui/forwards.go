package tui

import (
	"context"
	"errors"
	"fmt"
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
	// PID is the process of the deck that holds it.
	PID int
	// ThisTerminal says the holder runs in this terminal.
	ThisTerminal bool
	// StopsWith is how many other forwards the holder has, which end when it is stopped.
	StopsWith int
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

// OtherStopper is the part of a controller that can stop a forward another deck holds. The panel asks the person first.
type OtherStopper interface {
	// StopOtherForward asks the holder to stop that forward only; ErrNoAnswer says it did not.
	StopOtherForward(ctx context.Context, id string, pid, port int) (string, error)
	// StopOtherDeck ends the whole deck that holds the forward, for one that does not answer.
	StopOtherDeck(ctx context.Context, id string, pid, port int) (string, error)
}

// ErrNoAnswer says the deck that holds a forward did not act on the request to stop it.
var ErrNoAnswer = errors.New("the deck that holds it did not answer")

// stopAction stops one forward and says what it did.
type stopAction func(context.Context) (string, error)

// forwardsView is the overlay.
type forwardsView struct {
	list   ForwardList
	cursor int
	notice string
	// loading is true until the first list arrives.
	loading bool
	// stopping is true from the s that starts a stop until the list that follows it arrives: a second s is ignored.
	stopping bool
	// confirm is the forward of another deck whose stop waits for a y, or nil; whole says the question is about ending
	// its deck, which did not answer.
	confirm *ForwardLine
	whole   bool
}

// forwardsMsg delivers a list read in a command, with what to say about the stop that came before it.
type forwardsMsg struct {
	list   ForwardList
	notice string
	// offer is the forward whose deck did not answer, so the person is asked about ending the deck.
	offer *ForwardLine
}

// forwardsCmd reads the list, after running stop when there is one. Reading the records dials each forward's port and
// stopping waits for the forward to end, so both run in a command and the menu never waits for them.
func (m Model) forwardsCmd(l ForwardLister, stop stopAction, asked ...ForwardLine) tea.Cmd {
	ctx := m.ctx
	return tea.Cmd(safego.Cmd(func() tea.Msg {
		msg := forwardsMsg{}
		if stop != nil {
			var err error
			msg.notice, err = stopNotice(ctx, stop)
			if errors.Is(err, ErrNoAnswer) && len(asked) > 0 {
				msg.offer = &asked[0]
			}
		}
		msg.list = l.LiveForwards(ctx)
		return msg
	}, func(error) tea.Msg { return forwardsMsg{notice: errorPrefix + "the forwards could not be read"} }))
}

// stopNotice stops the forward and says what happened.
func stopNotice(ctx context.Context, stop stopAction) (string, error) {
	text, err := stop(ctx)
	if err != nil {
		return errorPrefix + sanitize.Clean(err.Error()), err
	}
	return sanitize.Clean(text), nil
}

// openForwards opens the overlay of every live forward and reads the list in a command.
func (m Model) openForwards() (tea.Model, tea.Cmd) {
	l, ok := m.ctl.(ForwardLister)
	if !ok {
		m.message = "this menu cannot list forwards"
		return m, nil
	}
	m.forwards = &forwardsView{loading: true}
	return m, m.forwardsCmd(l, nil)
}

// refreshForwards re-reads the list while the overlay is open, so a forward that came up or ended shows without a key.
func (m Model) refreshForwards() tea.Cmd {
	l, ok := m.ctl.(ForwardLister)
	if m.forwards == nil || !ok {
		return nil
	}
	return m.forwardsCmd(l, nil)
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
	if msg.offer != nil {
		v.confirm, v.whole = msg.offer, true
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
	if v.confirm != nil && k != keyCtrlC {
		return m, m.answerStop(k)
	}
	switch k {
	case keyCtrlC:
		m.forwards, m.quitting = nil, true
		return m, tea.Quit
	case keyEsc, keyForwards, keyQuit:
		m.forwards = nil
	case keyStopForward:
		return m, m.stopSelected()
	default:
		if to, ok := scrollKey(k, v.cursor, len(v.list.Up)-1, m.panelPage(m.forwardsPanel())); ok {
			v.cursor, v.notice = to, ""
		}
	}
	return m, nil
}

// stopSelected stops the selected forward, in a command, when this deck holds it; for another deck's it asks first, when
// the controller can stop those, and else says why it cannot.
func (m *Model) stopSelected() tea.Cmd {
	v := m.forwards
	l, ok := m.ctl.(ForwardLister)
	if len(v.list.Up) == 0 || !ok || v.stopping {
		return nil
	}
	line := v.list.Up[clampTo(v.cursor, len(v.list.Up))]
	if !line.Stoppable {
		if _, can := m.ctl.(OtherStopper); can {
			v.confirm, v.whole, v.notice = &line, false, ""
			return nil
		}
		v.notice = notHeldHereText(line)
		return nil
	}
	v.notice, v.stopping = stoppingText, true
	return m.forwardsCmd(l, func(context.Context) (string, error) { return l.StopForward(line.ID) })
}

const stoppingText = "stopping..."

// answerStop takes the answer to the question: y stops the other deck's forward, any other key cancels.
func (m *Model) answerStop(k string) tea.Cmd {
	v := m.forwards
	line, whole := *v.confirm, v.whole
	v.confirm = nil
	l, lists := m.ctl.(ForwardLister)
	other, can := m.ctl.(OtherStopper)
	if k != keyYes || !lists || !can {
		v.notice = "nothing was stopped"
		return nil
	}
	v.notice, v.stopping = stoppingText, true
	stop := other.StopOtherForward
	if whole {
		stop = other.StopOtherDeck
	}
	return m.forwardsCmd(l, func(ctx context.Context) (string, error) {
		return stop(ctx, line.ID, line.PID, line.LocalPort)
	}, line)
}

// stopQuestion asks before another deck's forward is stopped.
func stopQuestion(line ForwardLine) string {
	holder := "another terminal"
	if line.ThisTerminal {
		holder = "another deck in this terminal"
	}
	return fmt.Sprintf("Stop the forward to %s held by %s (pid %d)? y/n It stops only this forward.", sanitize.Line(line.Target), holder, line.PID)
}

// wholeDeckQuestion asks before the deck that did not answer is ended, and says what stops with the forward.
func wholeDeckQuestion(line ForwardLine) string {
	text := fmt.Sprintf("The deck with pid %d did not answer. Stop the whole deck? y/n", line.PID)
	if line.StopsWith > 0 {
		text += fmt.Sprintf(" The other forwards it holds stop too (%d).", line.StopsWith)
	}
	return text
}

// notHeldHereText says why a forward cannot be stopped from this deck, when the controller stops only its own.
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
	if v.confirm != nil {
		ask := stopQuestion
		if v.whole {
			ask = wholeDeckQuestion
		}
		spec.bottom = append(spec.bottom, m.th.warn.Render(ask(*v.confirm)))
	}
	if len(spec.bottom) > 0 {
		spec.bottom = append(spec.bottom, "")
	}
	spec.bottom = append(spec.bottom, m.keyLine(keyPair{"↑↓ j/k", "Select"}, keyPair{panelScrollKeys, scrollWord}, keyPair{keyStopForward, "Stop"}, keyPair{"esc", wordClose}))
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
