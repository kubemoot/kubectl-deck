package tui

import (
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// keySettings opens the settings page in the browser.
const keySettings = keys.Settings

// Event is something the settings page needs from the terminal. With a Prompt it is a question: the page asked for a
// command, and the answer is y to allow it, anything else to refuse. With no Prompt the page saved the file and the
// menu reloads it.
type Event struct {
	Prompt string
	// Answer records the answer to the Prompt and returns what happened, for the status line.
	Answer func(allow bool) string
	// Title heads the question on the screen; empty is "Confirm a settings change". Yes and No name the two answers in
	// words for a question that is not about a settings change.
	Title, Yes, No string
	// OpenName, when set, opens the entry of that name once the question is answered, unless the answer failed.
	OpenName string
	// Page, when set, says what the browser page is doing and nothing else.
	Page PageState
	// Note, when set, is a line for the status line and nothing else, such as why the page refused a request.
	Note string
}

// PageState is what the settings page in the browser is doing.
type PageState int

// The states of the settings page: launched and not connected yet, connected, closed, and never opened.
const (
	PageWaiting PageState = iota + 1
	PageOpen
	PageGone
	PageNotOpened
)

// Status lines of the settings page.
const (
	msgOpening   = "opening settings..."
	msgOpen      = "settings open"
	msgNotOpened = "settings page was not opened; press s to try again"
)

// pageMessage is the status line for a page state; "" clears the settings message.
func pageMessage(st PageState) string {
	switch st {
	case PageWaiting:
		return msgOpening
	case PageOpen:
		return msgOpen
	case PageNotOpened:
		return msgNotOpened
	}
	return ""
}

// pageEvent shows the page state in the status line. It replaces only a settings message or an empty line, so it
// never hides an error or another result.
func (m Model) pageEvent(st PageState) (tea.Model, tea.Cmd) {
	if m.message == "" || m.message == msgOpening || m.message == msgOpen || m.message == msgNotOpened || strings.HasPrefix(m.message, "settings saved") {
		m.message = pageMessage(st)
	}
	return m, waitForSettings(m.ctl)
}

type settingsEventMsg Event

// settingsOpenedMsg is the browser being asked to show the settings page.
type settingsOpenedMsg struct{ err error }

// waitForSettings waits for the next event from the settings page.
func waitForSettings(ctl Controller) tea.Cmd {
	ch := ctl.SettingsEvents()
	if ch == nil {
		return nil
	}
	return func() tea.Msg { return settingsEventMsg(<-ch) }
}

// openSettings starts the settings server if it is not running and opens its page, in a command so the menu does not
// wait for the browser. The menu keeps running.
func (m Model) openSettings() (tea.Model, tea.Cmd) {
	ctl, ctx := m.ctl, m.ctx
	m.message = msgOpening
	return m, tea.Cmd(safego.Cmd(func() tea.Msg {
		return settingsOpenedMsg{err: ctl.OpenSettings(ctx)}
	}, func(err error) tea.Msg { return settingsOpenedMsg{err: err} }))
}

// openCredential opens the settings page on the credential form of the selected entry, which has none yet.
func (m Model) openCredential() (tea.Model, tea.Cmd) {
	i := m.current()
	if i < 0 {
		return m, nil
	}
	ctl, ctx := m.ctl, m.ctx
	m.message = msgOpening
	return m, tea.Cmd(safego.Cmd(func() tea.Msg {
		return settingsOpenedMsg{err: ctl.OpenCredential(ctx, i)}
	}, func(err error) tea.Msg { return settingsOpenedMsg{err: err} }))
}

// duplicate opens the settings page on a new entry that is a copy of the selected one. The page does the saving, with
// its usual checks and the terminal's answer for a command or a credential.
func (m Model) duplicate() (tea.Model, tea.Cmd) {
	i := m.current()
	if i < 0 {
		return m, nil
	}
	ctl, ctx := m.ctl, m.ctx
	m.message = msgOpening
	return m, tea.Cmd(safego.Cmd(func() tea.Msg {
		return settingsOpenedMsg{err: ctl.OpenDuplicate(ctx, i)}
	}, func(err error) tea.Msg { return settingsOpenedMsg{err: err} }))
}

func (m Model) settingsOpened(msg settingsOpenedMsg) Model {
	if msg.err != nil {
		m.message = sanitize.Clean(msg.err.Error())
	}
	return m
}

// armDelay is how long after a question is first drawn its keys start to count. Keys typed for something else, and a
// held key on a terminal that does not report repeats, arrive in that time and are ignored.
const armDelay = 300 * time.Millisecond

// armMsg says armDelay has passed since question seq was drawn. A message from an earlier question is ignored.
type armMsg struct{ seq int }

// arm starts the wait for the question that is on screen now.
func (m *Model) arm() tea.Cmd {
	m.armed = false
	m.askSeq++
	seq := m.askSeq
	return m.armTick(armDelay, func(time.Time) tea.Msg { return armMsg{seq: seq} })
}

// settingsEvent handles a question or a save from the page.
func (m Model) settingsEvent(ev Event) (tea.Model, tea.Cmd) {
	if ev.Note != "" {
		m.message = sanitize.Clean(ev.Note)
		return m, waitForSettings(m.ctl)
	}
	if ev.Page != 0 {
		return m.pageEvent(ev.Page)
	}
	if ev.Prompt == "" {
		if err := m.ctl.Reload(m.ctx); err != nil {
			m.message = "the settings were saved, but the menu could not be reloaded: " + sanitize.Clean(err.Error())
			return m, waitForSettings(m.ctl)
		}
		m.rows, m.notes, m.tabs = m.ctl.Rows(), m.ctl.Notes(), m.ctl.Tabs()
		m.page = clampPage(m.page, len(m.tabs))
		m.clamp()
		m.message = "settings saved in the browser and reloaded"
		m.reskin()
		return m, waitForSettings(m.ctl)
	}
	m.asks = append(m.asks, ev)
	if len(m.asks) == 1 {
		return m, tea.Batch(waitForSettings(m.ctl), m.arm())
	}
	return m, waitForSettings(m.ctl)
}

// askKey answers the question on screen. Only y (yes), n and esc (no) answer it; a key that arrived before the modal was
// drawn, and a key held down, do nothing, so a key pressed for something else cannot allow a command. Ctrl+C still quits,
// and the change stays unwritten.
func (m Model) askKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if k == keyCtrlC {
		m.quitting = true
		return m, tea.Quit
	}
	if !m.armed || msg.Key().IsRepeat {
		return m, nil
	}
	switch k {
	case keyYes:
		return m.answerAsk(true)
	case keyNo, keyEsc:
		return m.answerAsk(false)
	}
	return m, nil
}

