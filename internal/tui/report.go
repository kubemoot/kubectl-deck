package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/kubemoot/kubectl-deck/internal/keys"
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

// The key that opens the report panel from anywhere, and the two keys inside the panel. The panel's keys take no key of
// the menu: they work only while it is open.
const (
	keyReport  = keys.Report
	keyBug     = "b"
	keyFeature = "f"
)

// reportAsk is the question shown before a report is opened: exactly what will be filled in.
type reportAsk struct {
	kind ReportKind
	text string
}

// startReport shows what a report would fill in and asks before anything is opened.
func (m Model) startReport(kind ReportKind) Model {
	m.help, m.choosingReport = false, false
	m.reporting = &reportAsk{kind: kind, text: m.ctl.ReportPreview(kind)}
	return m
}

// reportKeys handles the keys of the report panel and of the report question, and the key that opens the panel.
//
// The key opens the panel only when the key reaches the menu's own handler, which is the menu and the help. The menu's
// filter, the pickers and the forwards panel take their keys before it (keyPress sends them to filterKey, pickerKey
// and forwardsKey), so ! is text in a filter and nothing in a picker or the forwards panel.
func (m Model) reportKeys(k string) (tea.Model, tea.Cmd, bool) {
	if m.choosingReport {
		next, cmd := m.reportChoiceKey(k)
		return next, cmd, true
	}
	if m.messageModal() && m.reporting == nil && !m.filtering {
		next, cmd := m.messageModalKey(k)
		return next, cmd, true
	}
	if m.reporting != nil {
		next, cmd := m.reportKey(k)
		return next, cmd, true
	}
	if k == keyReport && m.canAskReport() {
		m.choosingReport = true
		return m, nil, true
	}
	return m, nil, false
}

// canAskReport says nothing else has the keys: no command runs, and no delete or settings question waits.
func (m Model) canAskReport() bool { return !m.busy && !m.pendingDel && !m.askingSettings() }

// messageModalKey answers the modal that shows a long message: any key closes it, and ctrl+c quits.
func (m Model) messageModalKey(k string) (tea.Model, tea.Cmd) {
	if k == keyCtrlC {
		m.quitting = true
		return m, tea.Quit
	}
	m.dismissed = m.message
	return m, nil
}

// reportChoiceKey answers the report panel: b or f starts that report, esc closes the panel, ctrl+c quits.
func (m Model) reportChoiceKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case keyCtrlC:
		m.quitting = true
		return m, tea.Quit
	case keyBug:
		return m.startReport(ReportBug), nil
	case keyFeature:
		return m.startReport(ReportFeature), nil
	case keyEsc:
		m.choosingReport = false
	}
	return m, nil
}

// reportChoicePanel is the small panel that asks which report to make.
func (m Model) reportChoicePanel() panelSpec {
	return panelSpec{
		title:  "Report to the kubectl deck repository",
		top:    []string{"Report a bug (" + keyBug + ") or request a feature (" + keyFeature + ")?"},
		bottom: []string{m.keyLine(keyPair{keyBug, "Bug"}, keyPair{keyFeature, "Feature"}, keyPair{"esc", wordCancel})},
	}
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
	for _, field := range strings.Split(strings.TrimRight(m.reporting.text, "\n"), "\n") {
		for _, l := range strings.Split(ansi.Wrap(sanitize.Clean(field), w, ""), "\n") {
			lines = append(lines, "  "+l)
		}
	}
	lines = append(lines, m.th.dim.Render("  Nothing is sent by deck: you read the form and submit it on GitHub."), "",
		"  "+m.th.key.Render("y")+m.th.dim.Render(" open in browser    ")+m.th.key.Render("n")+m.th.dim.Render(" or ")+m.th.key.Render("esc")+m.th.dim.Render(" cancel"))
	return lines
}
