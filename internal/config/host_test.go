package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	hostEntryDoc    = `{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"host":%q}]}`
	hostOverrideDoc = `{"overrides":[{"name":"a","host":%q}]}`
)

func TestTheHostFieldIsAcceptedInAnEntryAndAnOverrideWhenItIsOneOfTheTwoNames(t *testing.T) {
	for _, host := range []string{entry.HostLocalhost, entry.HostEntry} {
		for _, doc := range []string{hostEntryDoc, hostOverrideDoc} {
			if err := Validate([]byte(strings.Replace(doc, "%q", `"`+host+`"`, 1))); err != nil {
				t.Errorf("%s: %v", host, err)
			}
		}
	}
}

func TestTheHostFieldRefusesAnythingElse(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "LOCALHOST", "evil.example", "", "localhost:3000", "own", "::1", " localhost"} {
		for _, doc := range []string{hostEntryDoc, hostOverrideDoc} {
			err := Validate([]byte(strings.Replace(doc, "%q", `"`+host+`"`, 1)))
			if err == nil || !strings.Contains(err.Error(), "host") {
				t.Errorf("%q: %v", host, err)
			}
		}
	}
	if err := Validate([]byte(`{"entries":[{"name":"a","kind":"forward","namespace":"n","target":"svc/a","remotePort":80,"host":3}]}`)); err == nil {
		t.Error("a number is not a host")
	}
}

func TestTheHostFieldRoundTripsAndIsOmittedWhenEmpty(t *testing.T) {
	data, err := json.Marshal(entry.Entry{Name: "a", Kind: entry.KindForward})
	if err != nil || strings.Contains(string(data), "host") {
		t.Errorf("%s %v", data, err)
	}
	var e entry.Entry
	if err := json.Unmarshal([]byte(`{"name":"a","host":"localhost"}`), &e); err != nil || e.Host != entry.HostLocalhost {
		t.Errorf("%+v %v", e, err)
	}
}

func TestAnOverrideSetsOrClearsTheHostOfADiscoveredForward(t *testing.T) {
	if e := mergeOne(t, entry.Override{Name: "Grafana", Host: entry.HostLocalhost}); e.Host != entry.HostLocalhost {
		t.Errorf("host %q", e.Host)
	}
	e := mergeOneFrom(t, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "m", Target: "svc/g", RemotePort: "80", Host: entry.HostLocalhost, Source: entry.SourceCatalog},
		entry.Override{Name: "Grafana", Host: entry.HostEntry})
	if e.Host != entry.HostEntry || e.HostLabel() != "grafana" {
		t.Errorf("an override of entry turns the catalog's choice off: %q %q", e.Host, e.HostLabel())
	}
	keep := mergeOneFrom(t, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "m", Target: "svc/g", RemotePort: "80", Host: entry.HostLocalhost, Source: entry.SourceCatalog},
		entry.Override{Name: "Grafana", Group: "Mine"})
	if keep.Host != entry.HostLocalhost {
		t.Errorf("an override that says nothing about the host keeps %q", keep.Host)
	}
}

func TestAnOverrideToALinkDoesNotCarryTheHost(t *testing.T) {
	e := mergeOneFrom(t, entry.Entry{Name: "Grafana", Kind: entry.KindForward, Namespace: "m", Target: "svc/g", RemotePort: "80", Source: entry.SourceCatalog},
		entry.Override{Name: "Grafana", Kind: entry.KindURL, URL: "https://g.example/", Host: entry.HostLocalhost})
	if e.Kind != entry.KindURL || e.Host != "" {
		t.Errorf("%+v", e)
	}
}

func TestMergeGivesEachShownForwardASlugOfItsOwn(t *testing.T) {
	f := &File{Entries: []entry.Entry{
		{Name: "Grafana", Kind: entry.KindForward, Namespace: "a", Target: "svc/g", RemotePort: "80"},
		{Name: "grafana!", Kind: entry.KindForward, Namespace: "b", Target: "svc/g", RemotePort: "80"},
		{Name: "Pinned", Kind: entry.KindForward, Namespace: "b", Target: "svc/p", RemotePort: "80", Host: entry.HostLocalhost},
		{Name: "Elsewhere", Kind: entry.KindForward, Namespace: "b", Target: "svc/e", RemotePort: "80", ShowIn: []string{"other"}},
		{Name: "Link", Kind: entry.KindURL, URL: "https://x.example/"},
	}}
	got := map[string]string{}
	for _, e := range f.Merge(nil, "mine") {
		got[e.Name] = e.Slug
	}
	if got["Grafana"] != "grafana-a" || got["grafana!"] != "grafana-b" || got["Pinned"] != "" || got["Link"] != "" {
		t.Errorf("slugs %v", got)
	}
	if got["Elsewhere"] != "" {
		t.Errorf("an entry listed in other contexts takes no slug from the shown ones: %v", got)
	}
}

// mergeOneFrom merges one override over one discovered entry.
func mergeOneFrom(t *testing.T, d entry.Entry, o entry.Override) entry.Entry {
	t.Helper()
	f := &File{Overrides: []entry.Override{o}}
	out := f.Merge([]entry.Entry{d}, "")
	if len(out) != 1 {
		t.Fatalf("got %d entries", len(out))
	}
	return out[0]
}
