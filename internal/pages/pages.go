// Package pages decides which entries show on which page. A page is a tab of the menu: an ordered list of groups, and
// it shows the entries of those groups. The text UI, "list --page" and "open --page" all ask the same function.
package pages

import (
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

// Subject is what a page looks at: an entry or a menu row, reduced to its name and group.
type Subject struct {
	Name  string
	Group string
}

// FromEntry reduces an entry to a Subject.
func FromEntry(e entry.Entry) Subject { return Subject{Name: e.Name, Group: config.GroupOf(e)} }

// FromRow reduces a menu row to a Subject, the same strings FromEntry gives for its entry.
func FromRow(r menu.Row) Subject { return Subject{Name: r.Name, Group: r.Group} }

// Tab is one tab of the menu.
type Tab struct {
	Name string
	Page config.Page
	// All is the tab deck adds itself, which shows every entry.
	All bool
}

// Tabs returns the tabs in order: the configured pages, then All unless the file turns it off. With no pages there
// is one tab, All.
func Tabs(f *config.File) []Tab {
	tabs := make([]Tab, 0, len(f.Pages)+1)
	for _, p := range f.Pages {
		tabs = append(tabs, Tab{Name: p.Name, Page: p})
	}
	if len(tabs) == 0 || f.AllTab() {
		tabs = append(tabs, Tab{Name: config.AllName, All: true})
	}
	return tabs
}

// TabsIn is Tabs for a context: the pages that name contexts show only in those.
func TabsIn(f *config.File, context string) []Tab {
	all := Tabs(f)
	out := all[:0:0]
	for _, t := range all {
		if t.All || config.Shows(t.Page.ShowIn, context) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		out = append(out, Tab{Name: config.AllName, All: true})
	}
	return out
}

// Find returns the tab with the name, without regard to case.
func Find(tabs []Tab, name string) (Tab, bool) {
	for _, t := range tabs {
		if strings.EqualFold(t.Name, name) {
			return t, true
		}
	}
	return Tab{}, false
}

// Names lists the tab names, for messages.
func Names(tabs []Tab) string {
	names := make([]string, len(tabs))
	for i, t := range tabs {
		names[i] = t.Name
	}
	return strings.Join(names, ", ")
}

// Match reports whether the subject shows on the tab: the All tab shows everything, a page the entries of the groups
// it lists. pinned is the kube context deck runs in.
func (t Tab) Match(s Subject, _ string) bool {
	return t.All || t.Page.HasGroup(s.Group)
}

// Filter returns the entries that show on the tab. The entries come in menu order (groups in group order, entries in
// their group's order); a page shows its groups in its own order, so each of its groups is gathered in turn.
func (t Tab) Filter(es []entry.Entry, pinned string) []entry.Entry {
	if t.All {
		return append(make([]entry.Entry, 0, len(es)), es...)
	}
	out := make([]entry.Entry, 0, len(es))
	for _, g := range t.Page.Groups {
		for _, e := range es {
			if strings.EqualFold(config.GroupOf(e), g) && t.Match(FromEntry(e), pinned) {
				out = append(out, e)
			}
		}
	}
	return out
}

// Warnings names the groups a page lists that no entry has and the file does not list: a likely typo, reported and never an error, because a
// group can be empty on this cluster and full on another.
func Warnings(f *config.File, groups []string) []string {
	have := map[string]bool{}
	for _, g := range groups {
		have[strings.ToLower(g)] = true
	}
	var out []string
	for _, g := range f.Groups {
		have[strings.ToLower(g.Name)] = true
	}
	for _, p := range f.Pages {
		for _, g := range p.Groups {
			if !have[strings.ToLower(g)] {
				out = append(out, fmt.Sprintf("page %q lists the group %q, which no entry has", p.Name, g))
			}
		}
	}
	return out
}
