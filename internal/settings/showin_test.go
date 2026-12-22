package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

var kubeContexts = []string{"homelab", "prod", "staging"}

const showInSeed = `{"entries":[{"name":"Dash","kind":"url","url":"https://a.example"},{"name":"Lab only","kind":"url","url":"https://l.example","showIn":["homelab"]}],"pages":[{"name":"Work","groups":["Other"],"showIn":["prod"]}]}`

func showInRig(t *testing.T) (*rig, *http.Cookie, string) {
	t.Helper()
	r := newRigIn(t, kubeContexts, "prod")
	r.seed(showInSeed)
	c, csrf := r.signedIn()
	return r, c, csrf
}

func TestAnEntryFormHasShowInWithEveryContextOfTheKubeconfigAndTheHint(t *testing.T) {
	r, c, _ := showInRig(t)
	page := r.do("GET", "/entries?item=Lab+only", c, nil, nil).text
	for _, want := range []string{`name="showMode" value="all"`, `name="showMode" value="only" checked`, `value="homelab" checked`, `value="prod"`, `value="staging"`, "which clusters list this entry"} {
		if !strings.Contains(page, want) {
			t.Errorf("lacks %s", want)
		}
	}
	if all := r.do("GET", "/entries?item=Dash", c, nil, nil).text; !strings.Contains(all, `name="showMode" value="all" checked`) {
		t.Error("an entry that names no context shows in all contexts")
	}
}

