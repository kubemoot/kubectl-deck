package tui

import "github.com/kubemoot/kubectl-deck/internal/safego"

func a() tea.Cmd {
	return safego.Cmd(func() tea.Msg { return nil }, nil)
}

func waitForChange() tea.Cmd {
	return func() tea.Msg { return nil }
}

func c() tea.Cmd {
	return safego.Cmd(
		func() tea.Msg {
			return nil
		}, nil)
}
