package tui

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// PodReport is what was read of the pods of one forward.
type PodReport struct {
	// Headline is the readiness in one line, for the status line of a narrow screen.
	Headline string
	// Lines are the detail pane's lines.
	Lines []string
}

// ProbeReader is the part of a controller that reads why the pods behind a forward are or are not ready, for the detail
// pane. A controller without it shows nothing there. Probes returns the lines to show, plain text; the pane cleans them
// again before it draws them.
type ProbeReader interface {
	// Probes reads the pods of the forward of the row at index i, which the text UI saw as row want. It returns ErrRowMoved
	// when the row at i is no longer that entry (the list was reordered in between), so another entry's state is never
	// shown. It must stop when ctx is cancelled: the selection moved.
	Probes(ctx context.Context, i int, want menu.Row) (PodReport, error)
}

// ErrRowMoved says the row the pane meant to read is no longer at its index.
var ErrRowMoved = errors.New("the row moved")

// ProbeKey names the forward of a row: its name, the context it names, where it goes (the namespace and the target) and its
// port. The pane's cache and the controller's check of the row both use it, so two entries of one name in different
// namespaces never share a read.
func ProbeKey(r menu.Row) string {
	return strings.Join([]string{r.Name, r.Context, r.Target, r.RemotePort}, "\x00")
}

const (
	// probeDebounce is how long a row stays selected before its pods are read, so moving through the list reads nothing.
	probeDebounce = 300 * time.Millisecond
	// probeTTL is how long a read is kept for its row; selecting the row again after that reads it again.
	probeTTL = 15 * time.Second
)

// probeEntry is what was read for one row.
type probeEntry struct {
	lines    []string
	headline string
	err      string
	at       time.Time
	loading  bool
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
	seq    int
	key    string
	report PodReport
	err    error
}

func (msg probeLoadedMsg) apply(m Model) (tea.Model, tea.Cmd) { return m.probesLoaded(msg) }

// selectedProbeKey names the selected row for the cache, or "" when the row is not a forward or the controller cannot read
// pod state. A screen with no detail pane reads too, for its status line and the details panel.
func (m Model) selectedProbeKey() string {
	if _, ok := m.ctl.(ProbeReader); !ok || m.probes == nil {
		return ""
	}
	i := m.current()
	if i < 0 || m.rows[i].Kind != kindForward {
		return ""
	}
	return ProbeKey(m.rows[i])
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
	seq, wait := pv.seq, probeDebounce
	if e := pv.entries[key]; e != nil && pv.now().Sub(e.at) < probeTTL && !e.at.IsZero() {
		// What was read is still fresh: it shows now and is read again when it expires, if the row is still selected.
		wait = probeTTL - pv.now().Sub(e.at)
	}
	return pv.tick(wait, func(time.Time) tea.Msg { return probeTickMsg{seq: seq, key: key} })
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
	pv, want := m.probes, m.rows[i]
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
		report, err := pr.Probes(ctx, i, want)
		return probeLoadedMsg{seq: seq, key: key, report: report, err: err}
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
	if errors.Is(msg.err, ErrRowMoved) {
		// The list changed under the read: forget it and look again at what is selected now.
		delete(m.probes.entries, msg.key)
		m.probes.shown = ""
		return m, nil
	}
	e.loading, e.at, e.err = false, m.probes.now(), ""
	e.lines, e.headline = msg.report.Lines, msg.report.Headline
	if msg.err != nil {
		e.lines, e.headline, e.err = nil, "", sanitize.Line(msg.err.Error())
	}
	// The pane refreshes itself: when what it shows is as old as the TTL and the entry is still selected, it is read again.
	pv, seq := m.probes, msg.seq
	return m, pv.tick(probeTTL, func(time.Time) tea.Msg { return probeTickMsg{seq: seq, key: msg.key} })
}

const (
	podsUnread  = "pods: could not be read: "
	podsReading = "reading the pods..."
)

// statusOfRow is the one line under the list of a screen with no detail pane, for a forward: the readiness and, when they
// were looked for, the number of public routes, cut to the width. It is "" for any other row.
func (m Model) statusOfRow(r menu.Row) string {
	key := m.selectedProbeKey()
	if key == "" {
		return ""
	}
	head := podsReading
	if e := m.probes.entries[key]; e != nil {
		switch {
		case e.err != "":
			head = podsUnread + e.err
		case e.headline != "":
			head = sanitize.Line(e.headline)
		}
	}
	if r.RoutesKnown {
		head += ", " + routeCount(len(r.Routes))
	}
	return trim(head, max(m.width, 1))
}

func routeCount(n int) string {
	if n == 1 {
		return "1 route"
	}
	return strconv.Itoa(n) + " routes"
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
		text = []string{podsUnread + e.err}
	case len(e.lines) > 0:
		text = e.lines
	case e.loading:
		text = []string{podsReading}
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
