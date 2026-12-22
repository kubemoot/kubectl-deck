package settings

import (
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func staticFile(t *testing.T, r *rig, c *http.Cookie, name string) string {
	t.Helper()
	got := r.do("GET", "/static/"+name, c, nil, nil)
	if got.status != http.StatusOK {
		t.Fatalf("%s: %d", name, got.status)
	}
	return got.text
}

func TestThePageHasItsLandmarksSkipLinkAndOneLiveRegionOutsideTheContent(t *testing.T) {
	r, c, _ := categoryRig(t)
	page := r.do("GET", "/entries", c, nil, nil).text
	for _, want := range []string{
		`<meta name="color-scheme" content="light dark">`, `<a class="skip" href="#content">Skip to content</a>`, `<header id="masthead">`,
		`<nav id="nav" aria-label="Settings">`, `<main id="content">`, `<h2 id="page-title" tabindex="-1">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	live := strings.Index(page, `id="live"`)
	if live < strings.Index(page, "</main>") || strings.Count(page, "<output ") != 1 || !strings.Contains(page, `aria-live="polite"`) {
		t.Error("one polite status region, after the content so a swap never replaces it")
	}
	if strings.Index(page, `class="skip"`) > strings.Index(page, `<header`) {
		t.Error("the skip link comes first")
	}
}

func TestGroupsOfControlsAreFieldsetsWithLegends(t *testing.T) {
	r, c, _ := categoryRig(t)
	for path, legends := range map[string][]string{
		"/appearance":        {"<legend>Banner ", "<legend>Text UI</legend>"},
		"/discovery":         {"<legend>Discovery</legend>"},
		"/entries?new=1":     {"<legend>Credential "},
		"/entries?item=Dash": {"<legend>Credential ", ` required`},
		"/discovered":        {},
	} {
		page := r.do("GET", path, c, nil, nil).text
		for _, want := range legends {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
	}
}

func TestAFieldErrorIsTiedToItsFieldAndSummarized(t *testing.T) {
	r, c, csrf := categoryRig(t)
	got := r.post("/entries/save", c, csrf, url.Values{"name": {"Bad"}, "kind": {"url"}, "url": {"javascript:alert(1)"}})
	if got.status != http.StatusUnprocessableEntity {
		t.Fatalf("%d", got.status)
	}
	for _, want := range []string{
		`id="err-url"`, `aria-invalid="true" aria-describedby="err-url"`, `id="f-url"`,
		`id="error-summary" class="err-summary" role="alert" tabindex="-1"`, `<a href="#f-url">URL: `,
	} {
		if !strings.Contains(got.text, want) {
			t.Errorf("the refused form lacks %s:\n%s", want, got.text)
		}
	}
	if strings.Contains(got.text, `id="f-name" aria-invalid`) {
		t.Error("a field with no error is not marked invalid")
	}
	if clean := r.do("GET", "/entries?new=1", c, nil, nil).text; strings.Contains(clean, "aria-invalid") || strings.Contains(clean, "error-summary") {
		t.Error("a fresh form has no error markup")
	}
}

func TestTheScriptMovesFocusUpdatesTheTitleAndAnnouncesWithoutInlineScript(t *testing.T) {
	r, c, _ := categoryRig(t)
	js := staticFile(t, r, c, "deck.js")
	for _, want := range []string{"getElementById(\"page-title\")", "document.title", "heading.focus()", "summary.focus()", "getElementById(\"live\")", "htmx:afterRequest"} {
		if !strings.Contains(js, want) {
			t.Errorf("deck.js lacks %s", want)
		}
	}
	if page := r.do("GET", "/entries", c, nil, nil).text; strings.Contains(page, "<script>") || strings.Contains(page, "onclick") {
		t.Error("no inline script")
	}
}

func TestAnEditStaysDirtyUnlessTheServerAcceptedIt(t *testing.T) {
	r, c, _ := categoryRig(t)
	js := staticFile(t, r, c, "deck.js")
	if strings.Contains(js, `addEventListener("submit"`) {
		t.Error("dirty is not cleared before the answer is known")
	}
	if !strings.Contains(js, "if (e.detail.successful) { dirty = null; }") {
		t.Error("dirty is cleared only by a successful answer")
	}
}

// luminance and contrast follow WCAG 2.
func luminance(hex string) float64 {
	n, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	ch := func(v uint64) float64 {
		f := float64(v) / 255
		if f <= 0.03928 {
			return f / 12.92
		}
		return math.Pow((f+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(n>>16&0xff) + 0.7152*ch(n>>8&0xff) + 0.0722*ch(n&0xff)
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

// colorVar reads --name from the block of the stylesheet, as #rrggbb.
func colorVar(t *testing.T, block, name string) string {
	t.Helper()
	m := regexp.MustCompile(`--` + name + `:#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})\b`).FindStringSubmatch(block)
	if m == nil {
		t.Fatalf("no --%s in %s", name, block)
	}
	if len(m[1]) == 3 {
		return "#" + string([]byte{m[1][0], m[1][0], m[1][1], m[1][1], m[1][2], m[1][2]})
	}
	return "#" + m[1]
}

func wantContrast(t *testing.T, what, fg, bg string, floor float64) {
	t.Helper()
	if got := contrast(fg, bg); got < floor {
		t.Errorf("%s: %.2f:1, want %.1f:1", what, got, floor)
	}
}

func TestTheStylesheetMeetsTheContrastRules(t *testing.T) {
	r, c, _ := categoryRig(t)
	css := staticFile(t, r, c, "deck.css")
	dark := strings.Index(css, "prefers-color-scheme:dark")
	light, darkBlock := css[:dark], css[dark:dark+400]
	for name, block := range map[string]string{"light": light, "dark": darkBlock} {
		border := colorVar(t, block, "field-border")
		wantContrast(t, name+": input border on the panel", border, colorVar(t, block, "panel"), 3)
		wantContrast(t, name+": input border on the page", border, colorVar(t, block, "bg"), 3)
	}
	accent := colorVar(t, light, "accent")
	wantContrast(t, "accent text on the page", accent, colorVar(t, light, "bg"), 4.5)
	wantContrast(t, "accent text on the panel", accent, colorVar(t, light, "panel"), 4.5)
	wantContrast(t, "button text", colorVar(t, light, "accent-text"), accent, 4.5)
	black := regexp.MustCompile(`\.sgr30\{color:(#[0-9a-fA-F]{6})\}`).FindStringSubmatch(css)
	if black == nil {
		t.Fatal("no .sgr30 rule")
	}
	wantContrast(t, "the banner preview's black on its dark background", black[1], "#10181c", 4.5)
}

func TestTheStylesheetReflowsAndKeepsFocusVisible(t *testing.T) {
	r, c, _ := categoryRig(t)
	css := staticFile(t, r, c, "deck.css")
	for _, want := range []string{"scroll-padding-bottom:4rem", "overflow-wrap:break-word", "@media (max-width:760px)", "#content{grid-template-columns:minmax(0,1fr)}"} {
		if !strings.Contains(css, want) {
			t.Errorf("deck.css lacks %s", want)
		}
	}
}

func TestTheJSONEditorColorsMeetTheContrastRulesInBothThemes(t *testing.T) {
	r, c, _ := categoryRig(t)
	css := staticFile(t, r, c, "deck.css")
	dark := strings.Index(css, "prefers-color-scheme:dark")
	page := map[string]string{"light": css[:dark], "dark": css[dark : dark+400]}
	editor := strings.Index(css, ".jsoned{--tk-key")
	tokens := map[string]string{"light": css[editor : editor+260], "dark": css[strings.Index(css[editor:], "@media (prefers-color-scheme:dark){.jsoned")+editor:][:220]}
	for name := range page {
		bg := colorVar(t, page[name], "bg")
		for _, tk := range []string{"tk-key", "tk-str", "tk-num", "tk-lit", "tk-punct"} {
			wantContrast(t, name+": "+tk+" on the editor", colorVar(t, tokens[name], tk), bg, 4.5)
		}
		wantContrast(t, name+": the line numbers", colorVar(t, page[name], "muted"), bg, 4.5)
		wantContrast(t, name+": a line with a problem", colorVar(t, page[name], "err"), bg, 4.5)
	}
}

func TestTheInfoIconMeetsNonTextContrastInBothThemesAndWhenOpen(t *testing.T) {
	r, c, _ := categoryRig(t)
	css := staticFile(t, r, c, "deck.css")
	dark := strings.Index(css, "prefers-color-scheme:dark")
	page := map[string]string{"light": css[:dark], "dark": css[dark : dark+400]}
	for name, block := range page {
		for _, bg := range []string{"panel", "bg"} {
			wantContrast(t, name+": the icon on the "+bg, colorVar(t, block, "muted"), colorVar(t, block, bg), 3)
			wantContrast(t, name+": the icon when open or hovered, on the "+bg, colorVar(t, block, "accent"), colorVar(t, block, bg), 3)
		}
	}
	for _, want := range []string{".info:hover,.info[aria-expanded=\"true\"]{color:var(--accent)}", ".info svg{display:block;width:1em;height:1em}", "border:0"} {
		if !strings.Contains(css, want) {
			t.Errorf("deck.css lacks %s", want)
		}
	}
}
