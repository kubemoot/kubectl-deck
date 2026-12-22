package settings

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// groupOrder is the names of the groups in the saved file, in order.
func groupOrder(t *testing.T, r *rig) []string {
	t.Helper()
	var f struct {
		Groups []struct {
			Name string `json:"name"`
		} `json:"groups"`
	}
	if err := json.Unmarshal([]byte(r.config()), &f); err != nil {
		t.Fatalf("the saved file is not JSON: %v\n%s", err, r.config())
	}
	var got []string
	for _, g := range f.Groups {
		got = append(got, g.Name)
	}
	return got
}

// refuseGroupNames posts a blank name and a name another group has: the file stays as it was.
func refuseGroupNames(t *testing.T, r *rig, c *http.Cookie, csrf string) {
	t.Helper()
	before := r.config()
	for _, name := range []string{"", "lab"} {
		r.post("/groups/save", c, csrf, url.Values{"was": {""}, "name": {name}})
		if r.config() != before {
			t.Errorf("the name %q is refused: the file changed", name)
		}
	}
}

func TestTheGroupFormsAddRenameMoveAndDeleteGroups(t *testing.T) {
	r, c, csrf := pagesRig(t)
	if got := r.post("/groups/save", c, csrf, url.Values{"was": {""}, "name": {"Net"}}); got.status != http.StatusOK {
		t.Fatalf("a new group is saved: %d %s", got.status, got.text)
	}
	if !strings.Contains(r.config(), `"name": "Net"`) {
		t.Fatalf("the new group is in the file:\n%s", r.config())
	}
	refuseGroupNames(t, r, c, csrf)
	// Renaming follows into the pages that list the group.
	r.post("/groups/save", c, csrf, url.Values{"was": {"Lab"}, "name": {"Workshop"}})
	if text := r.config(); !strings.Contains(text, `"Workshop"`) || strings.Contains(text, `"Lab"`) {
		t.Fatalf("the rename is everywhere:\n%s", text)
	}
	// Saving a group under the name it has changes nothing.
	same := r.config()
	r.post("/groups/save", c, csrf, url.Values{"was": {"Workshop"}, "name": {"Workshop"}})
	if r.config() != same {
		t.Fatalf("an unchanged name changes nothing:\n%s", r.config())
	}
	r.post("/groups/move", c, csrf, url.Values{"was": {"Net"}, "dir": {"up"}})
	order := strings.Join(groupOrder(t, r), ",")
	if !strings.HasPrefix(order, "Net,Workshop") {
		t.Fatalf("Net moved up one place: %s", order)
	}
	r.post("/groups/move", c, csrf, url.Values{"was": {"Net"}, "dir": {"up"}})
	if again := strings.Join(groupOrder(t, r), ","); again != order {
		t.Fatalf("the first group cannot move up: %s then %s", order, again)
	}
	r.post("/groups/delete", c, csrf, url.Values{"was": {"Net"}})
	if strings.Contains(r.config(), `"name": "Net"`) {
		t.Fatalf("the group is deleted:\n%s", r.config())
	}
}

func TestTheGroupEntryFormsMoveEntriesBetweenGroupsAndRemoveThemToOther(t *testing.T) {
	r, c, csrf := pagesRig(t)
	// A discovered entry gets an override that sets its group; a new group is made from the form's "New group...".
	r.post("/groups/entries/add", c, csrf, url.Values{"group": {newGroupValue}, "groupNew": {"Graphs"}, "entries": {"Grafana"}})
	if text := r.config(); !strings.Contains(text, `"Graphs"`) {
		t.Fatalf("the entry is in the new group through an override:\n%s", text)
	}
	r.post("/groups/entries/add", c, csrf, url.Values{"group": {"Tools"}, "entries": {"Grafana", "Dash", "No such entry"}})
	text := r.config()
	if !strings.Contains(text, `"Tools"`) || strings.Contains(text, "No such entry") {
		t.Fatalf("known entries move to Tools and an unknown one is ignored:\n%s", text)
	}
	// An empty group name adds nothing.
	empty := r.config()
	r.post("/groups/entries/add", c, csrf, url.Values{"group": {""}, "entries": {"Grafana"}})
	if r.config() != empty {
		t.Fatalf("no group, no change:\n%s", r.config())
	}
	r.post("/groups/entries/move", c, csrf, url.Values{"group": {"Tools"}, "entry": {"Dash"}, "dir": {"down"}})
	r.post("/groups/entries/remove", c, csrf, url.Values{"group": {"Tools"}, "entry": {"Grafana"}})
	if text := r.config(); !strings.Contains(text, `"Other"`) {
		t.Fatalf("a removed entry goes to Other:\n%s", text)
	}
	// An entry that does not exist is a no-op, never an error page.
	if got := r.post("/groups/entries/remove", c, csrf, url.Values{"group": {"Tools"}, "entry": {"ghost"}}); got.status >= http.StatusInternalServerError {
		t.Fatalf("removing an unknown entry: %d", got.status)
	}
}

func TestTheGroupFormsNeedTheSessionAndTheToken(t *testing.T) {
	r, c, _ := pagesRig(t)
	for _, path := range []string{"/groups/save", "/groups/delete", "/groups/move", "/groups/entries/add", "/groups/entries/remove", "/groups/entries/move"} {
		before := r.config()
		if got := r.post(path, c, "wrong-token", url.Values{"was": {"Lab"}, "name": {"X"}}); got.status == http.StatusOK || r.config() != before {
			t.Errorf("%s with a wrong token: %d, file changed: %v", path, got.status, r.config() != before)
		}
	}
}
