package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// switching is a switch of context that has started and not yet answered.
type switching struct {
	name, from string
	// cancel ends the context the switch runs in.
	cancel context.CancelFunc
	// cancelled says the person pressed Esc. The switch is over only when its answer arrives.
	cancelled bool
}

// words says where the switch is, for the status line.
func (s switching) words() string {
	if s.cancelled {
		return "cancelling the switch to " + s.name
	}
	return ConnectingWords(s.name, "Esc cancels")
}

// ConnectingWords says which context deck is connecting to and how to give up.
func ConnectingWords(name, giveUp string) string {
	return "connecting to " + name + " (" + giveUp + ")"
}

// startSwitch runs the switch in a command, so the menu never waits for the cluster, and answers the message to show.
func (m *Model) startSwitch(name string) (string, tea.Cmd) {
	ctx, cancel := context.WithCancel(m.ctx)
	m.busy = true
	m.switching = &switching{name: sanitize.Clean(name), from: sanitize.Clean(m.header.Context), cancel: cancel}
	ctl := m.ctl
	run := safego.Cmd(func() tea.Msg {
		res, err := ctl.SwitchContext(ctx, name)
		return switchedMsg{res: res, err: err}
	}, func(err error) tea.Msg { return switchedMsg{err: err} })
	return m.switching.words(), tea.Cmd(run)
}

// busyKey is a key pressed while the menu waits: Esc cancels a switch of context, and every other key does nothing.
func (m Model) busyKey(k string) Model {
	if k != keyEsc || m.switching == nil || m.switching.cancelled {
		return m
	}
	now := *m.switching
	now.cancelled = true
	now.cancel()
	m.switching, m.message = &now, now.words()
	return m
}

// endSwitch takes the switch that answered out of the model and releases its context.
func (m *Model) endSwitch() switching {
	if m.switching == nil {
		return switching{}
	}
	done := *m.switching
	done.cancel()
	m.switching = nil
	return done
}

// switchNotDone says why deck is still where it was. A failure is told until the next key: a later check or forward
// change must not hide it.
func (m *Model) switchNotDone(done switching, err error) {
	if done.cancelled {
		m.message = "cancelled the switch to " + done.name + "; still on " + done.from
		return
	}
	m.message, m.hold = prefixWarning+sanitize.Clean(err.Error()), true
}

// statusMessage is what the status area says: a switch in progress with its spinner, else the last message. Nothing
// that arrives during a switch can hide it.
func (m Model) statusMessage() string {
	if m.switching == nil {
		return m.message
	}
	return m.spinGlyph() + " " + m.switching.words()
}
