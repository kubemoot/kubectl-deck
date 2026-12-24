package settings

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestSharedValuesAreShownAndThePersonCanUnhide(t *testing.T) {
	r := newRig(t, entry.Entry{Name: "Found", Kind: entry.KindURL, URL: "https://found.example", Source: entry.SourceService})
	team := filepath.Join(filepath.Dir(r.store.Path), "team.json")
	if err := os.WriteFile(team, []byte(`{"overrides":[{"name":"Found","hide":true,"group":"Theirs"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r.seed(`{"shared":["team.json"]}`)
	c, csrf := r.signedIn()
	page := r.do("GET", "/discovered?item=Found", c, nil, nil).text
	for _, want := range []string{"Shared files set these", "Theirs", "from team.json", `aria-label="Unhide Found"`} {
		if !strings.Contains(page, want) {
			t.Fatalf("%q is missing:\n%s", want, page)
		}
	}
	r.post("/discovered/hide", c, csrf, url.Values{"was": {"Found"}})
	saved := r.config()
	if !strings.Contains(saved, `"hide": false`) || strings.Contains(saved, "Theirs") {
		t.Fatalf("only the person's own change is written:\n%s", saved)
	}
	if !strings.Contains(r.do("GET", "/discovered", c, nil, nil).text, `aria-label="Hide Found"`) {
		t.Error("shown again")
	}
}
