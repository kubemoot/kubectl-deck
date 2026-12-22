package tui

import (
	tea "charm.land/bubbletea/v2"
)

// mouse handles a mouse message. A click on a tab opens the page; a click on a row selects it, and a click on the
// selected row opens it; a click on a footer hint presses its key; the wheel moves the selection; the pointer over a
// row highlights it. Keyboard behavior is unchanged, and nothing here runs while a command, the help or a delete
// question has the screen.
func (m Model) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if !m.mouseOn() || m.mouseBlocked() {
		return m, nil
	}
	at := msg.Mouse()
	if m.help {
		return m.helpClick(msg, at)
	}
	switch msg.(type) {
	case tea.MouseWheelMsg:
		return m.wheel(at.Button), nil
	case tea.MouseMotionMsg:
		m.hover = m.rowAt(at.X, at.Y)
		return m, nil
	case tea.MouseClickMsg:
		if at.Button == tea.MouseLeft {
			return m.click(at.X, at.Y)
		}
	}
	return m, nil
}

// helpClick is the only mouse use while the help is open: a click on the repository link opens it.
func (m Model) helpClick(msg tea.MouseMsg, at tea.Mouse) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.MouseClickMsg); ok && at.Button == tea.MouseLeft {
		if _, hit := m.screen().hitAt(hitRepo, at.X, at.Y); hit {
			m.help = false
			return m.openRepository()
		}
		if h, ok := m.screen().hitAt(hitFooter, at.X, at.Y); ok {
			return m.key(h.key)
		}
	}
	return m, nil
}

// mouseBlocked says something other than the menu has the screen: a command, a question, or the report question.
func (m Model) mouseBlocked() bool {
	return m.busy || m.pendingDel || m.picker != nil || m.askingSettings() || m.reporting != nil || m.messageModal()
}

func (m Model) wheel(b tea.MouseButton) Model {
	switch b {
	case tea.MouseWheelUp:
		m.move(-1)
	case tea.MouseWheelDown:
		m.move(1)
	}
	return m
}

// rowAt is the position of the row under the pointer, or -1.
func (m Model) rowAt(x, y int) int {
	if h, ok := m.screen().hitAt(hitRow, x, y); ok {
		return h.arg
	}
	return -1
}

func (m Model) click(x, y int) (tea.Model, tea.Cmd) {
	s := m.screen()
	if h, ok := s.hitAt(hitTab, x, y); ok {
		m.gotoPage(h.arg)
		m.hover = -1
		return m, nil
	}
	if _, ok := s.hitAt(hitRepo, x, y); ok {
		return m.openBanner()
	}
	if _, ok := s.hitAt(hitRelease, x, y); ok {
		return m.openReleases()
	}
	if h, ok := s.hitAt(hitFooter, x, y); ok {
		return m.key(h.key)
	}
	if h, ok := s.hitAt(hitRow, x, y); ok {
		return m.clickRow(h.arg)
	}
	return m, nil
}

// clickRow selects a row, and opens it when it was already selected.
func (m Model) clickRow(pos int) (tea.Model, tea.Cmd) {
	if pos != m.cursor {
		m.cursor = pos
		return m, nil
	}
	return m.openRow(m.current())
}
