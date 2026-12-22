package cmd

import (
	"fmt"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/pages"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// onPage returns the entries that show on the named page, or all of them when no page is named. An unknown page is
// an error that lists the pages there are.
func onPage(s *session.Session, m *session.Menu, name string) ([]entry.Entry, error) {
	if name == "" {
		return m.Entries, nil
	}
	tabs := pages.TabsIn(m.File, s.Current().Context)
	tab, ok := pages.Find(tabs, name)
	if !ok {
		return nil, fmt.Errorf("no page called %q; the pages are %s", name, pages.Names(tabs))
	}
	return tab.Filter(m.Entries, s.Current().Context), nil
}

// pageNames answers, for a row, the names of the configured pages it shows on (the All tab is every row, so it is not
// named).
func pageNames(m *session.Menu, pinned string) func(menu.Row) []string {
	var tabs []pages.Tab
	for _, t := range pages.TabsIn(m.File, pinned) {
		if !t.All {
			tabs = append(tabs, t)
		}
	}
	return func(r menu.Row) []string {
		var names []string
		for _, t := range tabs {
			if t.Match(pages.FromRow(r), pinned) {
				names = append(names, t.Name)
			}
		}
		return names
	}
}

// favoriteEntry is the favorite of the page named, or of the page open last in this context when none is named (the
// first page when none was). A favorite that is not on the page right now, hidden or gone, is said in words.
func favoriteEntry(s *session.Session, m *session.Menu, page string) (entry.Entry, error) {
	tabs := pages.Tabs(m.File)
	tab := tabs[0]
	if page == "" {
		if last, ok := pages.Find(tabs, s.Store.Page(s.Current().Context)); ok {
			tab = last
		}
	} else if t, ok := pages.Find(tabs, page); ok {
		tab = t
	} else {
		return entry.Entry{}, fmt.Errorf("no page called %q; the pages are %s", page, pages.Names(tabs))
	}
	name := m.File.FavoriteOf(tab.Name)
	if name == "" {
		return entry.Entry{}, fmt.Errorf("no favorite on the page %s; press * on an entry in the menu to set one", tab.Name)
	}
	for _, e := range tab.Filter(m.Entries, s.Current().Context) {
		if e.Called(name) && !e.Hide {
			return e, nil
		}
	}
	return entry.Entry{}, fmt.Errorf("the favorite, %s, isn't on the page %s right now", name, tab.Name)
}
