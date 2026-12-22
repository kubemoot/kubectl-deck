package settings

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestTheBannerLinkIsSavedValidatedAndNeverTouchesTheVersion(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	good := url.Values{"cat": {"appearance"}, "bannerMode": {"default"}, "bannerLink": {"example.org/docs"}}
	if got := r.post("/settings", c, csrf, good); got.status != http.StatusOK || !strings.Contains(r.config(), `"bannerLink": "https://example.org/docs"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	for _, bad := range []string{"https://user:pw@example.org/", "javascript:alert(1)", "ftp://example.org/"} {
		before := r.config()
		got := r.post("/settings", c, csrf, url.Values{"cat": {"appearance"}, "bannerMode": {"default"}, "bannerLink": {bad}})
		if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.text, `id="err-bannerLink"`) || r.config() != before {
			t.Errorf("%q: %d %s", bad, got.status, got.text)
		}
	}
	if page := r.do("GET", "/appearance", c, nil, nil).text; !strings.Contains(page, `name="bannerLink"`) || !strings.Contains(page, "releases page") {
		t.Fatalf("the form has the link and says the version is separate:\n%s", page)
	}
}

func TestEachPageSaysInItsInfoTextWhichKindOfSaveItUses(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	want := map[string]string{
		"/discovery":  "Changes here apply at once",
		"/appearance": "press Save changes to apply",
		"/json":       "Save to apply",
		"/entries":    "apply at once",
	}
	for path, text := range want {
		if page := r.do("GET", path, c, nil, nil).text; !strings.Contains(page, text) {
			t.Errorf("%s lacks %q", path, text)
		}
	}
}

func TestStandAloneTogglesAreFormsThatSaveOnChangeAndHaveNoSaveButton(t *testing.T) {
	r := newRig(t)
	c, _ := r.signedIn()
	for path, id := range map[string]string{"/appearance": `id="mouse"`, "/discovery": `id="catalog"`} {
		page := r.do("GET", path, c, nil, nil).text
		if !strings.Contains(page, `class="edit auto"`) || !strings.Contains(page, `hx-trigger="change"`) || !strings.Contains(page, id) {
			t.Errorf("%s: no auto form with %s", path, id)
		}
	}
	if page := r.do("GET", "/discovery", c, nil, nil).text; strings.Contains(page, `class="bar"`) {
		t.Error("Discovery has no Save bar")
	}
}

func TestAPristineAppearancePageShowsNoError(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/banner/preview", c, csrf, url.Values{"art": {""}})
	if got.status != http.StatusOK || strings.Contains(got.text, "err") || strings.TrimSpace(got.text) != "" {
		t.Fatalf("an empty preview is empty, not red: %q", got.text)
	}
}

func TestACommandSaveKeepsTheTypedFormAndListsTheEntryAsWaiting(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, commandForm("Run", "echo\nhi"))
	for _, want := range []string{"Waiting for your answer in the terminal", `name="name"`, `value="Run"`, "echo", "waiting for the terminal"} {
		if !strings.Contains(got.text, want) {
			t.Errorf("lacks %q", want)
		}
	}
	p := nextPending(t, r)
	if err := p.Resolve(false); err != nil {
		t.Fatal(err)
	}
	page := r.do("GET", "/entries", c, nil, nil).text
	if strings.Contains(page, "pending-note") || strings.Contains(page, `class="waiting"`) || strings.Contains(page, "Saved") {
		t.Fatalf("a refused change leaves no waiting notice and no row, and never says Saved:\n%s", page)
	}
	if v := r.s.pendingViews(); len(v) != 1 || v[0].Outcome != "Refused in the terminal; nothing was saved" {
		t.Fatalf("the refusal is told as one: %+v", v)
	}
}

func TestTheEventStreamCarriesEachStateOfAWaitingChange(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, commandForm("Run", "echo"))
	p := nextPending(t, r)
	wake, stop := r.s.watch()
	defer stop()
	if err := p.Resolve(true); err != nil {
		t.Fatal(err)
	}
	select {
	case <-wake:
	default:
		t.Fatal("the answer wakes the open pages")
	}
	rec := httptest.NewRecorder()
	if err := r.s.writePending(rec, http.NewResponseController(rec)); err != nil {
		t.Fatal(err)
	}
	body := rec.Body.String()
	if !strings.HasPrefix(body, "event: pending\ndata: ") || !strings.Contains(body, `"waiting":false`) || !strings.Contains(body, "allowed in the terminal and saved") || !strings.Contains(body, `"outcome":"Allowed in the terminal and saved"`) {
		t.Fatalf("%s", body)
	}
}

func TestTheEntriesListFollowsTheMenuOrderThatMoveWrites(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Zed","kind":"url","url":"https://z.example","group":"B"},{"name":"Amy","kind":"url","url":"https://a.example","group":"A"}],"groups":[{"name":"A"},{"name":"B"}]}`)
	c, _ := r.signedIn()
	page := r.do("GET", "/entries", c, nil, nil).text
	if strings.Index(page, "<span>Amy</span>") > strings.Index(page, "<span>Zed</span>") {
		t.Fatalf("group A lists first, as the menu does:\n%s", page)
	}
}