func TestSavingShowInWritesOnlyTheTickedContextsAndAllClearsIt(t *testing.T) {
	r, c, csrf := showInRig(t)
	form := url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"url"}, "url": {"https://a.example"}, "showMode": {"only"}, "showIn": {"prod", "staging"}}
	if got := r.post("/entries/save", c, csrf, form); got.status != http.StatusOK || !strings.Contains(r.config(), `"showIn": [`+"\n"+`        "prod",`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	form.Set("showMode", "all")
	if got := r.post("/entries/save", c, csrf, form); got.status != http.StatusOK || strings.Count(r.config(), `"showIn"`) != 2 { // the other entry and the page keep theirs
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestOnlyTheseContextsWithNoneTickedIsRefusedInWordsAndWritesNothing(t *testing.T) {
	r, c, csrf := showInRig(t)
	before := r.config()
	got := r.post("/entries/save", c, csrf, url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"url"}, "url": {"https://a.example"}, "showMode": {"only"}})
	if got.status != http.StatusUnprocessableEntity || !strings.Contains(got.text, "Choose at least one context, or choose All contexts") || r.config() != before {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if !strings.Contains(got.text, `name="showMode" value="only" checked`) {
		t.Error("the choice stays as typed")
	}
}

func TestAContextTheKubeconfigLacksStaysListedMarkedAndIsNeverDropped(t *testing.T) {
	r, c, csrf := showInRig(t)
	r.seed(`{"entries":[{"name":"Away","kind":"url","url":"https://w.example","showIn":["gone","prod"]}]}`)
	page := r.do("GET", "/entries?item=Away", c, nil, nil).text
	if !strings.Contains(page, `value="gone" checked`) || !strings.Contains(page, "gone (not in your kubeconfig)") {
		t.Fatalf("the unknown context is listed and marked:\n%s", page)
	}
	form := url.Values{"was": {"Away"}, "name": {"Away"}, "kind": {"url"}, "url": {"https://w.example"}, "showMode": {"only"}, "showIn": {"gone", "prod"}, "description": {"d"}}
	if got := r.post("/entries/save", c, csrf, form); got.status != http.StatusOK || !strings.Contains(r.config(), `"gone"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAPageHasShowInAndSavingThePageKeepsItWhenTheFormDoesNotPostIt(t *testing.T) {
	r, c, csrf := showInRig(t)
	if page := r.do("GET", "/pages?item=Work", c, nil, nil).text; !strings.Contains(page, `value="prod" checked`) {
		t.Fatalf("%s", page)
	}
	r.post("/pages/save", c, csrf, url.Values{"was": {"Work"}, "name": {"Work"}})
	if !strings.Contains(r.config(), `"prod"`) {
		t.Fatalf("a save without the control keeps it:\n%s", r.config())
	}
	r.post("/pages/save", c, csrf, url.Values{"was": {"Work"}, "name": {"Work"}, "showMode": {"all"}})
	if strings.Contains(r.config(), `"prod"`) {
		t.Fatalf("All contexts clears it:\n%s", r.config())
	}
}

func TestTheViewPickerChangesTheContextTheListsAreMarkedFor(t *testing.T) {
	r, c, csrf := showInRig(t)
	page := r.do("GET", "/entries", c, nil, nil).text
	if !strings.Contains(page, `<select id="view"`) || !strings.Contains(page, "prod (deck is here)") || !strings.Contains(page, "not shown in prod") {
		t.Fatalf("it defaults to deck's context and marks what is hidden there:\n%s", page)
	}
	got := r.post("/view", c, csrf, url.Values{"view": {"homelab"}, "cat": {"entries"}})
	if got.status != http.StatusOK || strings.Contains(got.text, "Lab only</span><small>url, not shown") || !strings.Contains(got.text, "Viewing homelab") {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if bad := r.post("/view", c, csrf, url.Values{"view": {"nowhere"}, "cat": {"entries"}}); bad.status != http.StatusBadRequest {
		t.Errorf("an unknown context is refused: %d", bad.status)
	}
	if one := newRigIn(t, []string{"only"}, "only"); strings.Contains(func() string { c, _ := one.signedIn(); return one.do("GET", "/entries", c, nil, nil).text }(), `id="view"`) {
		t.Error("no picker with one context")
	}
}

func TestAnOverrideCanBePerContextAndSavingKeepsTheOtherOnes(t *testing.T) {
	r := newRigIn(t, kubeContexts, "prod", entry.Entry{Name: "Grafana", Key: "Grafana", Kind: entry.KindForward, Source: entry.SourceCatalog})
	r.seed(`{"overrides":[{"name":"Grafana","rename":"Graphs lab","showIn":["homelab"]},{"name":"Grafana","rename":"Graphs"}]}`)
	c, csrf := r.signedIn()
	page := r.do("GET", "/discovered?item=Grafana", c, nil, nil).text
	if !strings.Contains(page, `value="Graphs"`) {
		t.Fatalf("in prod the general override applies:\n%s", page)
	}
	r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {"Graphs 2"}, "showMode": {"all"}})
	if text := r.config(); !strings.Contains(text, "Graphs lab") || !strings.Contains(text, "Graphs 2") {
		t.Fatalf("the override for homelab stays:\n%s", text)
	}
	r.post("/view", c, csrf, url.Values{"view": {"homelab"}, "cat": {"discovered"}})
	if page := r.do("GET", "/discovered?item=Grafana", c, nil, nil).text; !strings.Contains(page, `value="Graphs lab"`) {
		t.Fatalf("viewing homelab shows its own override:\n%s", page)
	}
}

func TestTheContextBoxesAreOffUntilOnlyTheseContextsIsChosen(t *testing.T) {
	r, c, _ := showInRig(t)
	all := r.do("GET", "/entries?item=Dash", c, nil, nil).text
	if n := strings.Count(all, `name="showIn" value=`); n != 3 || strings.Count(all, `name="showIn" value="homelab" disabled`) != 1 {
		t.Fatalf("with All contexts chosen the %d boxes are disabled:\n%s", n, all)
	}
	only := r.do("GET", "/entries?item=Lab+only", c, nil, nil).text
	if strings.Contains(only, `name="showIn" value="homelab" checked disabled`) || strings.Contains(only, `value="prod" disabled`) {
		t.Errorf("with Only these contexts chosen they can be ticked:\n%s", only)
	}
}

func TestTheEntryFormHasAClusterSelectWithTheKubeconfigContextsAndItsHint(t *testing.T) {
	r, c, csrf := showInRig(t)
	page := r.do("GET", "/entries?item=Dash", c, nil, nil).text
	for _, want := range []string{`<label for="f-context">Cluster</label>`, `<option value="" selected>The cluster deck runs in</option>`, `<option value="homelab">homelab</option>`, "Which cluster this entry forwards into. Show in decides where it is listed."} {
		if !strings.Contains(page, want) {
			t.Errorf("lacks %q", want)
		}
	}
	form := url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"url"}, "url": {"https://a.example"}, "context": {"staging"}}
	if got := r.post("/entries/save", c, csrf, form); got.status != http.StatusOK || !strings.Contains(r.config(), `"context": "staging"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	if page := r.do("GET", "/entries?item=Dash", c, nil, nil).text; !strings.Contains(page, `<option value="staging" selected>staging</option>`) {
		t.Errorf("the chosen cluster is selected:\n%s", page)
	}
	form.Set("context", "")
	if r.post("/entries/save", c, csrf, form); strings.Contains(r.config(), `"context"`) {
		t.Errorf("the empty default clears it:\n%s", r.config())
	}
}

func TestTheLandingOfTheCredentialKeyFillsATokenFormForOneContext(t *testing.T) {
	l := Landing{Discovered: true, Item: "Headlamp", OnlyIn: "prod",
		Credential: &entry.Credential{Source: entry.CredToken, Namespace: "headlamp", ServiceAccount: "headlamp"}}
	r := newRigIn(t, kubeContexts, "prod", entry.Entry{Name: "Headlamp", Key: "Headlamp", Kind: entry.KindForward, Source: entry.SourceCatalog})
	c, _ := r.signedIn()
	page := r.do("GET", l.path(), c, nil, nil).text
	for _, want := range []string{`value="headlamp"`, `selected`, "a token for the service account headlamp", "Only on prod.", `value="only" checked`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if r.config() != "" && strings.Contains(r.config(), "Headlamp") {
		t.Fatalf("opening the form saves nothing:\n%s", r.config())
	}
	plain := Landing{Discovered: true, Item: "Headlamp"}.path()
	if page := r.do("GET", plain, c, nil, nil).text; strings.Contains(page, "Filled in from the catalog") {
		t.Fatal("a plain landing has no prefill")
	}
	bad := "/discovered?item=Headlamp&cred=command&sa=x"
	if page := r.do("GET", bad, c, nil, nil).text; strings.Contains(page, "Filled in from the catalog") {
		t.Fatal("only a service account token can be prefilled")
	}
}
