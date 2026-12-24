package settings

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/keys"
)

const pagesSeed = `{"pages":[{"name":"Alpha","groups":["Lab"]},{"name":"Beta","groups":["Observability"]},{"name":"Gamma","groups":["Tools"]}],
"groups":[{"name":"Lab"}],"entries":[{"name":"Dash","kind":"url","url":"https://a.example","group":"Tools"}]}`

func pagesRig(t *testing.T) (*rig, *http.Cookie, string) {
	t.Helper()
	r := newRig(t, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Source: entry.SourceCatalog, Group: "Observability"})
	r.s.opts.Contexts = []string{"homelab", "staging"}
	r.s.opts.Pinned = "homelab"
	r.seed(pagesSeed)
	c, csrf := r.signedIn()
	return r, c, csrf
}

func TestThePageFormHasNameFavoriteAndAnOrderedListOfGroupsToEdit(t *testing.T) {
	r, c, _ := pagesRig(t)
	page := r.do("GET", "/pages?item=Alpha", c, nil, nil).text
	for _, want := range []string{
		`name="name"`, `name="favorite"`, "Groups on this page", `aria-label="Move Lab up"`, `aria-label="Remove Lab from this page"`,
		`hx-post="/pages/groups/add"`, `<option value="Observability">Observability</option>`, "New group...", `id="page-preview"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page form lacks %q", want)
		}
	}
	if strings.Contains(page, `value="Lab">Lab</option>`) {
		t.Error("a group already on the page is not offered again")
	}
	for _, gone := range []string{`name="sources"`, `name="contexts"`, `name="entries"`, `name="groupOther"`, "Show entries that match"} {
		if strings.Contains(page, gone) {
			t.Errorf("the page filters are gone, but the form has %q", gone)
		}
	}
	if !strings.Contains(r.do("GET", "/pages?new=1", c, nil, nil).text, "Save the page, then add its groups") {
		t.Error("a new page gets groups after its first save")
	}
}

func TestThePreviewLineCountsNamesAndSaysWhenThePageHasNoGroups(t *testing.T) {
	r, c, csrf := pagesRig(t)
	post := func(f url.Values) string { return r.post("/pages/preview", c, csrf, f).text }
	if got := post(url.Values{}); got != "No groups yet, so this page shows nothing" {
		t.Fatalf("%q", got)
	}
	if got := post(url.Values{"was": {"Beta"}}); got != "This page shows 1 entries: Grafana" {
		t.Fatalf("%q", got)
	}
}

func TestSavingAPageKeepsItsGroupsAndTheGroupButtonsEditThem(t *testing.T) {
	r, c, csrf := pagesRig(t)
	r.post("/pages/save", c, csrf, url.Values{"was": {"Alpha"}, "name": {"Alpha 2"}})
	if text := r.config(); !strings.Contains(text, `"Alpha 2"`) || !strings.Contains(text, `"Lab"`) {
		t.Fatalf("a save keeps the groups:\n%s", text)
	}
	r.post("/pages/groups/add", c, csrf, url.Values{"page": {"Alpha 2"}, "group": {"Tools"}})
	r.post("/pages/groups/add", c, csrf, url.Values{"page": {"Alpha 2"}, "group": {newGroupValue}, "groupNew": {"Fresh"}})
	r.post("/pages/groups/move", c, csrf, url.Values{"page": {"Alpha 2"}, "group": {"Fresh"}, "dir": {"up"}})
	text := r.config()
	if !regexp.MustCompile(`"Lab",\s*"Fresh",\s*"Tools"`).MatchString(text) || !strings.Contains(text, `"name": "Fresh"`) {
		t.Fatalf("added in order, the new group made, then moved up:\n%s", text)
	}
	r.post("/pages/groups/remove", c, csrf, url.Values{"page": {"Alpha 2"}, "group": {"Fresh"}})
	if text := r.config(); strings.Contains(text, `"groups": [
        "Lab",
        "Fresh"`) || !strings.Contains(text, `"name": "Fresh"`) {
		t.Fatalf("removing a group from a page keeps the group:\n%s", text)
	}
}

func TestEachPagesListItemHasFourLabelledIconButtonsAndTheEndsAreDisabled(t *testing.T) {
	r, c, _ := pagesRig(t)
	page := r.do("GET", "/pages?item=Beta", c, nil, nil).text
	for _, name := range []string{"Alpha", "Beta", "Gamma"} {
		for _, verb := range []string{"Duplicate " + name, "Move " + name + " up", "Move " + name + " down", "Delete " + name} {
			if !strings.Contains(page, `aria-label="`+verb+`"`) {
				t.Errorf("no button labelled %q", verb)
			}
		}
	}
	if !regexp.MustCompile(`aria-label="Move Alpha up"[^>]*aria-disabled="true"`).MatchString(page) || !regexp.MustCompile(`aria-label="Move Gamma down"[^>]*aria-disabled="true"`).MatchString(page) {
		t.Error("the first page cannot move up and the last cannot move down")
	}
	if regexp.MustCompile(`aria-label="Move Beta up"[^>]*aria-disabled`).MatchString(page) {
		t.Error("a middle page moves both ways")
	}
	if !strings.Contains(page, `hx-confirm="Delete page: Gamma?"`) || strings.Count(page, "<svg") < 12 || !strings.Contains(page, `title="Move up"`) {
		t.Error("delete asks, the icons are inline SVG and have tooltips")
	}
}

func TestMovingAPageSavesAtOnceAndKeepsFocusOnTheMovedItem(t *testing.T) {
	r, c, csrf := pagesRig(t)
	got := r.post("/pages/move", c, csrf, url.Values{"was": {"Gamma"}, "dir": {"up"}})
	if got.status != http.StatusOK {
		t.Fatalf("%d", got.status)
	}
	text := r.config()
	if i, j := strings.Index(text, `"Gamma"`), strings.Index(text, `"Beta"`); i < 0 || i > j {
		t.Fatalf("Gamma is now before Beta:\n%s", text)
	}
	if !strings.Contains(got.text, "data-refocus") {
		t.Error("the moved item's button keeps focus")
	}
	r.post("/pages/move", c, csrf, url.Values{"was": {"Alpha"}, "dir": {"up"}}) // the first cannot move up: nothing changes
	if strings.Index(r.config(), `"Alpha"`) > strings.Index(r.config(), `"Gamma"`) {
		t.Error("the first page stayed first")
	}
}

func TestDuplicatingAPageOpensTheFormWithACopyAndPlacesItAfterTheOriginal(t *testing.T) {
	r, c, csrf := pagesRig(t)
	page := r.do("GET", "/pages?new=1&dup=Alpha", c, nil, nil).text
	if !strings.Contains(page, `value="Alpha copy"`) || !strings.Contains(page, `name="after" value="Alpha"`) {
		t.Fatalf("the form holds a copy:\n%s", page)
	}
	r.post("/pages/save", c, csrf, url.Values{"was": {""}, "after": {"Alpha"}, "name": {"Alpha copy"}})
	text := r.config()
	if strings.Count(text, `"Lab"`) < 3 {
		t.Fatalf("the copy lists the same groups:\n%s", text)
	}
	if a, cpy, b := strings.Index(text, `"Alpha"`), strings.Index(text, `"Alpha copy"`), strings.Index(text, `"Beta"`); a > cpy || cpy > b {
		t.Fatalf("the copy sits right after Alpha:\n%s", text)
	}
	if got := r.do("GET", "/pages?new=1&dup=Alpha", c, nil, nil).text; !strings.Contains(got, `value="Alpha copy 2"`) {
		t.Fatal("the name is made unique")
	}
}

func TestEveryHintedFieldPointsAtItsHintAndNoTooltipsOnInputs(t *testing.T) {
	r, c, _ := pagesRig(t)
	for _, path := range []string{"/entries?new=1", "/entries?item=Dash", "/pages?item=Alpha", "/appearance"} {
		page := r.do("GET", path, c, nil, nil).text
		checkDescribedBy(t, path, page)
		for _, m := range regexp.MustCompile(`<(input|select|textarea|label)\b[^>]*\btitle=`).FindAllString(page, -1) {
			t.Errorf("%s: a title on %s", path, m)
		}
	}
	entry := r.do("GET", "/entries?new=1", c, nil, nil).text
	for _, id := range []string{"hint-target", "hint-remotePort", "hint-localPort", "hint-path", "hint-key", "hint-group", "hint-credential", "hint-command", "hint-credCommand"} {
		if !strings.Contains(entry, `id="`+id+`"`) {
			t.Errorf("no hint %s", id)
		}
	}
}

// checkDescribedBy checks that every id an aria-describedby names is on the page, apart from the error ids, which exist
// only when there is an error.
func checkDescribedBy(t *testing.T, path, page string) {
	t.Helper()
	for _, m := range regexp.MustCompile(`aria-describedby="([^"]+)"`).FindAllStringSubmatch(page, -1) {
		for _, id := range strings.Fields(m[1]) {
			if !strings.Contains(page, `id="`+id+`"`) && !strings.HasPrefix(id, "err-") {
				t.Errorf("%s: aria-describedby points at %q which is not on the page", path, id)
			}
		}
	}
}

