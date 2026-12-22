package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestSavingTheTextUISettingsWritesThemAtomicallyWithAPrivateMode(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/settings", c, csrf, url.Values{"bannerMode": {"off"}, "bannerColor": {"red"}, "mouse": {"off"}})
	if got.status != http.StatusOK || !strings.Contains(got.text, "Settings saved") {
		t.Fatalf("%d %s", got.status, got.text)
	}
	text := r.config()
	for _, want := range []string{`"banner": "off"`, `"bannerColor": "red"`, `"mouse": false`} {
		if !strings.Contains(text, want) {
			t.Errorf("the file lacks %s:\n%s", want, text)
		}
	}
	assertPrivate(t, r.store.Path)
	select {
	case <-r.s.Saved():
	default:
		t.Fatal("a save signals the text UI to reload")
	}
}

func TestAnInvalidValueShowsBesideTheFieldAndLeavesTheFileUnchanged(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	r.seed(`{"banner":"off"}`)
	before := r.config()
	got := r.post("/settings", c, csrf, url.Values{"bannerMode": {"default"}, "bannerColor": {"!!"}})
	if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.text, "nothing was saved") || !strings.Contains(got.text, `class="err"`) {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if r.config() != before {
		t.Fatalf("the file changed:\n%s", r.config())
	}
}

func TestTheSameValidationRefusesAnEntryThatConfigValidateRefuses(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, url.Values{"was": {""}, "name": {"Bad"}, "kind": {"url"}, "url": {"javascript:alert(1)"}})
	if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.text, "nothing was saved") {
		t.Fatalf("%d", got.status)
	}
	if r.config() != "" {
		t.Fatalf("%s", r.config())
	}
}

func TestEntriesAreAddedEditedAndDeletedWithAHotkey(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	add := url.Values{"was": {""}, "name": {"Wiki"}, "kind": {"url"}, "url": {"https://wiki.example"}, "key": {"w"}, "group": {"Docs"}}
	if got := r.post("/entries/save", c, csrf, add); got.status != http.StatusOK || !strings.Contains(got.text, "Wiki") {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if text := r.config(); !strings.Contains(text, `"key": "w"`) || !strings.Contains(text, "wiki.example") {
		t.Fatalf("%s", text)
	}
	edit := url.Values{"was": {"Wiki"}, "name": {"Wiki"}, "kind": {"url"}, "url": {"https://wiki2.example"}, "key": {"w"}}
	if got := r.post("/entries/save", c, csrf, edit); got.status != http.StatusOK {
		t.Fatalf("%d", got.status)
	}
	if text := r.config(); strings.Count(text, `"name": "Wiki"`) != 1 || !strings.Contains(text, "wiki2.example") {
		t.Fatalf("an edit replaces the entry:\n%s", text)
	}
}

func TestAHotkeyMustBeUniqueAndNotABuiltInKey(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	add := url.Values{"was": {""}, "name": {"Wiki"}, "kind": {"url"}, "url": {"https://wiki.example"}, "key": {"w"}}
	r.post("/entries/save", c, csrf, add)
	dup := url.Values{"was": {""}, "name": {"Other"}, "kind": {"url"}, "url": {"https://o.example"}, "key": {"w"}}
	if got := r.post("/entries/save", c, csrf, dup); got.status != http.StatusUnprocessableEntity {
		t.Fatalf("a hotkey must be unique: %d", got.status)
	}
	builtin := url.Values{"was": {""}, "name": {"Other"}, "kind": {"url"}, "url": {"https://o.example"}, "key": {"q"}}
	if got := r.post("/entries/save", c, csrf, builtin); got.status != http.StatusUnprocessableEntity {
		t.Fatalf("a hotkey may not be a built-in key: %d", got.status)
	}
	for _, key := range []string{"s", "/", "ab", "-"} {
		bad := url.Values{"was": {""}, "name": {"Other"}, "kind": {"url"}, "url": {"https://o.example"}, "key": {key}}
		if got := r.post("/entries/save", c, csrf, bad); got.status != http.StatusUnprocessableEntity {
			t.Errorf("the key %q: %d", key, got.status)
		}
	}
	if got := r.post("/entries/delete", c, csrf, url.Values{"was": {"Wiki"}}); got.status != http.StatusOK || strings.Contains(r.config(), "Wiki") {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestPagesAreAddedAndDeleted(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	if got := r.post("/pages/save", c, csrf, url.Values{"was": {""}, "name": {"Lab"}}); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	r.post("/pages/groups/add", c, csrf, url.Values{"page": {"Lab"}, "group": {newGroupValue}, "groupNew": {"B"}})
	if text := r.config(); !strings.Contains(text, `"name": "Lab"`) || !strings.Contains(text, `"B"`) {
		t.Fatalf("%s", text)
	}
	if got := r.post("/pages/delete", c, csrf, url.Values{"was": {"Lab"}}); got.status != http.StatusOK || strings.Contains(r.config(), "Lab") {
		t.Fatalf("%d", got.status)
	}
}

func TestADiscoveredEntryIsOverriddenFromTheListInOneClick(t *testing.T) {
	r := newRig(t, entry.Entry{Name: "Grafana", Key: "Grafana", Kind: entry.KindForward, Source: entry.SourceCatalog})
	c, csrf := r.signedIn()
	if page := r.do("GET", "/discovered", c, nil, nil).text; !strings.Contains(page, "Grafana") || !strings.Contains(page, "Override of Grafana") {
		t.Fatalf("the list shows it:\n%s", page)
	}
	if got := r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}}); got.status != http.StatusOK || !strings.Contains(r.config(), `"name": "Grafana"`) {
		t.Fatalf("%d %s", got.status, r.config())
	}
	edit := url.Values{"name": {"Grafana"}, "rename": {"Graphs"}, "key": {"z"}, "hide": {"on"}}
	if got := r.post("/overrides/save", c, csrf, edit); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if text := r.config(); !strings.Contains(text, `"rename": "Graphs"`) || !strings.Contains(text, `"key": "z"`) {
		t.Fatal(text)
	}
	if got := r.post("/overrides/delete", c, csrf, url.Values{"name": {"Grafana"}}); got.status != http.StatusOK || strings.Contains(r.config(), "Graphs") {
		t.Fatalf("%d", got.status)
	}
}

