package settings

import (
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestTheFormsSaveAndShowTags(t *testing.T) {
	r := newRig(t, entry.Entry{Name: "Found", Kind: entry.KindURL, URL: "https://found.example"})
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, url.Values{"name": {"Mine"}, "kind": {"url"}, "url": {"https://a.example"}, "tags": {"ai, lab"}})
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Found"}, "rename": {""}, "tags": {"edge"}})
	saved := r.config()
	for _, tag := range []string{`"ai"`, `"lab"`, `"edge"`} {
		if !strings.Contains(saved, tag) {
			t.Fatalf("%s is missing: %s", tag, saved)
		}
	}
	got := r.do("GET", "/entries?item=Mine", c, nil, nil)
	if !strings.Contains(got.text, `value="ai, lab"`) {
		t.Fatalf("the form shows the tags: %s", got.text)
	}
}

func TestABadTagIsReportedBesideItsField(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, url.Values{"name": {"Mine"}, "kind": {"url"}, "url": {"https://a.example"}, "tags": {"No_Good"}})
	if !strings.Contains(got.text, "err-tags") {
		t.Fatalf("%d %s", got.status, got.text)
	}
}