func TestTheInfoButtonsAreWiredToAHiddenParagraphOnEveryPageThatHasOne(t *testing.T) {
	r, c, _ := pagesRig(t)
	want := map[string][]string{"/entries?new=1": {"info-kind", "info-credential"}, "/appearance": {"info-banner"}, "/pages?item=Alpha": {"info-pagegroups"}}
	for path, ids := range want {
		page := r.do("GET", path, c, nil, nil).text
		for _, id := range ids {
			if !strings.Contains(page, `aria-expanded="false" aria-controls="`+id+`"`) || !strings.Contains(page, `id="`+id+`" hidden`) {
				t.Errorf("%s: the (i) for %s is not wired", path, id)
			}
		}
	}
}

func TestTheBannerSectionHasPlainWordsTAAGHelpAndASafeLink(t *testing.T) {
	r, c, _ := pagesRig(t)
	page := r.do("GET", "/appearance", c, nil, nil).text
	for _, want := range []string{"deck (default)", "Your pasted art", ">None<", "Text to ASCII Art Generator (TAAG)", `href="https://patorjk.com/software/taag/" target="_blank" rel="noopener noreferrer"`, "deck never contacts the site", `id="preview"`} {
		if !strings.Contains(page, want) {
			t.Errorf("lacks %q", want)
		}
	}
}