func TestPastedArtIsPreviewedSanitizedAndSavedBesideTheFile(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	art := "\x1b[36mhello\x1b[0m\n\x1b]52;c;ZXZpbA==\x07evil\x1b[2J"
	prev := r.do("POST", "/banner/preview", c, url.Values{"art": {art}}, map[string]string{"Origin": r.origin, "X-CSRF-Token": csrf})
	if !strings.Contains(prev.text, "hello") || !strings.Contains(prev.text, "sgr36") || strings.Contains(prev.text, "\x1b") || strings.Contains(prev.text, "ZXZpbA") {
		t.Fatalf("only color codes survive:\n%s", prev.text)
	}
	big := r.do("POST", "/banner/preview", c, url.Values{"art": {strings.Repeat("x\n", 9)}}, map[string]string{"Origin": r.origin, "X-CSRF-Token": csrf})
	if !strings.Contains(big.text, "err") {
		t.Fatalf("over the limit is an error:\n%s", big.text)
	}
	got := r.post("/settings", c, csrf, url.Values{"bannerMode": {"pasted"}, "art": {art}, "mouse": {"on"}, "catalog": {"on"}})
	if got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if !strings.Contains(r.config(), "banner.ans") {
		t.Fatalf("the setting names the saved file:\n%s", r.config())
	}
	assertPrivate(t, r.store.BannerFilePath())
	over := r.post("/settings", c, csrf, url.Values{"bannerMode": {"pasted"}, "art": {strings.Repeat("x\n", 9)}})
	if over.status != http.StatusUnprocessableEntity {
		t.Fatalf("oversize art is refused: %d", over.status)
	}
}

func TestTheServerStopsAfterTheIdleTimeWithNoRequestAndNotBefore(t *testing.T) {
	r := newRig(t)
	waitArmed(t, r.clock)
	c, _ := r.signedIn()
	r.clock.Advance(10 * time.Minute)
	waitArmed(t, r.clock)
	r.do("GET", "/", c, nil, nil)
	r.clock.Advance(10 * time.Minute)
	select {
	case <-r.s.Done():
		t.Fatal("a request in between postpones the stop")
	default:
	}
	waitArmed(t, r.clock)
	r.clock.Advance(DefaultIdle)
	<-r.s.Done()
	if _, err := r.s.EntryURL(); err == nil {
		t.Fatal("a stopped server mints no addresses")
	}
}

// waitArmed waits, by state, until the idle watcher has armed n timers.
func waitArmed(t *testing.T, c *fakeClock) {
	t.Helper()
	for c.Waiting() < 1 {
		time.Sleep(time.Millisecond) //nolint:forbidigo // polling a test fake, not flow control in the program
	}
}
