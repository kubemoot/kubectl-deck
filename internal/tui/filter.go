package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const maxQuery = 64

// fuzzy reports whether the query's letters appear in the text in order, without regard to case: "grf" finds
// "Grafana". An empty query matches everything.
func fuzzy(query, text string) bool {
	q := []rune(strings.ToLower(query))
	if len(q) == 0 {
		return true
	}
	i := 0
	for _, r := range strings.ToLower(text) {
		if r == q[i] {
			i++
			if i == len(q) {
				return true
			}
		}
	}
	return false
}

// tagTerm starts a word of the filter that asks for a tag.
const tagTerm = "tag:"

// splitQuery separates the tag: words of a filter from the text of it. A filter with no tag: word keeps its text as
// typed; "tag:" with nothing after it asks for nothing.
func splitQuery(query string) (text string, tags []string) {
	if !strings.Contains(query, tagTerm) {
		return query, nil
	}
	var words []string
	for _, w := range strings.Fields(query) {
		tag, ok := strings.CutPrefix(w, tagTerm)
		switch {
		case !ok:
			words = append(words, w)
		case tag != "":
			tags = append(tags, strings.ToLower(tag))
		}
	}
	return strings.Join(words, " "), tags
}

// matches reports whether the row passes the filter: it has every tag the query asks for, and the rest of the query is
// a fuzzy match of its name, group or description.
func (m Model) matches(r menu.Row) bool {
	text, tags := splitQuery(m.query)
	if !r.HasTags(tags) {
		return false
	}
	return text == "" || fuzzy(text, r.Name) || fuzzy(text, r.Group) || fuzzy(text, r.Description)
}

// filterKey handles a key while the filter is being typed: text goes into the query, enter keeps the filter, esc
// clears it, and the arrows still move.
func (m Model) filterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch k := msg.String(); k {
	case keyCtrlC:
		m.quitting = true
		return m, tea.Quit
	case "esc":
		m.clearFilter()
	case keyEnter:
		m.filtering = false
	case keyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
	case keyUp, keyDown:
		keyActions[k](&m)
	default:
		m.typeInto(msg.Key().Text)
	}
	m.cursor, m.hover = clampTo(m.cursor, len(m.visible())), -1
	return m, nil
}

// typeInto adds printable text to the query, up to a limit.
func (m *Model) typeInto(text string) {
	text = sanitize.Clean(text)
	if len([]rune(m.query))+len([]rune(text)) <= maxQuery {
		m.query += text
	}
}

func (m *Model) clearFilter() {
	m.filtering, m.query = false, ""
}

func clampTo(i, n int) int {
	return max(0, min(i, n-1))
}