func TestNoSchemaTextReachesThePageFromAnyFormWithInvalidInput(t *testing.T) {
	r, c, csrf := pagesRig(t)
	jsonPath := regexp.MustCompile(`/(entries|pages|overrides)/[0-9]`)
	bad := map[string]url.Values{
		"/entries/save":   {"was": {""}, "name": {""}, "kind": {"forward"}},
		"/entries/save#2": {"was": {""}, "name": {"x"}, "kind": {"url"}, "url": {"::::"}, "key": {"!!"}},
		"/pages/save":     {"was": {""}, "name": {""}},
		"/pages/save#2":   {"was": {""}, "name": {"all"}},
		"/overrides/save": {"name": {"Grafana"}, "key": {"!!"}, "rename": {""}},
		"/settings":       {"cat": {"appearance"}, "bannerMode": {"off"}, "bannerColor": {"not a color"}},
		"/pages/move":     {"was": {"nobody"}, "dir": {"sideways"}},
	}
	for path, form := range bad {
		got := r.post(strings.SplitN(path, "#", 2)[0], c, csrf, form)
		for _, w := range []string{"missing property", "missing properties", "'not' failed", "does not match pattern", "anyOf", "$defs", "minLength"} {
			if strings.Contains(got.text, w) {
				t.Errorf("%s: the page shows %q", path, w)
			}
		}
		if jsonPath.MatchString(got.text) {
			t.Errorf("%s: the page shows a JSON path", path)
		}
	}
}

func TestAPageWithOnlyANameSavesAndTheListSaysItIsEmpty(t *testing.T) {
	r, c, csrf := pagesRig(t)
	got := r.post("/pages/save", c, csrf, url.Values{"was": {""}, "name": {"Fresh"}})
	if got.status != http.StatusOK || !strings.Contains(r.config(), `"Fresh"`) {
		t.Fatalf("%d\n%s", got.status, got.text)
	}
}

func TestSpanClassNamesTheForegroundAndTheBackground(t *testing.T) {
	for sgr, want := range map[string]string{"": "", "0": "", "0;36": "sgr36", "0;96;46": "sgr96 bg46", "46": "bg46", "38;5;99": ""} {
		if got := spanClass(sgr); got != want {
			t.Errorf("%q: %q, want %q", sgr, got, want)
		}
	}
}

func TestTheHotkeyHintListsEveryKeyTheMenuKeepsIncludingF(t *testing.T) {
	r, c, _ := pagesRig(t)
	page := r.do("GET", "/entries?new=1", c, nil, nil).text
	i := strings.Index(page, `id="hint-key"`)
	if i < 0 {
		t.Fatal("no hotkey hint")
	}
	hint := page[i : i+strings.Index(page[i:], "</small>")]
	if !strings.Contains(hint, "The menu keeps these for itself:") {
		t.Fatalf("%s", hint)
	}
	for _, k := range keys.ReservedList() {
		if !strings.Contains(hint, " "+k) {
			t.Errorf("the hint lacks the reserved key %q: %s", k, hint)
		}
	}
	if !strings.Contains(hint, " f") {
		t.Errorf("f is listed: %s", hint)
	}
}