func TestAnOverrideFormNoLongerHasAHiddenBoxAndSavingItKeepsTheHiding(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	for _, path := range []string{"/entries?item=x", "/discovered"} {
		if page := r.do("GET", path, c, nil, nil).text; strings.Contains(page, `name="hide" value="on"`) {
			t.Errorf("%s still has the Hidden checkbox", path)
		}
	}
	r.seed(`{"overrides":[{"name":"Grafana","hide":true}]}`)
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {"Graphs"}})
	if !strings.Contains(r.config(), `"hide": true`) {
		t.Fatalf("saving the override form does not unhide:\n%s", r.config())
	}
}

func TestTheTerminalsAnswerIsToldAsItsOutcomeAndARefusalNeverSaysSaved(t *testing.T) {
	cases := map[string]string{
		"allowed in the terminal and saved":         "Allowed in the terminal and saved",
		"declined in the terminal":                  "Refused in the terminal; nothing was saved",
		"not saved: the settings changed since":     "Allowed in the terminal, but not saved: the settings changed since",
		"not asked: too many requests are waiting":  "Not asked: too many requests are waiting; nothing was saved",
		"waiting for you to answer in the terminal": "",
	}
	for state, want := range cases {
		if got := outcomeOf(state); got != want {
			t.Errorf("%q: %q, want %q", state, got, want)
		}
	}
	if strings.Contains(outcomeOf("declined in the terminal"), "saved.") || strings.HasPrefix(outcomeOf("declined in the terminal"), "Saved") {
		t.Error("a refusal never says Saved")
	}
}

func TestMessagesAreCapitalizedOnceAndTheWaitingNoticeIsOnlyForWaitingChanges(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, commandForm("Run", "echo"))
	if page := r.do("GET", "/entries", c, nil, nil).text; !strings.Contains(page, `id="pending-note"`) || !strings.Contains(page, `data-name="Run"`) {
		t.Fatalf("the notice shows while it waits:\n%s", page)
	}
	if err := nextPending(t, r).Resolve(true); err != nil {
		t.Fatal(err)
	}
	if page := r.do("GET", "/entries", c, nil, nil).text; strings.Contains(page, "pending-note") || strings.Contains(page, "Waiting for the terminal") {
		t.Fatalf("answered: no notice on any page:\n%s", page)
	}
}

func TestCapitalizeAndLabelOfSpellMessagesAndFieldsInWords(t *testing.T) {
	for in, want := range map[string]string{"settings saved": "Settings saved", "": "", "Saved": "Saved"} {
		if got := capitalize(in); got != want {
			t.Errorf("capitalize(%q) = %q", in, got)
		}
	}
	for key, want := range map[string]string{"localPort": "Local port", "namespace": "Namespace", "entries": "Entries", "url": "URL", "remotePort": "Remote port"} {
		if got := labelOf(key); got != want {
			t.Errorf("labelOf(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestPagesAndGroupsPutTheAtOnceCardAboveTheBarWithItsNote(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Dash","kind":"url","url":"https://a.example","group":"G"}],"groups":[{"name":"G"}],"pages":[{"name":"P","groups":["G"]}]}`)
	c, _ := r.signedIn()
	for path, ids := range map[string][]string{"/pages?item=P": {`id="pg-rows"`, `id="pg-add"`}, "/groups?item=G": {`id="ge-rows"`, `id="ge-add"`, `<label for="gadd-find">`}} {
		page := r.do("GET", path, c, nil, nil).text
		card, bar := strings.Index(page, `<section class="card"`), strings.Index(page, `form="editform">Save changes`)
		if card < 0 || bar < card || strings.Count(page, "Changes here apply at once") != 1 || strings.Index(page, "Changes here apply at once") < card {
			t.Errorf("%s: the card with its note comes before the bar (%d, %d)", path, card, bar)
		}
		for _, id := range ids {
			if !strings.Contains(page, id) {
				t.Errorf("%s lacks %s", path, id)
			}
		}
	}
}

func TestThePageHasOneLiveRegionAndNoHelpAboutAQuitButton(t *testing.T) {
	r, c, _ := categoryRig(t)
	for _, path := range []string{"/", "/pages?item=Lab", "/entries?item=Dash", "/appearance", "/json"} {
		page := r.do("GET", path, c, nil, nil).text
		if n := strings.Count(page, "aria-live="); n != 1 || !strings.Contains(page, `<output id="live" class="sr-only" aria-live="polite"`) {
			t.Errorf("%s: want the one region (an output element with its aria-live), got %d marks", path, n)
		}
		if strings.Contains(page, "Quit settings") || strings.Contains(page, "Quit button") || strings.Contains(page, "press Quit") {
			t.Errorf("%s mentions a Quit button", path)
		}
	}
}
