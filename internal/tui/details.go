package tui

import (
	tea "charm.land/bubbletea/v2"
)

// The sizes of the details panel.
const (
	detailsMaxWidth = 90
	detailsMinWidth = 10
	// detailsFrame is the lines of the panel around its text: the border, the title, two blank lines and the key line.
	detailsFrame = 6
	detailsTitle = "Details"
)

// detailsView is the panel of the selected entry's details; top is the first line it shows.
type detailsView struct{ top int }

// openDetails opens the panel for the selected entry.
func (m Model) openDetails() (tea.Model, tea.Cmd) {
	if m.current() >= 0 {
		m.details = &detailsView{}
	}
	return m, nil
}

// detailsText is what the detail pane shows for the selected entry, wrapped to the panel.
func (m Model) detailsText() []string {
	width := m.width - 2*panelWideMargin - panelBorderWidth
	return m.detailPane(max(min(width, detailsMaxWidth), detailsMinWidth))
}

// detailsRows is how many lines of the text show at once, and how many there are. A panel too short for the text keeps
// its last row for the position hint.
func (m Model) detailsRows(total int) int {
	room := max(m.height-detailsFrame, panelMinItems)
	if m.height <= 0 || total <= room {
		return total
	}
	return room - 1
}

func (m Model) detailsPanel() panelSpec {
	text := m.detailsText()
	rows := m.detailsRows(len(text))
	top := max(0, min(m.details.top, len(text)-rows))
	shown := append([]string{""}, text[top:top+rows]...)
	if rows < len(text) {
		shown = append(shown, m.th.dim.Render(scrollHint("lines", top+1, top+rows, len(text), top+rows < len(text))))
	}
	return panelSpec{title: detailsTitle, top: shown, bottom: []string{m.keyLine(keyPair{panelScrollKeys, scrollWord}, keyPair{"esc", wordClose})}}
}

// detailsKey handles a key while the panel has the screen.
func (m Model) detailsKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case keyCtrlC:
		m.details, m.quitting = nil, true
		return m, tea.Quit
	case keyEsc, keyDetails, keyQuit:
		m.details = nil
	default:
		total := len(m.detailsText())
		rows := m.detailsRows(total)
		if to, ok := scrollKey(k, m.details.top, total-rows, rows-1); ok {
			m.details = &detailsView{top: to}
		}
	}
	return m, nil
}

// detailsWheel scrolls the panel by the wheel; nothing under it answers the mouse.
func (m Model) detailsWheel(msg tea.MouseMsg, at tea.Mouse) Model {
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		total := len(m.detailsText())
		m.details = &detailsView{top: scrollWheel(at.Button, m.details.top, total-m.detailsRows(total), 1)}
	}
	return m
}
