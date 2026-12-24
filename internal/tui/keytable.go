package tui

import (
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/keys"
)

// scrollWord labels the keys that scroll a panel.
const scrollWord = "Scroll"

// The labels the key lines look up in the key table, which lives in the keys package.
const (
	labelSelect = keys.LabelSelect
	labelFilter = keys.LabelFilter
	labelMouse  = keys.LabelMouse
)

var keyTable = keys.Table

// keyHints are the key table's header entries, in the order the grid fills them.
func keyHints() []hint {
	var out []hint
	for _, label := range headerOrder {
		for _, g := range keyTable {
			for _, k := range g.Keys {
				if k.Header && k.Label == label {
					out = append(out, hint{key: k.Keys, label: k.Label, press: k.Press})
				}
			}
		}
	}
	return out
}

// headerOrder is the order of the header's grid, by label; the keys and labels themselves come from the table.
var headerOrder = []string{"Open", "Favorite", labelFilter, "Page", labelSelect, "Reorder", "Hide", "Delete", "Settings", labelMouse, "Help", "Quit"}

// keyHelp draws the key table for the help screen, a group at a time.
func (m Model) keyHelp() string {
	var b strings.Builder
	for i, g := range keyTable {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(m.th.group.Render(g.Title) + "\n")
		for _, k := range g.Keys {
			b.WriteString(hang(fmt.Sprintf("  %-14s ", k.Keys), k.Desc, m.width) + "\n")
		}
	}
	return b.String()
}

// keyPair is one key and the word for what it does, as a key line shows it.
type keyPair struct{ keys, label string }

// tableKeys is the keys the key table shows for the entry with that label, so a key line never spells a key the table
// does not.
func tableKeys(label string) string {
	for _, g := range keyTable {
		for _, k := range g.Keys {
			if k.Label == label {
				return k.Keys
			}
		}
	}
	return ""
}

// named capitalizes a key that is a word, as the key line shows it: enter becomes Enter, esc becomes Esc.
func named(keys string) string {
	if len(keys) > 1 && keys[0] >= 'a' && keys[0] <= 'z' && !strings.ContainsAny(keys, " /") {
		return strings.ToUpper(keys[:1]) + keys[1:]
	}
	return keys
}

// keyLine draws pairs in the main menu's style: the key, then its word, three spaces between pairs.
func (m Model) keyLine(pairs ...keyPair) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = m.th.key.Render(p.keys) + m.th.dim.Render(" "+p.label)
	}
	return strings.Join(parts, "   ")
}

// keyPairs is the key line of a picker, taken from the key table: Select, what Enter does, Filter and Cancel. While
// the filter takes text the letters are text, so Select shows the arrows only and Esc clears the filter.
func (p *picker) keyPairs() []keyPair {
	enter := firstNonEmpty(p.enter, "Choose")
	selectKeys := tableKeys(labelSelect)
	cancel := keyPair{named(tableKeys(wordCancel)), wordCancel}
	scroll := keyPair{panelScrollKeys, scrollWord}
	if p.filtering {
		selectKeys = strings.Fields(selectKeys)[0]
		scroll.keys = filterScrollKeys
		if !p.allowNew {
			cancel.label = "Clear filter"
		}
		return []keyPair{{selectKeys, labelSelect}, scroll, {named(tableKeys("Open")), enter}, cancel}
	}
	return []keyPair{{selectKeys, labelSelect}, scroll, {named(tableKeys("Open")), enter}, {tableKeys(labelFilter), labelFilter}, cancel}
}
