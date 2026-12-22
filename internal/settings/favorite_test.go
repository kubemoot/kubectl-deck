package settings

import (
	"net/url"
	"strings"
	"testing"
)

func TestEachEntryRowHasAStarPerPageThatShowsItWithALabelAndAPressedState(t *testing.T) {
	r, c, _ := pagesRig(t)
	page := r.do("GET", "/entries?item=Dash", c, nil, nil).text
	for _, want := range []string{
		`aria-label="Make Dash the favorite of Gamma"`, `aria-label="Make Dash the favorite of All"`, `aria-pressed="false"`, `hx-post="/favorite/toggle"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the entries list lacks %q", want)
		}
	}
	if strings.Contains(page, `aria-label="Make Dash the favorite of Alpha"`) {
		t.Error("Alpha does not show Dash, so it has no star for it")
	}
}

func TestAStarSetsReplacesAndClearsThePagesFavoriteAndIsPressed(t *testing.T) {
	r, c, csrf := pagesRig(t)
	toggle := func(name, page string) {
		r.post("/favorite/toggle", c, csrf, url.Values{"was": {name}, "page": {page}, "cat": {"entries"}, "item": {name}})
	}
	toggle("Dash", "Gamma")
	if !strings.Contains(r.config(), `"favorite": "Dash"`) {
		t.Fatalf("%s", r.config())
	}
	if page := r.do("GET", "/entries?item=Dash", c, nil, nil).text; !strings.Contains(page, `aria-pressed="true"`) {
		t.Error("the star of the favorite is pressed")
	}
	toggle("Dash", "Gamma")
	if strings.Contains(r.config(), `"favorite"`) {
		t.Fatalf("pressing the star again clears it:\n%s", r.config())
	}
	toggle("Dash", "All")
	if !strings.Contains(r.config(), `"favorite": "Dash"`) {
		t.Fatalf("the All tab keeps its own at the top:\n%s", r.config())
	}
}

func TestADiscoveredEntryHasStarsToo(t *testing.T) {
	r, c, csrf := pagesRig(t)
	page := r.do("GET", "/discovered?item=Grafana", c, nil, nil).text
	if !strings.Contains(page, `aria-label="Make Grafana the favorite of Beta"`) {
		t.Fatalf("a catalog entry is on the sources page:\n%s", page)
	}
	r.post("/favorite/toggle", c, csrf, url.Values{"was": {"Grafana"}, "page": {"Beta"}, "cat": {"discovered"}, "item": {"Grafana"}})
	if !strings.Contains(r.config(), `"favorite": "Grafana"`) {
		t.Fatalf("%s", r.config())
	}
}

func TestThePageFormHasAFavoriteSelectOfTheEntriesThePageShowsAndSavesIt(t *testing.T) {
	r, c, csrf := pagesRig(t)
	page := r.do("GET", "/pages?item=Gamma", c, nil, nil).text
	for _, want := range []string{`name="favorite"`, `<option value="" selected>No favorite</option>`, `<option value="Dash">Dash</option>`, `hx-post="/pages/preview"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page form lacks %q", want)
		}
	}
	r.post("/pages/save", c, csrf, url.Values{"was": {"Gamma"}, "name": {"Gamma"}, "favorite": {"Dash"}})
	if !strings.Contains(r.config(), `"favorite": "Dash"`) {
		t.Fatalf("%s", r.config())
	}
}

func TestAFavoriteThePageNoLongerShowsStaysListedAndStaysSet(t *testing.T) {
	r, c, csrf := pagesRig(t)
	r.seed(`{"pages":[{"name":"Gamma","groups":["Other"],"favorite":"Gone"}],"entries":[{"name":"Dash","kind":"url","url":"https://a.example"}]}`)
	page := r.do("GET", "/pages?item=Gamma", c, nil, nil).text
	if !strings.Contains(page, `<option value="Gone" selected>Gone (not on this page now)</option>`) {
		t.Fatalf("the missing favorite is kept and marked:\n%s", page)
	}
	r.post("/pages/save", c, csrf, url.Values{"was": {"Gamma"}, "name": {"Gamma"}, "favorite": {"Gone"}})
	if !strings.Contains(r.config(), `"favorite": "Gone"`) {
		t.Fatalf("saving the page keeps it:\n%s", r.config())
	}
}

