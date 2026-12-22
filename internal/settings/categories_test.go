package settings

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const categorySeed = `{"pages":[{"name":"Lab","groups":["A"]}],"entries":[{"name":"Dash","kind":"url","url":"https://a.example","context":"prod"}],
"overrides":[{"name":"Grafana","rename":"Graphs"}]}`

func categoryRig(t *testing.T) (*rig, *http.Cookie, string) {
	t.Helper()
	r := newRig(t, entry.Entry{Name: "Grafana", Key: "Grafana", Kind: entry.KindForward, Source: entry.SourceCatalog})
	r.seed(categorySeed)
	c, csrf := r.signedIn()
	return r, c, csrf
}

var allCategories = []string{"/", "/pages", "/entries", "/discovered", "/appearance", "/discovery"}

func TestEveryCategoryRouteRendersWithTheListOnTheLeft(t *testing.T) {
	r, c, _ := categoryRig(t)
	for _, path := range allCategories {
		got := r.do("GET", path, c, nil, nil)
		if got.status != http.StatusOK {
			t.Errorf("%s: %d", path, got.status)
			continue
		}
		for _, want := range []string{`<nav id="nav"`, `href="/pages"`, `href="/entries"`, `href="/discovered"`, `href="/appearance"`, `href="/discovery"`, `id="content"`} {
			if !strings.Contains(got.text, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
	}
	if page := r.do("GET", "/discovery", c, nil, nil).text; !strings.Contains(page, `aria-current="page">Discovery`) || !strings.Contains(page, `name="catalog"`) {
		t.Fatalf("the current category is marked and shows the catalog switch:\n%s", page)
	}
	if page := r.do("GET", "/appearance", c, nil, nil).text; !strings.Contains(page, `name="bannerMode"`) || !strings.Contains(page, `name="mouse"`) || strings.Contains(page, `name="catalog"`) {
		t.Fatalf("appearance holds the banner, the color and the mouse:\n%s", page)
	}
}

func TestEveryFormHasOneBarWithSaveChangesAndDiscardChangesAsItsLastChildAndAutoFormsHaveNone(t *testing.T) {
	r, c, _ := categoryRig(t)
	paths := append([]string{"/pages?item=Lab", "/pages?new=1", "/entries?item=Dash", "/entries?new=1", "/discovered?item=Grafana"}, allCategories...)
	for _, path := range paths {
		page := r.do("GET", path, c, nil, nil).text
		forms := strings.Count(page, `<form class="edit"`) + strings.Count(page, `<form id="editform" class="edit"`)
		if forms == 0 && !strings.Contains(page, `<form class="edit auto"`) {
			t.Errorf("%s has no form", path)
		}
		checkBars(t, path, page, forms)
	}
}

// checkBars checks that a page has one bar for each of its Save forms, each ending its form and holding both buttons.
func checkBars(t *testing.T, path, page string, forms int) {
	t.Helper()
	inside := len(regexp.MustCompile(`(?s)<div class="bar">.*?</div>\n</form>`).FindAllString(page, -1))
	linked := strings.Count(page, `<button type="submit" class="primary" form="editform">`)
	if inside+linked != forms {
		t.Errorf("%s: %d forms but %d bars that end their form", path, forms, inside+linked)
	}
	bars := regexp.MustCompile(`(?s)<div class="bar">(.*?)</div>`).FindAllStringSubmatch(page, -1)
	if len(bars) != forms {
		t.Errorf("%s: %d forms, %d bars", path, forms, len(bars))
	}
	for _, b := range bars {
		if !strings.Contains(b[1], ">Save changes</button>") || !strings.Contains(b[1], ">Discard changes</button>") {
			t.Errorf("%s: the bar lacks Save changes and Discard changes: %s", path, b[1])
		}
	}
}

func TestAListSelectsAnItemAndShowsItsForm(t *testing.T) {
	r, c, _ := categoryRig(t)
	page := r.do("GET", "/entries?item=Dash", c, nil, nil).text
	if !strings.Contains(page, `href="/entries?item=Dash"`) || !strings.Contains(page, `value="https://a.example"`) || !strings.Contains(page, `name="was" value="Dash"`) {
		t.Fatalf("%s", page)
	}
	first := r.do("GET", "/entries", c, nil, nil).text
	if !strings.Contains(first, `value="https://a.example"`) {
		t.Fatal("with no item the first is shown")
	}
	fresh := r.do("GET", "/entries?new=1", c, nil, nil).text
	if strings.Contains(fresh, `value="https://a.example"`) || !strings.Contains(fresh, `name="was" value=""`) {
		t.Fatalf("?new=1 shows a blank form:\n%s", fresh)
	}
	over := r.do("GET", "/discovered?item=Grafana", c, nil, nil).text
	if !strings.Contains(over, `value="Graphs"`) || !strings.Contains(over, "Remove override") || !strings.Contains(over, "edited") {
		t.Fatalf("the override of the selected discovered entry:\n%s", over)
	}
}

func TestDiscardChangesRestoresTheFormInPlaceAndNavigatesNowhere(t *testing.T) {
	r, c, _ := categoryRig(t)
	page := r.do("GET", "/entries?item=Dash", c, nil, nil).text
	if !strings.Contains(page, `<button type="button" data-discard-form>Discard changes</button>`) || strings.Contains(page, ">Cancel<") {
		t.Fatalf("Discard changes is a button that restores the form, with no Cancel link:\n%s", page)
	}
}

func TestEveryCategoryRouteAndNewPathIsBehindTheGuard(t *testing.T) {
	r := newRig(t)
	for _, path := range append(allCategories, "/entries?item=x", "/pages?new=1") {
		for name, cookie := range map[string]*http.Cookie{"no cookie": nil, "wrong cookie": {Name: r.s.cookie, Value: "guessed"}} {
			if got := r.do("GET", path, cookie, nil, nil); got.status != http.StatusForbidden {
				t.Errorf("%s with %s: %d", path, name, got.status)
			}
		}
	}
	c, _ := r.signedIn()
	for _, path := range allCategories {
		req, _ := http.NewRequest("GET", r.base+path, nil)
		req.Host = "evil.example"
		req.AddCookie(c)
		if got := r.send(req); got.status != http.StatusForbidden {
			t.Errorf("%s with another Host: %d", path, got.status)
		}
	}
}

func TestASaveAnswersWithTheSavedItemsAddressAndTheFormStillHasSaveAndCancel(t *testing.T) {
	r, c, csrf := categoryRig(t)
	got := r.post("/entries/save", c, csrf, url.Values{"was": {"Dash"}, "name": {"Renamed"}, "url": {"https://b.example"}})
	if got.status != http.StatusOK || got.header.Get("HX-Push-Url") != r.s.prefix+"/entries?item=Renamed" {
		t.Fatalf("%d %q", got.status, got.header.Get("HX-Push-Url"))
	}
	if !strings.Contains(got.text, ">Save changes</button>") || !strings.Contains(got.text, ">Discard changes</button>") || !strings.Contains(got.text, `value="https://b.example"`) {
		t.Fatalf("%s", got.text)
	}
	del := r.post("/entries/delete", c, csrf, url.Values{"was": {"Renamed"}})
	if del.header.Get("HX-Push-Url") != r.s.prefix+"/entries" || strings.Contains(r.config(), "Renamed") {
		t.Fatalf("%q %s", del.header.Get("HX-Push-Url"), r.config())
	}
}

func TestAFailedSaveKeepsTheTypedValuesTheErrorBesideTheFieldAndTheBar(t *testing.T) {
	r, c, csrf := categoryRig(t)
	got := r.post("/entries/save", c, csrf, url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"url"}, "url": {"javascript:alert(1)"}})
	if got.status != http.StatusUnprocessableEntity || got.header.Get("HX-Push-Url") != "" {
		t.Fatalf("%d", got.status)
	}
	for _, want := range []string{`value="javascript:alert(1)"`, `class="err"`, `name="was" value="Dash"`, ">Save changes</button>", ">Discard changes</button>"} {
		if !strings.Contains(got.text, want) {
			t.Errorf("lacks %s", want)
		}
	}
}

