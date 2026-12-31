package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const (
	servicesUnsaved = "these Services are not saved; press " + keys.AllServices + " to go back to the menu"
	settingsHint    = "Add an entry in settings (" + keys.Settings + "), or install an app from the catalog list in the README."
)

// unsavedKeys change the settings file, which the rows of the Services view are not part of.
var unsavedKeys = map[string]bool{
	keys.Hide: true, keys.Delete: true, keys.MarkFav: true, keys.MoveGroup: true, keys.Credential: true,
	keys.Duplicate: true, "J": true, "K": true, "shift+up": true, "shift+down": true,
}

// servicesMsg is the end of a look for the Services, or of the way back.
type servicesMsg struct {
	res Result
	err error
}

func (m Model) serviceView() (ServiceView, bool) {
	v, ok := m.ctl.(ServiceView)
	return v, ok
}

func (m Model) showingServices() bool {
	v, ok := m.serviceView()
	return ok && v.ShowingServices()
}

// offersServices says the menu has no entry at all, or the view of Services is open and empty.
func (m Model) offersServices() bool {
	v, ok := m.serviceView()
	return ok && len(m.rows) == 0 && (v.ShowingServices() || v.ServicesNamespace() != "")
}

// servicesOffer is the empty list's text and the reasons to list under it.
func (m Model) servicesOffer(reasons []string) ([]string, []string) {
	v, _ := m.serviceView()
	ns := sanitize.Clean(v.ServicesNamespace())
	if v.ShowingServices() {
		return []string{"No HTTP Services in " + ns + ". Press " + keys.AllServices + " to go back to the menu."}, nil
	}
	text := []string{"No dashboards found. Press " + keys.AllServices + " to show all HTTP Services in " + ns + "."}
	if len(reasons) == 0 {
		text = append(text, "", settingsHint)
	}
	return text, reasons
}

// toggleServices shows the Services of the namespace, or goes back, in a command so the menu never waits for the cluster.
func (m Model) toggleServices() (tea.Model, tea.Cmd) {
	v, ok := m.serviceView()
	if !ok || v.ServicesNamespace() == "" {
		m.message = "Services cannot be listed here"
		return m, nil
	}
	m.busy = true
	m.message = "reading the Services..."
	ctx := m.ctx
	return m, tea.Cmd(safego.Cmd(func() tea.Msg {
		res, err := v.ToggleServices(ctx)
		return servicesMsg{res: res, err: err}
	}, func(err error) tea.Msg { return servicesMsg{err: err} }))
}

// gotServices takes the rows of the view that is now open.
func (m Model) gotServices(msg servicesMsg) Model {
	m.busy = false
	if msg.err != nil {
		m.message = errorPrefix + sanitize.Clean(msg.err.Error())
		return m
	}
	m.rows, m.tabs = m.ctl.Rows(), m.ctl.Tabs()
	m.page = clampPage(m.ctl.Page(), len(m.tabs))
	m.cursor, m.query, m.filtering, m.hover = 0, "", false, -1
	m.clamp()
	m.message = sanitize.Clean(msg.res.Message)
	return m
}

// openService opens a row of the view with the command the prompt would run, so it is checked as open svc/<name> is.
func (m Model) openService(i int, forward bool) (tea.Model, tea.Cmd) {
	v, _ := m.serviceView()
	r, ok := m.ctl.(CommandRunner)
	if !ok {
		m.message = noPromptText
		return m, nil
	}
	line, err := v.ServiceLine(i, forward)
	if err != nil {
		m.message = sanitize.Clean(err.Error())
		return m, nil
	}
	return m.runLine(r, line)
}