// answerAsk records the answer to the oldest question. The next question, if any, waits for its own first draw.
func (m Model) answerAsk(allow bool) (tea.Model, tea.Cmd) {
	ask := m.asks[0]
	m.asks = m.asks[1:]
	m.message = sanitize.Clean(ask.Answer(allow))
	var open tea.Cmd
	if ask.OpenName != "" && !strings.HasPrefix(m.message, errorPrefix) {
		next, cmd := m.openNamed(ask.OpenName)
		m, open = next.(Model), cmd
	}
	if len(m.asks) == 0 {
		return m, open
	}
	return m, m.arm()
}

// askingSettings reports whether a command question from the settings page is waiting for a key.
func (m Model) askingSettings() bool { return len(m.asks) > 0 }

// modalLines draws the question alone on the screen, wrapped to the width so none of it is cut off.
func (m Model) modalLines() []string {
	w := m.width - 4
	if w < minModalWidth {
		w = minModalWidth
	}
	ask := m.asks[0]
	lines := []string{"", m.th.group.Render("  " + firstNonEmpty(ask.Title, "Confirm a settings change")), ""}
	for _, l := range strings.Split(ansi.Wrap(sanitize.Clean(ask.Prompt), w, ""), "\n") {
		lines = append(lines, "  "+l)
	}
	lines = append(lines, "")
	if n := len(m.asks) - 1; n > 0 {
		lines = append(lines, m.th.dim.Render("  "+strconv.Itoa(n)+" more waiting"), "")
	}
	return append(lines, "  "+m.keyLine(keyPair{keyYes, firstNonEmpty(ask.Yes, "Allow")}, keyPair{keyNo + "/" + named(keyEsc), firstNonEmpty(ask.No, "Refuse")}))
}

const minModalWidth = 20

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// openNamed opens the row of that name, as the menu now has it: an answer may have changed the menu.
func (m Model) openNamed(name string) (tea.Model, tea.Cmd) {
	m.rows = m.ctl.Rows()
	for i, r := range m.rows {
		if r.Name == name {
			return m.openRow(i)
		}
	}
	return m, nil
}
