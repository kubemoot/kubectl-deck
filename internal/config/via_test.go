package config

import (
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	viaEntryDoc    = `{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"via":%q}]}`
	viaOverrideDoc = `{"overrides":[{"name":"a","via":%q}]}`
)

func TestTheViaFieldIsAcceptedInAnEntryAndAnOverrideWhenItIsForwardOrProxy(t *testing.T) {
	for _, via := range []string{entry.ViaForward, entry.ViaProxy} {
		for _, doc := range []string{viaEntryDoc, viaOverrideDoc} {
			if err := Validate([]byte(strings.Replace(doc, "%q", `"`+via+`"`, 1))); err != nil {
				t.Errorf("%s: %v", via, err)
			}
		}
	}
}

func TestTheViaFieldRefusesAnythingElse(t *testing.T) {
	for _, via := range []string{"tunnel", "Proxy", "PROXY", "", "services/proxy", " proxy", "pod-proxy"} {
		for _, doc := range []string{viaEntryDoc, viaOverrideDoc} {
			err := Validate([]byte(strings.Replace(doc, "%q", `"`+via+`"`, 1)))
			if err == nil || !strings.Contains(err.Error(), "via") {
				t.Errorf("%q: %v", via, err)
			}
		}
	}
	if err := Validate([]byte(`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"via":true}]}`)); err == nil {
		t.Error("a boolean is not a way")
	}
}

func TestAnOverrideSetsTheViaOfADiscoveredForwardAndKeepsItOtherwise(t *testing.T) {
	found := entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "m", Target: "svc/g", RemotePort: "80", Source: entry.SourceCatalog}
	if e := mergeOneFrom(t, found, entry.Override{Name: "Grafana", Via: entry.ViaProxy}); e.Via != entry.ViaProxy {
		t.Errorf("via %q", e.Via)
	}
	found.Via = entry.ViaProxy
	if e := mergeOneFrom(t, found, entry.Override{Name: "Grafana", Via: entry.ViaForward}); e.Via != entry.ViaForward {
		t.Errorf("an override of forward turns a proxy off: %q", e.Via)
	}
	if e := mergeOneFrom(t, found, entry.Override{Name: "Grafana", Group: "Mine"}); e.Via != entry.ViaProxy {
		t.Errorf("an override that says nothing about the way keeps %q", e.Via)
	}
}

func TestAFileEntryKeepsItsViaThroughMerge(t *testing.T) {
	f := &File{Entries: []entry.Entry{{Name: "Grafana", Kind: entry.KindForward, Namespace: "m", Target: "svc/g", RemotePort: "80", Via: entry.ViaProxy}}}
	got := f.Merge(nil, "mine")
	if len(got) != 1 || got[0].Via != entry.ViaProxy {
		t.Errorf("%+v", got)
	}
}

func TestTheViaIsDescribedInThePublishedSchema(t *testing.T) {
	data, err := os.ReadFile("../../docs/settings.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"via"`, `"enum": ["forward", "proxy"]`, "services/proxy", "pods/portforward"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the schema lacks %q", want)
		}
	}
}
