package tui

import (
	tea "charm.land/bubbletea/v2"
)

// mouse handles a mouse message. A click on a tab opens the page; a click on a row selects it, and a click on the
// selected row opens it; a click on a footer hint presses its key; the wheel moves the selection; the pointer over a
// row highlights it. Keyboard behavior is unchanged. Nothing here runs while a command or a question has the screen
// (mouseBlocked). The help takes the wheel and clicks on its link and hints; the forwards and details panels take the
// wheel and nothing else.
func (m Model) mouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if !m.mouseOn() || m.mouseBlocked() {
		return m, nil
	}
	at := msg.Mouse()
	if m.forwards != nil {
		return m.forwardsWheel(msg, at)
	}
	if m.prompt != nil || m.output != nil || m.details != nil {
		return m.panelWheel(msg, at), nil
	}
	if m.help {
		return m.helpClick(msg, at)
	}
	return m.menuMouse(msg, at)
}

// menuMouse is the mouse use on the menu itself: the wheel moves, the pointer hovers and a left click chooses.
func (m Model) menuMouse(msg tea.MouseMsg, at tea.Mouse) (tea.Model, tea.Cmd) {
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

// panelWheel is the wheel over the details panel or the output of a command; the prompt takes no mouse.
func (m Model) panelWheel(msg tea.MouseMsg, at tea.Mouse) Model {
	switch {
	case m.prompt != nil:
		return m
	case m.output != nil:
		return m.outputWheel(msg, at)
	}
	return m.detailsWheel(msg, at)
}

// helpClick is the mouse use while the help is open: the wheel scrolls it, a click on the repository link opens it and
// a click on a footer hint presses its key.
func (m Model) helpClick(msg tea.MouseMsg, at tea.Mouse) (tea.Model, tea.Cmd) {
	switch msg.(type) {
	case tea.MouseWheelMsg:
		rows, total := m.helpRows()
		m.helpTop = scrollWheel(at.Button, m.helpTop, total-rows, helpWheelLines)
	case tea.MouseClickMsg:
		if at.Button != tea.MouseLeft {
			return m, nil
		}
		if _, hit := m.screen().hitAt(hitRepo, at.X, at.Y); hit {
			m.help = false
			return m.openRepository()
		}
		// The header has no hint for the repository key: one that presses it is an entry's hotkey, which the help ignores.
		if h, ok := m.screen().hitAt(hitFooter, at.X, at.Y); ok && h.key != keyRepo {
			return m.key(h.key)
		}
	}
	return m, nil
}

// mouseBlocked says something other than the menu has the screen: a command, a question, the report panel or question.
func (m Model) mouseBlocked() bool {
	return m.busy || m.pendingDel || m.picker != nil || m.askingSettings() || m.reporting != nil || m.choosingReport || m.messageModal()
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

// forwardsWheel scrolls the forwards panel by the wheel; nothing under the panel answers the mouse.
func (m Model) forwardsWheel(msg tea.MouseMsg, at tea.Mouse) (tea.Model, tea.Cmd) {
	if _, ok := msg.(tea.MouseWheelMsg); !ok || m.busy || m.forwards.confirm != nil {
		return m, nil
	}
	v := *m.forwards
	v.cursor, v.notice = scrollWheel(at.Button, v.cursor, len(v.list.Up)-1, 1), ""
	m.forwards = &v
	return m, nil
}
