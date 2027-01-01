package settings

import (
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
)

func TestApplyCheckSetsTheSettingOnlyWhenTheFormPostsIt(t *testing.T) {
	f := &config.File{}
	applyCheck(url.Values{}, "clipboard", &f.Settings.Clipboard)
	if f.Settings.Clipboard != nil {
		t.Fatal("a form without the field leaves it alone")
	}
	applyCheck(url.Values{"clipboard": {"off"}}, "clipboard", &f.Settings.Clipboard)
	if f.Settings.Clipboard == nil || *f.Settings.Clipboard {
		t.Fatal("an unchecked box turns it off")
	}
	applyCheck(url.Values{"clipboard": {"off", "on"}}, "clipboard", &f.Settings.Clipboard)
	if !*f.Settings.Clipboard {
		t.Fatal("a checked box turns it on")
	}
}

func TestTheDiscoveryPageSavesTheClipboardChoiceAndSaysWhenTheVariableDecides(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	got := r.post("/settings", c, csrf, url.Values{"cat": {"discovery"}, "clipboard": {"off"}})
	if got.status != 200 {
		t.Fatalf("%d %s", got.status, got.text)
	}
	page := r.do("GET", "/discovery", c, nil, nil).text
	if !strings.Contains(page, `name="clipboard"`) || strings.Contains(page, "KUBECTL_DECK_NO_CLIPBOARD is set") {
		t.Fatalf("%s", page)
	}
	f, err := r.store.Load()
	if err != nil || f.Settings.Clipboard == nil || *f.Settings.Clipboard {
		t.Fatalf("%v %+v", err, f.Settings)
	}
}

func TestTheClipboardVariableIsSaidAsOffOnOrNothing(t *testing.T) {
	for value, want := range map[string]string{"": "", "1": "off", "0": "on"} {
		s := &Server{opts: Options{Getenv: func(string) string { return value }}}
		if got := s.clipboardVariable(); got != want {
			t.Errorf("%q: %q, want %q", value, got, want)
		}
	}
	if (&Server{}).clipboardVariable() != "" {
		t.Error("with no environment there is nothing to say")
	}
}
