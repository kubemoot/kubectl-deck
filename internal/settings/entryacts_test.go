package settings

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const actsSeed = `{"entries":[
{"name":"One","kind":"url","url":"https://1.example","group":"Tools"},
{"name":"Other","kind":"url","url":"https://o.example","group":"Lab"},
{"name":"Two","kind":"url","url":"https://2.example","group":"Tools"},
{"name":"Three","kind":"url","url":"https://3.example","group":"Tools"}]}`

func actsRig(t *testing.T) (*rig, *http.Cookie, string) {
	t.Helper()
	r := newRig(t, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Source: entry.SourceCatalog, Group: "Observability"})
	r.seed(actsSeed)
	c, csrf := r.signedIn()
	return r, c, csrf
}

func TestEachEntryHasFourLabelledIconButtonsTheEndsOfItsGroupAreDisabledAndTheFormHasNoDelete(t *testing.T) {
	r, c, _ := actsRig(t)
	page := r.do("GET", "/entries?item=Three", c, nil, nil).text
	for _, name := range []string{"One", "Other", "Two", "Three"} {
		for _, verb := range []string{"Duplicate " + name, "Move " + name + " up", "Move " + name + " down", "Delete " + name} {
			if !strings.Contains(page, `aria-label="`+verb+`"`) {
				t.Errorf("no button labelled %q", verb)
			}
		}
	}
	checkDisabled(t, page)
	if !strings.Contains(page, `hx-confirm="Delete entry: Two?"`) {
		t.Error("delete asks first")
	}
	if strings.Contains(page, `class="danger"`) || strings.Contains(page, `>Delete</button>`) {
		t.Error("the entry form has no Delete button")
	}
}

func TestMovingAnEntryStaysInItsGroupSavesAtOnceAndKeepsFocus(t *testing.T) {
	r, c, csrf := actsRig(t)
	got := r.post("/entries/move", c, csrf, url.Values{"was": {"Two"}, "dir": {"up"}})
	if got.status != http.StatusOK || !strings.Contains(got.text, "data-refocus") {
		t.Fatalf("%d, the moved button keeps focus: %v", got.status, strings.Contains(got.text, "data-refocus"))
	}
	order := func(name string) int { return orderOf(t, r.config(), name) }
	if order("One") >= order("Two") || order("Two") >= order("Three") {
		t.Fatalf("Two is now between One and Three:\n%s", r.config())
	}
	before := r.config()
	r.post("/entries/move", c, csrf, url.Values{"was": {"One"}, "dir": {"up"}})
	if r.config() != before {
		t.Error("the first of a group stays")
	}
	r.post("/entries/move", c, csrf, url.Values{"was": {"Other"}, "dir": {"down"}})
	if r.config() != before {
		t.Error("an entry alone in its group stays")
	}
}

// orderOf is the place of an entry in the order its group stores, or a large number when the group lists no such entry.
func orderOf(t *testing.T, config, name string) int {
	t.Helper()
	var f struct {
		Groups []struct {
			Name    string
			Entries []string
		}
	}
	if err := json.Unmarshal([]byte(config), &f); err != nil {
		t.Fatal(err)
	}
	for _, g := range f.Groups {
		for i, n := range g.Entries {
			if n == name {
				return i
			}
		}
	}
	t.Fatalf("no order for %s:\n%s", name, config)
	return 0
}

func TestADiscoveredEntryOffersOnlyDuplicateAndHide(t *testing.T) {
	r, c, csrf := actsRig(t)
	page := r.do("GET", "/discovered", c, nil, nil).text
	if !strings.Contains(page, `aria-label="Duplicate Grafana"`) || !strings.Contains(page, `aria-label="Hide Grafana"`) {
		t.Fatalf("Duplicate and Hide:\n%s", page)
	}
	for _, not := range []string{`aria-label="Delete Grafana"`, `aria-label="Move Grafana up"`} {
		if strings.Contains(page, not) {
			t.Errorf("a discovered entry has no %s", not)
		}
	}
	r.post("/discovered/hide", c, csrf, url.Values{"was": {"Grafana"}})
	if !strings.Contains(r.config(), `"hide": true`) {
		t.Fatalf("hidden by an override:\n%s", r.config())
	}
	if !strings.Contains(r.do("GET", "/discovered", c, nil, nil).text, `aria-label="Unhide Grafana"`) {
		t.Error("a hidden entry offers Unhide")
	}
	r.post("/discovered/hide", c, csrf, url.Values{"was": {"Grafana"}})
	if strings.Contains(r.config(), `"hide": true`) {
		t.Fatalf("shown again:\n%s", r.config())
	}
}

func TestDeletingAnEntryFromTheListRemovesIt(t *testing.T) {
	r, c, csrf := actsRig(t)
	r.post("/entries/delete", c, csrf, url.Values{"was": {"Two"}})
	if strings.Contains(r.config(), `"Two"`) {
		t.Fatal("deleted")
	}
}

func checkDisabled(t *testing.T, page string) {
	t.Helper()
	disabled := func(label string) bool {
		return regexp.MustCompile(`aria-label="` + label + `"[^>]*aria-disabled="true"`).MatchString(page)
	}
	if !disabled("Move One up") || !disabled("Move Two down") || !disabled("Move Other up") || !disabled("Move Other down") {
		t.Error("the ends of a group cannot move on, and a group of one cannot move")
	}
	if disabled("Move Three up") || disabled("Move Three down") {
		t.Error("a middle entry moves both ways")
	}
}