func TestThePreviewNamesTheFavoriteAndSaysWhenItIsMissing(t *testing.T) {
	r, c, csrf := pagesRig(t)
	post := func(f url.Values) string { return r.post("/pages/preview", c, csrf, f).text }
	if got := post(url.Values{"was": {"Gamma"}, "favorite": {"Dash"}}); got != "This page shows 1 entries: Dash. Favorite: Dash" {
		t.Fatalf("%q", got)
	}
	if got := post(url.Values{"was": {"Gamma"}, "favorite": {"Grafana"}}); !strings.Contains(got, "The favorite, Grafana, isn&#39;t on this page right now") {
		t.Fatalf("%q", got)
	}
}

func TestRenamingAnEntryCarriesTheFavoriteAndDeletingClearsIt(t *testing.T) {
	r, c, csrf := pagesRig(t)
	r.seed(`{"favorite":"Dash","pages":[{"name":"Gamma","groups":["Other"],"favorite":"Dash"}],"entries":[{"name":"Dash","kind":"url","url":"https://a.example"}]}`)
	r.post("/entries/save", c, csrf, url.Values{"was": {"Dash"}, "name": {"Board"}, "kind": {"url"}, "url": {"https://a.example"}})
	got := r.config()
	if strings.Count(got, `"favorite": "Board"`) != 2 || strings.Contains(got, `"favorite": "Dash"`) {
		t.Fatalf("both favorites follow the rename:\n%s", got)
	}
	r.post("/entries/delete", c, csrf, url.Values{"was": {"Board"}})
	if strings.Contains(r.config(), `"favorite"`) {
		t.Fatalf("deleting the entry clears its favorites:\n%s", r.config())
	}
}

func TestRenamingADiscoveredEntryCarriesTheFavoriteAlong(t *testing.T) {
	r, c, csrf := pagesRig(t)
	r.seed(`{"pages":[{"name":"Beta","groups":["Observability"],"favorite":"Grafana"}]}`)
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {"Graphs"}})
	if got := r.config(); !strings.Contains(got, `"favorite": "Graphs"`) {
		t.Fatalf("%s", got)
	}
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {""}})
	if got := r.config(); !strings.Contains(got, `"favorite": "Grafana"`) {
		t.Fatalf("clearing the rename carries it back:\n%s", got)
	}
}

func TestDeletingARenamingOverrideCarriesTheFavoriteBack(t *testing.T) {
	r, c, csrf := pagesRig(t)
	r.seed(`{"pages":[{"name":"Beta","groups":["Observability"],"favorite":"Grafana"}],"groups":[{"name":"Observability","entries":["Grafana"]}]}`)
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {"Graphs"}})
	r.post("/overrides/delete", c, csrf, url.Values{"name": {"Grafana"}})
	got := r.config()
	if !strings.Contains(got, `"favorite": "Grafana"`) || strings.Contains(got, "Graphs") {
		t.Fatalf("the favorite and the group list name what nothing has:\n%s", got)
	}
}

func TestARenameScopedToOneContextLeavesTheSharedReferences(t *testing.T) {
	r, c, csrf := pagesRig(t)
	r.seed(`{"pages":[{"name":"Beta","groups":["Observability"],"favorite":"Grafana"}],"groups":[{"name":"Observability","entries":["Grafana"]}]}`)
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {"Graphs"}, "showMode": {"only"}, "showIn": {"staging"}})
	got := r.config()
	if !strings.Contains(got, `"Graphs"`) || !strings.Contains(got, `"favorite": "Grafana"`) || strings.Count(got, `"Grafana"`) < 2 {
		t.Fatalf("another context's favorite and group list stay:\n%s", got)
	}
}
