package pages

import (
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/menu"
)

func file(pages ...config.Page) *config.File { return &config.File{Pages: pages} }

func TestNoPagesMeansOneImplicitAllPage(t *testing.T) {
	tabs := Tabs(file())
	if len(tabs) != 1 || tabs[0].Name != "All" || !tabs[0].All {
		t.Fatalf("%+v", tabs)
	}
	if !tabs[0].Match(Subject{Name: "x"}, "ctx") {
		t.Fatal("All shows everything")
	}
	off := false
	f := file()
	f.ShowAll = &off
	if len(Tabs(f)) != 1 {
		t.Fatal("showAll false with no pages still leaves the one All page")
	}
}

func TestAllIsAddedLastUnlessTurnedOff(t *testing.T) {
	f := file(config.Page{Name: "Homelab", Groups: []string{"Lab"}}, config.Page{Name: "Kube", Groups: []string{"K"}})
	tabs := Tabs(f)
	if len(tabs) != 3 || tabs[0].Name != "Homelab" || tabs[1].Name != "Kube" || tabs[2].Name != "All" {
		t.Fatalf("%+v", tabs)
	}
	off := false
	f.ShowAll = &off
	if got := Tabs(f); len(got) != 2 || got[1].Name != "Kube" {
		t.Fatalf("%+v", got)
	}
}

func TestAnEntryShowsOnAPageThatListsItsGroup(t *testing.T) {
	p := Tab{Name: "P", Page: config.Page{Name: "P", Groups: []string{"Observability"}}}
	for name, c := range map[string]struct {
		s    Subject
		want bool
	}{
		"by group":                     {Subject{Name: "a", Group: "Observability"}, true},
		"group without regard to case": {Subject{Name: "a", Group: "observability"}, true},
		"another group":                {Subject{Name: "a", Group: "Other"}, false},
	} {
		if got := p.Match(c.s, "elsewhere"); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	if config.GroupOf(entry.Entry{}) != "Other" || FromEntry(entry.Entry{Name: "x"}).Group != "Other" {
		t.Error("an entry with no group is in Other")
	}
}

func TestAPageShowsItsGroupsInItsOwnOrderWithEachGroupsEntriesInGroupOrder(t *testing.T) {
	f := &config.File{
		Pages:  []config.Page{{Name: "P", Groups: []string{"Tools", "Obs"}}},
		Groups: []config.Group{{Name: "Obs", Entries: []string{"zz", "aa"}}, {Name: "Tools"}},
	}
	es := f.Merge([]entry.Entry{{Name: "aa", Group: "Obs", Source: entry.SourceService}, {Name: "zz", Group: "Obs", Source: entry.SourceService},
		{Name: "t1", Group: "Tools", Source: entry.SourceService}, {Name: "o", Source: entry.SourceService}}, "")
	var all []string
	for _, e := range es {
		all = append(all, e.Name)
	}
	if strings.Join(all, ",") != "zz,aa,t1,o" {
		t.Fatalf("the All tab: groups in group order, then the rest, Other last: %v", all)
	}
	tab, _ := Find(Tabs(f), "P")
	var got []string
	for _, e := range tab.Filter(es, "") {
		got = append(got, e.Name)
	}
	if strings.Join(got, ",") != "t1,zz,aa" {
		t.Fatalf("the page: its groups in its order: %v", got)
	}
}

func TestFilterKeepsTheOrderAndFindIgnoresCase(t *testing.T) {
	tabs := Tabs(file(config.Page{Name: "Lab", Groups: []string{"g"}}))
	es := []entry.Entry{{Name: "b", Group: "g"}, {Name: "x", Group: "h"}, {Name: "a", Group: "G"}}
	tab, ok := Find(tabs, "lab")
	if !ok {
		t.Fatal("not found")
	}
	got := tab.Filter(es, "")
	if len(got) != 2 || got[0].Name != "b" || got[1].Name != "a" {
		t.Fatalf("%+v", got)
	}
	if _, ok := Find(tabs, "nope"); ok {
		t.Fatal("found a page that is not there")
	}
	if Names(tabs) != "Lab, All" {
		t.Fatalf("%s", Names(tabs))
	}
}

func TestAnUnknownGroupIsAWarningNamingThePage(t *testing.T) {
	f := file(config.Page{Name: "Lab", Groups: []string{"Observability", "Typo", "Kept"}})
	f.Groups = []config.Group{{Name: "kept"}}
	w := Warnings(f, []string{"observability"})
	if len(w) != 1 || !strings.Contains(w[0], `"Lab"`) || !strings.Contains(w[0], `"Typo"`) {
		t.Fatalf("%v", w)
	}
	if len(Warnings(file(), nil)) != 0 {
		t.Fatal("no pages, no warnings")
	}
}

func TestARowAndItsEntryAreTheSameSubject(t *testing.T) {
	e := entry.Entry{Name: "Grafana", Group: "Obs", Source: entry.SourceCatalog}
	if got, want := FromRow(menu.NewRow(e, forward.Status{})), FromEntry(e); got != want {
		t.Fatalf("%+v vs %+v", got, want)
	}
}

func TestTabsInLeavesOutThePagesOfOtherContextsAndAlwaysKeepsAnAllTab(t *testing.T) {
	f := &config.File{Pages: []config.Page{{Name: "Lab", Groups: []string{"A"}, ShowIn: []string{"homelab"}}, {Name: "Everywhere", Groups: []string{"B"}}}}
	if got := Names(TabsIn(f, "prod")); got != "Everywhere, All" {
		t.Errorf("prod: %s", got)
	}
	if got := Names(TabsIn(f, "homelab")); got != "Lab, Everywhere, All" {
		t.Errorf("homelab: %s", got)
	}
	only := &config.File{Pages: []config.Page{{Name: "Lab", Groups: []string{"A"}, ShowIn: []string{"homelab"}}}}
	off := false
	only.ShowAll = &off
	if got := Names(TabsIn(only, "prod")); got != "All" {
		t.Errorf("a context with no page still has the All tab: %s", got)
	}
}
