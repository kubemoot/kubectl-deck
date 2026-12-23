package tui

import (
	"context"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/keys"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const keyReplica = keys.Replica

// ReplicaChoice is one pod of a forward's Service or workload, as the chooser shows it. The controller fills the strings;
// the chooser cleans them again before it draws them.
type ReplicaChoice struct {
	Name, Node, IP, Age string
	Ready               bool
	Restarts            int
	// Note says what to know before choosing the pod, such as that it is not Ready; empty when there is nothing.
	Note string
	// Current is true for the pod the forward goes to now.
	Current bool
}

// ReplicaChooser is the part of a controller that lists the pods behind a forward and points the forward at one. A
// controller without it has no R key.
type ReplicaChooser interface {
	// Replicas lists the pods of the forward of the row at index i. It fails, in words, when the row is not a forward this
	// deck runs: another terminal holds it, or it is not up.
	Replicas(ctx context.Context, i int) ([]ReplicaChoice, error)
	// UsePod restarts the forward of the row at index i to go to the pod, on the same local port, and says what it did.
	UsePod(ctx context.Context, i int, pod string) (string, error)
}

// replicasMsg delivers the pods read in a command.
type replicasMsg struct {
	row     int
	name    string
	choices []ReplicaChoice
	err     error
}

// podUsedMsg is the end of the restart of a forward to a chosen pod.
type podUsedMsg struct {
	text string
	err  error
}

// replicaMsg is a message of the pod chooser: the pods read, or the end of a restart.
type replicaMsg interface {
	apply(m Model) (tea.Model, tea.Cmd)
}

func (msg replicasMsg) apply(m Model) (tea.Model, tea.Cmd) { return m.gotReplicas(msg) }
func (msg podUsedMsg) apply(m Model) (tea.Model, tea.Cmd)  { return m.podUsed(msg) }

// chooseReplica reads the pods of the selected forward in a command; the chooser opens when they arrive, so the menu
// never waits for the cluster.
func (m Model) chooseReplica() (tea.Model, tea.Cmd) {
	rc, ok := m.ctl.(ReplicaChooser)
	i := m.current()
	if !ok || i < 0 {
		return m, nil
	}
	if m.rows[i].Kind != kindForward {
		m.message = "R chooses the pod of a forward to a Service or a workload; this entry is not a forward"
		return m, nil
	}
	m.message = "looking at the pods..."
	ctx, name := m.ctx, m.rows[i].Name
	return m, tea.Cmd(safego.Cmd(func() tea.Msg {
		choices, err := rc.Replicas(ctx, i)
		return replicasMsg{row: i, name: name, choices: choices, err: err}
	}, func(err error) tea.Msg { return replicasMsg{row: i, name: name, err: err} }))
}

// gotReplicas opens the chooser on the pods a command read, or says why there is none.
func (m Model) gotReplicas(msg replicasMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.message = errorPrefix + sanitize.Clean(msg.err.Error())
		return m, nil
	}
	if len(msg.choices) == 0 {
		m.message = sanitize.Clean(msg.name) + " has no pods to choose from"
		return m, nil
	}
	m.message = ""
	items := make([]PickItem, len(msg.choices))
	for i, c := range msg.choices {
		items[i] = PickItem{Label: c.Name, Detail: replicaDetail(c), Current: c.Current}
	}
	m.picker = &picker{
		title: "Pod for " + sanitize.Clean(msg.name) + " (this run only; the forward keeps its local port)", items: items, enter: "Use",
		pickCmd: func(m *Model, item int, _ string) (string, tea.Cmd) {
			return m.usePod(msg, item)
		},
	}
	return m, nil
}

// usePod restarts the forward at the pod chosen from the list, in a command.
func (m *Model) usePod(msg replicasMsg, item int) (string, tea.Cmd) {
	c := msg.choices[item]
	if c.Current {
		return sanitize.Clean(msg.name) + " already goes to " + sanitize.Clean(c.Name), nil
	}
	rc, ok := m.ctl.(ReplicaChooser)
	if !ok {
		return "", nil
	}
	m.busy = true
	ctx := m.ctx
	return "moving " + sanitize.Clean(msg.name) + " to " + sanitize.Clean(c.Name) + "...", tea.Cmd(safego.Cmd(func() tea.Msg {
		text, err := rc.UsePod(ctx, msg.row, c.Name)
		return podUsedMsg{text: text, err: err}
	}, func(err error) tea.Msg { return podUsedMsg{err: err} }))
}

// podUsed takes the end of the restart: the rows now show the pod the forward goes to.
func (m Model) podUsed(msg podUsedMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	m.rows = m.ctl.Rows()
	if msg.err != nil {
		m.message, m.hold = prefixWarning+sanitize.Clean(msg.err.Error()), true
		return m, nil
	}
	m.message = sanitize.Clean(msg.text)
	return m, nil
}

// replicaDetail is the second line of a pod in the chooser: ready, node, restarts, age, IP and the note.
func replicaDetail(c ReplicaChoice) string {
	ready := "not ready"
	if c.Ready {
		ready = "ready"
	}
	parts := []string{ready, "node " + dashed(c.Node), "restarts " + strconv.Itoa(c.Restarts), "age " + dashed(c.Age), "ip " + dashed(c.IP)}
	if c.Note != "" {
		parts = append(parts, c.Note)
	}
	return strings.Join(parts, "  ")
}

func dashed(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
