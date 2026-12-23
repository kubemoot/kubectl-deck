package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// ProbeReader is the part of a controller that reads why the pods behind a forward are or are not ready, for the detail
// pane. A controller without it shows nothing there. Probes returns the lines to show, plain text; the pane cleans them
// again before it draws them.
type ProbeReader interface {
	// Probes reads the pods of the forward of the row at index i. It must stop when ctx is cancelled: the selection moved.
	Probes(ctx context.Context, i int) ([]string, error)
}

const (
	// probeDebounce is how long a row stays selected before its pods are read, so moving through the list reads nothing.
	probeDebounce = 300 * time.Millisecond
	// probeTTL is how long a read is kept for its row; selecting the row again after that reads it again.
	probeTTL = 15 * time.Second
)

// probeEntry is what was read for one row.
type probeEntry struct {
	lines   []string
	err     string
	at      time.Time
	loading bool
}

// probeView is the text UI's reads of pod state: one entry per forward row, the read in flight, and the count that makes a
// late answer for a row the selection has left recognizable. The model holds it by pointer, so the copies Bubble Tea
// makes share it.
type probeView struct {
	entries map[string]*probeEntry
	cancel  context.CancelFunc
	seq     int
	// shown is the key of the row the pane last started a read for, so a selection that moved is told from one that did not.
	shown string
	now   func() time.Time
	// tick is tea.Tick; tests replace it, so no test waits.
	tick func(time.Duration, func(time.Time) tea.Msg) tea.Cmd
}

func newProbeView() *probeView {
	return &probeView{entries: map[string]*probeEntry{}, now: time.Now, tick: tea.Tick}
}

// probeTickMsg ends the debounce of the row with the key; seq says which selection it was started for.
type probeTickMsg struct {
	seq int
	key string
}

func (msg probeTickMsg) apply(m Model) (tea.Model, tea.Cmd) { return m.probeTicked(msg) }

// probeLoadedMsg delivers a read. Both probe messages are handled with the pod chooser's, through replicaMsg.
type probeLoadedMsg struct {
	seq   int
	key   string
	lines []string
	err   error
}

func (msg probeLoadedMsg) apply(m Model) (tea.Model, tea.Cmd) { return m.probesLoaded(msg) }

// selectedProbeKey names the selected row for the cache, or "" when the row is not a forward or the controller cannot read
// pod state, or the screen has no detail pane.
func (m Model) selectedProbeKey() string {
	if _, ok := m.ctl.(ProbeReader); !ok || m.probes == nil || !m.split() {
		return ""
	}
	i := m.current()
	if i < 0 || m.rows[i].Kind != kindForward {
		return ""
	}
	r := m.rows[i]
	return r.Name + "\x00" + r.Target + "\x00" + r.RemotePort
}

// watchSelection starts the debounce for a newly selected row and cancels the read of the row left behind.
func (m Model) watchSelection() tea.Cmd {
	if m.probes == nil {
		return nil
	}
	key, pv := m.selectedProbeKey(), m.probes
	if key == pv.shown {
		return nil
	}
	pv.shown = key
	pv.stop()
	if key == "" {
		return nil
	}
	if e := pv.entries[key]; e != nil && pv.now().Sub(e.at) < probeTTL && !e.loading {
		return nil
	}
	seq := pv.seq
	return pv.tick(probeDebounce, func(time.Time) tea.Msg { return probeTickMsg{seq: seq, key: key} })
}

// stop cancels the read in flight and makes any answer still coming stale.
func (pv *probeView) stop() {
	if pv.cancel != nil {
		pv.cancel()
		pv.cancel = nil
	}
	pv.seq++
	for _, e := range pv.entries {
		e.loading = false
	}
}

// probeTicked reads the row when it is still the selected one.
func (m Model) probeTicked(msg probeTickMsg) (tea.Model, tea.Cmd) {
	if m.probes == nil || msg.seq != m.probes.seq || msg.key != m.selectedProbeKey() {
		return m, nil
	}
	return m, m.readProbes(msg.key)
}

// reloadProbes reads the selected row again at once, as the refresh key asks.
func (m Model) reloadProbes() tea.Cmd {
	key := m.selectedProbeKey()
	if key == "" {
		return nil
	}
	m.probes.stop()
	return m.readProbes(key)
}

// readProbes starts the read of the selected row in a command that ctx cancels when the selection moves.
func (m Model) readProbes(key string) tea.Cmd {
	pr, ok := m.ctl.(ProbeReader)
	i := m.current()
	if !ok || i < 0 {
		return nil
	}
	pv := m.probes
	e := pv.entries[key]
	if e == nil {
		e = &probeEntry{}
		pv.entries[key] = e
	}
	e.loading = true
	ctx, cancel := context.WithCancel(m.ctx)
	pv.cancel = cancel
	seq := pv.seq
	return tea.Cmd(safego.Cmd(func() tea.Msg {
		defer cancel()
		lines, err := pr.Probes(ctx, i)
		return probeLoadedMsg{seq: seq, key: key, lines: lines, err: err}
	}, func(err error) tea.Msg {
		cancel()
		return probeLoadedMsg{seq: seq, key: key, err: err}
	}))
}

// probesLoaded keeps a read that is still wanted; one for a selection that has moved on is dropped.
func (m Model) probesLoaded(msg probeLoadedMsg) (tea.Model, tea.Cmd) {
	if m.probes == nil || msg.seq != m.probes.seq {
		return m, nil
	}
	e := m.probes.entries[msg.key]
	if e == nil {
		return m, nil
	}
	e.loading, e.at, e.lines, e.err = false, m.probes.now(), msg.lines, ""
	if msg.err != nil {
		e.lines, e.err = nil, sanitize.Line(msg.err.Error())
	}
	return m, nil
}

// probeLines is the pane's lines for the selected row: what was read, the wait for a read, or why there is none. They are
// wrapped to w columns and indented under a blank line.
func (m Model) probeLines(w int) []string {
	key := m.selectedProbeKey()
	if key == "" {
		return nil
	}
	e := m.probes.entries[key]
	var text []string
	switch {
	case e == nil:
		return nil
	case e.err != "":
		text = []string{"pods: could not be read: " + e.err}
	case len(e.lines) > 0:
		text = e.lines
	case e.loading:
		text = []string{"reading the pods..."}
	default:
		return nil
	}
	out := []string{""}
	for _, l := range text {
		for _, part := range strings.Split(ansi.Wrap(sanitize.Line(l), max(w-2, 8), ""), "\n") {
			out = append(out, m.th.dim.Render("  "+part))
		}
	}
	return out
}
