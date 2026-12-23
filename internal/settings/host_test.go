package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	savePath    = "/entries/save"
	hostField   = "host"
	forwardKind = "forward"
)

func forwardForm(extra map[string]string) url.Values {
	f := url.Values{"name": {"Pinned"}, "kind": {forwardKind}, "namespace": {"mon"}, "target": {"svc/p"}, "remotePort": {"80"}}
	for k, v := range extra {
		f.Set(k, v)
	}
	return f
}

func TestAForwardFormSavesThePlainHostChoice(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	if got := r.post(savePath, c, csrf, forwardForm(map[string]string{hostField: entry.HostLocalhost})); got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	if cfg := r.config(); !strings.Contains(cfg, `"host": "`+entry.HostLocalhost+`"`) {
		t.Errorf("the file does not hold the host:\n%s", cfg)
	}
}

func TestAForwardFormWithTheDefaultHostWritesNoHostField(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	if got := r.post(savePath, c, csrf, forwardForm(map[string]string{hostField: ""})); got.status != http.StatusOK {
		t.Fatalf("%d", got.status)
	}
	if cfg := r.config(); strings.Contains(cfg, `"host"`) {
		t.Errorf("the default is no field:\n%s", cfg)
	}
}

func TestAFormThatDoesNotPostTheHostKeepsIt(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Pinned","kind":"forward","namespace":"mon","target":"svc/p","remotePort":80,"host":"localhost"}]}`)
	c, csrf := r.signedIn()
	f := forwardForm(map[string]string{"was": "Pinned", "description": "d"})
	if got := r.post(savePath, c, csrf, f); got.status != http.StatusOK || !strings.Contains(r.config(), `"host": "localhost"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAnEntryThatIsNotAForwardDropsTheHost(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	f := url.Values{"name": {"Wiki"}, "kind": {"url"}, "url": {"https://wiki.example"}, hostField: {entry.HostLocalhost}}
	if got := r.post(savePath, c, csrf, f); got.status != http.StatusOK || strings.Contains(r.config(), `"host"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAHostThatIsNotOfferedIsRefusedInWordsBesideItsField(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post(savePath, c, csrf, forwardForm(map[string]string{hostField: "evil.example"}))
	if strings.Contains(r.config(), "evil.example") || !strings.Contains(got.text, "Choose one of the addresses offered") {
		t.Fatalf("%d\n%s", got.status, got.text)
	}
	noSchemaText(t, got.text)
}

func TestTheEntryFormOffersTheHostOnlyForAForward(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Pinned","kind":"forward","namespace":"mon","target":"svc/p","remotePort":80,"host":"localhost"}]}`)
	c, _ := r.signedIn()
	page := r.do("GET", "/entries?item=Pinned", c, nil, nil).text
	for _, want := range []string{`data-field="host"`, `name="host"`, `<option value="localhost" selected>`, "Opens on", `id="hint-host"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q", want)
		}
	}
}

func TestAnOverrideSavesAndKeepsTheHost(t *testing.T) {
	found := entry.Entry{Name: "Dash", Key: "Dash", Kind: entry.KindForward, Source: entry.SourceService, Namespace: "mon", Target: "svc/d", RemotePort: "80", Host: entry.HostLocalhost}
	r := newRig(t, found)
	c, csrf := r.signedIn()
	got := r.post("/overrides/save", c, csrf, url.Values{"name": {"Dash"}, "rename": {""}, hostField: {entry.HostEntry}})
	if got.status != http.StatusOK || !strings.Contains(r.config(), `"host": "entry"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	page := r.do("GET", "/discovered?item=Dash", c, nil, nil).text
	if !strings.Contains(page, `<option value="entry" selected>`) || !strings.Contains(page, "As it is now") {
		t.Error("the override form does not show the saved host")
	}
	if again := r.post("/overrides/save", c, csrf, url.Values{"name": {"Dash"}, "rename": {"D2"}}); again.status != http.StatusOK || !strings.Contains(r.config(), `"host": "entry"`) {
		t.Errorf("a save that does not post the host keeps it:\n%s", r.config())
	}
}

func TestAnOverrideWithAHostThatIsNotOfferedIsRefusedInWords(t *testing.T) {
	found := entry.Entry{Name: "Dash", Key: "Dash", Kind: entry.KindForward, Source: entry.SourceService, Namespace: "mon", Target: "svc/d", RemotePort: "80"}
	r := newRig(t, found)
	c, csrf := r.signedIn()
	got := r.post("/overrides/save", c, csrf, url.Values{"name": {"Dash"}, "rename": {""}, hostField: {"evil.example"}})
	if strings.Contains(r.config(), "evil.example") || !strings.Contains(got.text, "Choose one of the addresses offered") {
		t.Fatalf("%d\n%s", got.status, got.text)
	}
	noSchemaText(t, got.text)
}