func TestACategoryFormPostsOnlyItsOwnFieldsAndTheOthersStay(t *testing.T) {
	r, c, csrf := categoryRig(t)
	r.seed(`{"banner":"off","bannerColor":"red","mouse":false,"settings":{"catalog":true}}`)
	if got := r.post("/settings", c, csrf, url.Values{"cat": {"discovery"}, "catalog": {"off"}}); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	text := r.config()
	for _, want := range []string{`"banner": "off"`, `"bannerColor": "red"`, `"mouse": false`, `"catalog": false`} {
		if !strings.Contains(text, want) {
			t.Errorf("%s was lost:\n%s", want, text)
		}
	}
	if got := r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "mouse": {"off", "on"}}); got.status != http.StatusOK || !strings.Contains(r.config(), `"mouse": true`) {
		t.Fatalf("a checked box follows its hidden off:\n%s", r.config())
	}
}

func TestTheStaticScriptsGuardUnsavedEditsWithoutInlineCode(t *testing.T) {
	r, c, _ := categoryRig(t)
	js := r.do("GET", "/static/deck.js", c, nil, nil).text
	for _, want := range []string{"htmx:confirm", "data-discard", "showModal", "Discard changes"} {
		if !strings.Contains(js, want) {
			t.Errorf("deck.js lacks %s", want)
		}
	}
	if !leavePromptIsInThePage(js) {
		t.Error("the leave prompt is in the page: no beforeunload, and the one native question is a delete's own")
	}
	page := r.do("GET", "/entries", c, nil, nil).text
	if regexp.MustCompile(`(?i)<script(?: [^>]*)?>[^<]`).MatchString(page) || strings.Contains(page, " onclick=") {
		t.Fatal("no inline script")
	}
	css := r.do("GET", "/static/deck.css", c, nil, nil).text
	if !strings.Contains(css, "prefers-color-scheme:dark") || !strings.Contains(css, "position:sticky") || !strings.Contains(css, "system-ui") {
		t.Fatal("the stylesheet has the dark theme, the sticky bar and the system font")
	}
}

