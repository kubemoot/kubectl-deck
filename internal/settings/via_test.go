package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	viaField     = "via"
	viaRefusal   = "Choose one of the ways offered"
	viaSavedLine = `"via": "proxy"`
)

func TestAForwardFormSavesTheWayItReachesThePage(t *testing.T) {
	for _, via := range []string{entry.ViaProxy, entry.ViaForward} {
		r := newRig(t)
		c, csrf := r.signedIn()
		if got := r.post(savePath, c, csrf, forwardForm(map[string]string{viaField: via})); got.status != http.StatusOK {
			t.Fatalf("%s: %d %s", via, got.status, got.text)
		}
		if cfg := r.config(); !strings.Contains(cfg, `"via": "`+via+`"`) {
			t.Errorf("%s: the file does not hold the via:\n%s", via, cfg)
		}
	}
}

func TestAForwardFormWithTheDefaultWayWritesNoViaField(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	if got := r.post(savePath, c, csrf, forwardForm(map[string]string{viaField: ""})); got.status != http.StatusOK {
		t.Fatalf("%d", got.status)
	}
	if cfg := r.config(); strings.Contains(cfg, `"via"`) {
		t.Errorf("the default is no field:\n%s", cfg)
	}
}

func TestAFormThatDoesNotPostTheViaKeepsIt(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Pinned","kind":"forward","namespace":"mon","target":"svc/p","remotePort":80,"via":"proxy"}]}`)
	c, csrf := r.signedIn()
	f := forwardForm(map[string]string{"was": "Pinned", "description": "d"})
	if got := r.post(savePath, c, csrf, f); got.status != http.StatusOK || !strings.Contains(r.config(), viaSavedLine) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAnEntryThatIsNotAForwardDropsTheVia(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	f := url.Values{"name": {"Wiki"}, "kind": {"url"}, "url": {"https://wiki.example"}, viaField: {entry.ViaProxy}}
	if got := r.post(savePath, c, csrf, f); got.status != http.StatusOK || strings.Contains(r.config(), `"via"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAViaThatIsNotOfferedIsRefusedInWordsBesideItsField(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	for _, bad := range []string{"tunnel", "Proxy", "services/proxy"} {
		got := r.post(savePath, c, csrf, forwardForm(map[string]string{viaField: bad}))
		if strings.Contains(r.config(), bad) || !strings.Contains(got.text, viaRefusal) {
			t.Fatalf("%q: %d\n%s", bad, got.status, got.text)
		}
		noSchemaText(t, got.text)
	}
}

func TestTheEntryFormOffersTheViaOnlyForAForwardWithALabelAndAHint(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Pinned","kind":"forward","namespace":"mon","target":"svc/p","remotePort":80,"via":"proxy"}]}`)
	c, _ := r.signedIn()
	page := r.do("GET", "/entries?item=Pinned", c, nil, nil).text
	for _, want := range []string{
		`data-field="via"`, `name="via"`, `<option value="proxy" selected>`, `<option value="forward">`, `<option value="">`,
		"Reaches the page through", `id="hint-via"`, "get on services/proxy", "only HTTP and HTTPS",
		"The service proxy of the Kubernetes API", "A port-forward only", "or the service proxy when the cluster refuses it",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the form lacks %q", want)
		}
	}
}

func TestAnOverrideSavesAndKeepsTheVia(t *testing.T) {
	found := entry.Entry{Name: "Dash", Key: "Dash", Kind: entry.KindForward, Source: entry.SourceService, Namespace: "mon", Target: "svc/d", RemotePort: "80"}
	r := newRig(t, found)
	c, csrf := r.signedIn()
	got := r.post("/overrides/save", c, csrf, url.Values{"name": {"Dash"}, "rename": {""}, viaField: {entry.ViaProxy}})
	if got.status != http.StatusOK || !strings.Contains(r.config(), viaSavedLine) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	page := r.do("GET", "/discovered?item=Dash", c, nil, nil).text
	for _, want := range []string{`<option value="proxy" selected>`, "As it is now", "Reaches the page through", `id="hint-via"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the override form lacks %q", want)
		}
	}
	if again := r.post("/overrides/save", c, csrf, url.Values{"name": {"Dash"}, "rename": {"D2"}}); again.status != http.StatusOK || !strings.Contains(r.config(), viaSavedLine) {
		t.Errorf("a save that does not post the via keeps it:\n%s", r.config())
	}
}

func TestAnOverrideWithAViaThatIsNotOfferedIsRefusedInWords(t *testing.T) {
	found := entry.Entry{Name: "Dash", Key: "Dash", Kind: entry.KindForward, Source: entry.SourceService, Namespace: "mon", Target: "svc/d", RemotePort: "80"}
	r := newRig(t, found)
	c, csrf := r.signedIn()
	got := r.post("/overrides/save", c, csrf, url.Values{"name": {"Dash"}, "rename": {""}, viaField: {"tunnel"}})
	if strings.Contains(r.config(), "tunnel") || !strings.Contains(got.text, viaRefusal) {
		t.Fatalf("%d\n%s", got.status, got.text)
	}
	noSchemaText(t, got.text)
}
