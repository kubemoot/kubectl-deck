package settings

import (
	"net/url"
	"strings"
	"testing"
)

func TestNewInEntriesOpensTheOwnEntryFormWithALinkToAddADiscoveredDashboard(t *testing.T) {
	r, c, _ := pagesRig(t)
	if page := r.do("GET", "/entries", c, nil, nil).text; !strings.Contains(page, `href="/entries?new=1"`) || strings.Contains(page, "choose=1") {
		t.Fatalf("+ New leads straight to the form:\n%s", page)
	}
	own := r.do("GET", "/entries?new=1", c, nil, nil).text
	if !strings.Contains(own, `name="was" value=""`) || !strings.Contains(own, `id="f-name"`) {
		t.Fatal("the default is the new-entry form")
	}
	link := strings.Index(own, "or add a discovered dashboard to a group")
	if link < 0 || link > strings.Index(own, `id="editform"`) || !strings.Contains(own, `href="/entries?add=discovered"`) {
		t.Fatalf("the link to the other way sits above the form:\n%s", own)
	}
	if dup := r.do("GET", "/entries?new=1&dup=Dash", c, nil, nil).text; strings.Contains(dup, "or add a discovered dashboard") {
		t.Error("a copy has no such link")
	}
}

func TestAddingDiscoveredDashboardsToAGroupWritesOverridesAndCopiesNothing(t *testing.T) {
	r, c, csrf := pagesRig(t)
	form := r.do("GET", "/entries?add=discovered", c, nil, nil).text
	for _, want := range []string{`name="entries" value="Grafana"`, `id="disc-find"`, `name="group"`, "New group..."} {
		if !strings.Contains(form, want) {
			t.Errorf("the add form lacks %q", want)
		}
	}
	r.post("/entries/add-discovered", c, csrf, url.Values{"group": {"Lab"}, "entries": {"Grafana"}})
	text := r.config()
	if !strings.Contains(text, `"group": "Lab"`) || strings.Count(text, `"Grafana"`) != 2 {
		t.Fatalf("an override sets the group, and the group lists the name (once in each):\n%s", text)
	}
	if strings.Contains(text, `"kind": "forward"`) {
		t.Fatalf("nothing is copied into entries:\n%s", text)
	}
}

func TestADiscoveredRowHasEditAndAMarkerOnceEditedAndDuplicateSaysWhyItIsForVariants(t *testing.T) {
	r, c, csrf := pagesRig(t)
	page := r.do("GET", "/discovered?item=Grafana", c, nil, nil).text
	for _, want := range []string{`aria-label="Edit Grafana"`, `href="/discovered?item=Grafana"`, "use Edit to change this one"} {
		if !strings.Contains(page, want) {
			t.Errorf("the discovered list lacks %q", want)
		}
	}
	if strings.Contains(page, "edited") {
		t.Error("no override, no marker")
	}
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {""}, "path": {"/d/home"}, "localPort": {"3030"}, "credSource": {""}})
	if got := r.do("GET", "/discovered?item=Grafana", c, nil, nil).text; !strings.Contains(got, "edited") || !strings.Contains(got, `value="/d/home"`) || !strings.Contains(got, `value="3030"`) {
		t.Fatalf("the override form carries path and local port, and the row is marked:\n%s", got)
	}
}
