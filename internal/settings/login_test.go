package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	loginField   = "login"
	headerSaved  = `"login": "header"`
	seededForway = `{"entries":[{"name":"Dash","kind":"forward","namespace":"ns","target":"svc/d","remotePort":80,"user":"admin",
"credential":{"source":"secret","namespace":"ns","name":"sec","key":"pw"}}]}`
)

func dashForwardForm(login string) url.Values {
	return url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"forward"}, "namespace": {"ns"}, "target": {"svc/d"}, "remotePort": {"80"},
		"user": {"admin"}, "credSource": {"secret"}, "credNamespace": {"ns"}, "credName": {"sec"}, "credKey": {"pw"}, loginField: {login}}
}

func TestAForwardFormSavesHowItsLoginIsSent(t *testing.T) {
	for _, mode := range []string{entry.LoginHeader, entry.LoginClipboard, ""} {
		r := newRig(t)
		c, csrf := r.signedIn()
		if got := r.post(savePath, c, csrf, forwardForm(map[string]string{loginField: mode})); got.status != http.StatusOK {
			t.Fatalf("%q: %d %s", mode, got.status, got.text)
		}
		if got := strings.Contains(r.config(), `"login"`); got != (mode != "") {
			t.Errorf("%q:\n%s", mode, r.config())
		}
	}
}

func TestSendingAnExistingCredentialAsAHeaderNeedsTheTerminal(t *testing.T) {
	r := newRig(t)
	r.seed(seededForway)
	before := r.config()
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, dashForwardForm(entry.LoginHeader))
	if got.status != http.StatusOK || !strings.Contains(got.text, "answer in the terminal") || r.config() != before {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
	p := nextPending(t, r)
	if !strings.Contains(p.Prompt(), "as a header") {
		t.Fatalf("%s", p.Prompt())
	}
	if err := p.Resolve(true); err != nil || !strings.Contains(r.config(), headerSaved) {
		t.Fatalf("%v\n%s", err, r.config())
	}
	// back to the clipboard moves nothing anywhere new
	if got := r.post("/entries/save", c, csrf, dashForwardForm(entry.LoginClipboard)); got.status != http.StatusOK || !strings.Contains(r.config(), `"login": "clipboard"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAnEntryThatIsNotAForwardDropsTheLogin(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	f := url.Values{"name": {"Wiki"}, "kind": {"url"}, "url": {"https://wiki.example"}, loginField: {entry.LoginHeader}}
	if got := r.post(savePath, c, csrf, f); got.status != http.StatusOK || strings.Contains(r.config(), `"login"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAnUnknownLoginIsRefusedInWords(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post(savePath, c, csrf, forwardForm(map[string]string{loginField: "basic"}))
	if !strings.Contains(got.text, "Choose one of the ways offered") || strings.Contains(r.config(), "basic") {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestAnOverrideFormOffersAndSavesTheLogin(t *testing.T) {
	o := entry.Override{Name: "x"}
	applyOverrideForm(&o, url.Values{loginField: {entry.LoginHeader}})
	if o.Login != entry.LoginHeader {
		t.Fatalf("%+v", o)
	}
	applyOverrideForm(&o, url.Values{})
	if o.Login != entry.LoginHeader {
		t.Fatal("a form that does not post the login dropped it")
	}
}

func TestAHeaderOverrideOfAnEntryDeckCannotSeeStillAsks(t *testing.T) {
	next := &config.File{Overrides: []entry.Override{{Name: "gone", Login: entry.LoginHeader}}}
	got := confirmations(&config.File{}, next, nil)
	if len(got) != 1 || !strings.Contains(got[0].text, "as a header") {
		t.Fatalf("%+v", got)
	}
	if again := confirmations(next, next, nil); len(again) != 0 {
		t.Fatalf("an unchanged override asked again: %+v", again)
	}
}