func leavePromptIsInThePage(js string) bool {
	return !strings.Contains(js, "beforeunload") && strings.Count(js, "globalThis.confirm(") == 1 && strings.Contains(js, "question && !globalThis.confirm(question)")
}

func TestApplyCheckLinksTakesOwnAllOrOffAndRefusesTheRest(t *testing.T) {
	for _, mode := range []string{"own", "all", "off"} {
		f := &config.File{}
		if err := applyCheckLinks(url.Values{"checkLinks": {mode}}, f); err != nil || f.Settings.CheckLinks != mode {
			t.Errorf("%s: %v, saved %q", mode, err, f.Settings.CheckLinks)
		}
	}
	for _, bad := range []string{"", "everything", "ALL"} {
		f := &config.File{}
		f.Settings.CheckLinks = "off"
		if err := applyCheckLinks(url.Values{"checkLinks": {bad}}, f); err == nil || f.Settings.CheckLinks != "off" {
			t.Errorf("%q is refused and the setting stays: %v, %q", bad, err, f.Settings.CheckLinks)
		}
	}
	f := &config.File{}
	f.Settings.CheckLinks = "all"
	if err := applyCheckLinks(url.Values{}, f); err != nil || f.Settings.CheckLinks != "all" {
		t.Errorf("a form without the field leaves it alone: %v, %q", err, f.Settings.CheckLinks)
	}
}
