package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// ReportKind is which issue form a report opens.
type ReportKind int

// The two forms.
const (
	ReportBug ReportKind = iota + 1
	ReportFeature
)

// The keys of the two report lines. They work on the help screen only, so they take no key of the menu.
const (
	keyBug     = "b"
	keyFeature = "f"
)

// reportAsk is the question shown before a report is opened: exactly what will be filled in.
type reportAsk struct {
	kind ReportKind
	text string
}

// reportKinds maps the help keys to the form they open.
var reportKinds = map[string]ReportKind{keyBug: ReportBug, keyFeature: ReportFeature}

// startReport shows what a report would fill in and asks before anything is opened.
func (m Model) startReport(kind ReportKind) Model {
	m.help = false
	m.reporting = &reportAsk{kind: kind, text: m.ctl.ReportPreview(kind)}
	return m
}

// reportKeys handles the keys of the report question, and the two keys that start one from the help screen.
func (m Model) reportKeys(k string) (tea.Model, tea.Cmd, bool) {
	if m.messageModal() && m.reporting == nil && !m.filtering {
		if k == keyCtrlC {
			m.quitting = true
			return m, tea.Quit, true
		}
		m.dismissed = m.message
		return m, nil, true
	}
	if m.reporting != nil {
		next, cmd := m.reportKey(k)
		return next, cmd, true
	}
	if kind, ok := reportKinds[k]; ok && m.help && !m.busy {
		return m.startReport(kind), nil, true
	}
	return m, nil, false
}

// reportKey answers the report question: y opens the form, n or esc drops it, ctrl+c quits.
func (m Model) reportKey(k string) (tea.Model, tea.Cmd) {
	ask := m.reporting
	switch k {
	case keyCtrlC:
		m.quitting = true
		return m, tea.Quit
	case keyYes:
		m.reporting = nil
		m.busy = true
		m.message = "opening the issue form..."
		ctl, ctx := m.ctl, m.ctx
		return m, tea.Cmd(safego.Cmd(func() tea.Msg {
			msg, err := ctl.OpenReport(ctx, ask.kind)
			return openedMsg{res: Result{Message: msg}, err: err}
		}, func(err error) tea.Msg { return openedMsg{err: err} }))
	case keyNo, keyEsc:
		m.reporting = nil
		m.message = "nothing was opened"
	}
	return m, nil
}

// reportLines draws the report question alone on the screen, wrapped to the width.
func (m Model) reportLines() []string {
	w := max(m.width-4, minModalWidth)
	lines := []string{"", m.th.group.Render("  Report to the kubectl deck repository"), ""}
	for _, l := range strings.Split(ansi.Wrap(sanitize.Clean(m.reporting.text), w, ""), "\n") {
		lines = append(lines, "  "+l)
	}
	lines = append(lines, m.th.dim.Render("  Nothing is sent by deck: you read the form and submit it on GitHub."), "",
		"  "+m.th.key.Render("y")+m.th.dim.Render(" open in browser    ")+m.th.key.Render("n")+m.th.dim.Render(" or ")+m.th.key.Render("esc")+m.th.dim.Render(" cancel"))
	return lines
}
