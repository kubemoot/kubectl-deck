package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// PickItem is one line of a picker: what to show, a second line of detail, and whether it is the current choice.
type PickItem struct {
	Label, Detail string
	Current       bool
}

// picker is a list the person chooses from with the keyboard: type to filter, up and down to move, enter to choose and
// esc to cancel. Choosing runs pick with the index of the item in items, or -1 and the typed text when allowNew is set
// and nothing matches.
type picker struct {
	title    string
	items    []PickItem
	cursor   int
	query    string
	allowNew bool
	// enter names what Enter does in the key line, such as "Switch". filtering is true while keys are typed into the
	// query: a picker that can make a new name starts that way, the others when / is pressed.
	enter     string
	filtering bool
	// pick runs when the person chooses; it answers the message to show.
	pick func(m *Model, item int, typed string) string
	// pickCmd is pick for a choice that starts a command: it answers the message and the command to run. It is used
	// when set.
	pickCmd func(m *Model, item int, typed string) (string, tea.Cmd)
}

// visibleItems are the indexes of the items the query keeps.
func (p *picker) visibleItems() []int {
	var out []int
	for i, it := range p.items {
		if fuzzy(p.query, it.Label) || fuzzy(p.query, it.Detail) {
			out = append(out, i)
		}
	}
	return out
}

// pickerKey handles a key while a picker has the screen.
func (m Model) pickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.picker
	vis := p.visibleItems()
	switch k := msg.String(); k {
	case keyCtrlC:
		m.picker, m.quitting = nil, true
		return m, tea.Quit
	case keyEsc:
		if p.filtering && !p.allowNew {
			p.filtering, p.query = false, "" // the first esc clears the filter, as in the menu
			break
		}
		m.picker = nil
		m.message = "Cancelled"
	case keyEnter:
		return m.pickerChoose(vis)
	default:
		if !p.filtering && k == keyFilter {
			p.filtering = true
			break
		}
		p.edit(msg, len(vis))
	}
	if m.picker != nil {
		m.picker.cursor = clampTo(m.picker.cursor, len(m.picker.visibleItems()))
	}
	return m, nil
}

func (m Model) pickerChoose(vis []int) (tea.Model, tea.Cmd) {
	p := m.picker
	var cmd tea.Cmd
	choose := func(item int, typed string) {
		m.picker = nil
		if p.pickCmd != nil {
			m.message, cmd = p.pickCmd(&m, item, typed)
			return
		}
		m.message = p.pick(&m, item, typed)
	}
	switch {
	case len(vis) > 0:
		choose(vis[clampTo(p.cursor, len(vis))], "")
	case p.allowNew && strings.TrimSpace(p.query) != "":
		choose(-1, strings.TrimSpace(p.query))
	}
	return m, cmd
}

// pickerLines draw the picker in place of the menu.
func (m Model) pickerLines() []string {
	p := m.picker
	lines := []string{"", "  " + m.th.title.Render(sanitize.Clean(p.title)), "  " + m.th.dim.Render("> selected   * current"), ""}
	vis := p.visibleItems()
	for pos, i := range vis {
		it := p.items[i]
		mark, cursor := "  ", "  "
		if it.Current {
			mark = "* "
		}
		if pos == p.cursor {
			cursor = "> "
		}
		line := cursor + mark + sanitize.Line(it.Label)
		if it.Detail != "" {
			line += "  " + m.th.dim.Render(sanitize.Line(it.Detail))
		}
		lines = append(lines, "  "+line)
	}
	if len(vis) == 0 {
		hint := "Nothing matches."
		if p.allowNew && strings.TrimSpace(p.query) != "" {
			hint = fmt.Sprintf("Nothing matches. Enter makes a new group called %q.", sanitize.Line(strings.TrimSpace(p.query)))
		}
		lines = append(lines, "    "+hint)
	}
	if p.filtering {
		label := labelFilter
		if p.allowNew {
			label = "Filter or new name"
		}
		lines = append(lines, "", "  "+m.th.key.Render(label+":")+" "+sanitize.Clean(p.query)+"_")
	}
	return append(lines, "", "  "+m.keyLine(p.keyPairs()...))
}

// edit moves the cursor or changes the query.
func (p *picker) edit(msg tea.KeyPressMsg, shown int) {
	switch k := msg.String(); k {
	case keyUp, "ctrl+p":
		p.cursor = max(0, p.cursor-1)
	case keyDown, "ctrl+n":
		p.cursor = min(shown-1, p.cursor+1)
	case "k", "j":
		if p.filtering {
			p.typeText(msg)
		} else if k == "k" {
			p.cursor = max(0, p.cursor-1)
		} else {
			p.cursor = min(shown-1, p.cursor+1)
		}
	case "backspace":
		if r := []rune(p.query); len(r) > 0 {
			p.query = string(r[:len(r)-1])
		}
	default:
		if p.filtering {
			p.typeText(msg)
		}
	}
}

func (p *picker) typeText(msg tea.KeyPressMsg) {
	if t := sanitize.Clean(msg.Key().Text); t != "" && len([]rune(p.query))+len([]rune(t)) <= maxQuery {
		p.query += t
	}
}
