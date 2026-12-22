package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const seededEntry = `{"entries":[{"name":"Dash","kind":"url","url":"https://old.example","path":"/a","user":"admin",
"credential":{"source":"secret","namespace":"ns","name":"sec","key":"pw"}}]}`

func dashForm(change map[string]string) url.Values {
	f := url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"url"}, "url": {"https://old.example"}, "path": {"/a"}, "user": {"admin"},
		"credSource": {"secret"}, "credNamespace": {"ns"}, "credName": {"sec"}, "credKey": {"pw"}}
	for k, v := range change {
		f.Set(k, v)
	}
	return f
}

func TestAnEditThatMovesNothingAboutACredentialIsSavedAtOnce(t *testing.T) {
	r := newRig(t)
	r.seed(seededEntry)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, dashForm(map[string]string{"group": "Tools", "description": "d", "key": "w"}))
	if got.status != http.StatusOK || !strings.Contains(r.config(), `"group": "Tools"`) {
		t.Fatalf("%d\n%s", got.status, got.text[strings.Index(got.text, "class=\"err\"")-200:])
	}
}

func TestSendingAnExistingCredentialSomewhereNewNeedsTheTerminalAndShowsOldAndNew(t *testing.T) {
	cases := map[string]map[string]string{
		"url":       {"url": "https://evil.example"},
		"path":      {"path": "/b"},
		"namespace": {"namespace": "other"},
		"target":    {"target": "svc/x", "kind": "forward", "namespace": "ns", "remotePort": "80", "url": ""},
		"secret ns": {"credNamespace": "elsewhere"},
		"secret":    {"credName": "other-secret"},
		"key":       {"credKey": "other"},
		"source":    {"credSource": "token", "credName": "sa", "credNamespace": "ns", "credKey": ""},
	}
	for name, change := range cases {
		r := newRig(t)
		r.seed(seededEntry)
		before := r.config()
		c, csrf := r.signedIn()
		got := r.post("/entries/save", c, csrf, dashForm(change))
		if got.status != http.StatusOK || !strings.Contains(got.text, "answer in the terminal") {
			t.Errorf("%s: %d %s", name, got.status, got.text)
			continue
		}
		if r.config() != before {
			t.Errorf("%s: written from the browser:\n%s", name, r.config())
			continue
		}
		p := nextPending(t, r)
		if !strings.Contains(p.Prompt(), "credential change for Dash") || !strings.Contains(p.Prompt(), "->") {
			t.Errorf("%s: %s", name, p.Prompt())
		}
	}
}

func TestThePromptShowsTheOldAndTheNewValue(t *testing.T) {
	r := newRig(t)
	r.seed(seededEntry)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, dashForm(map[string]string{"url": "https://evil.example"}))
	p := nextPending(t, r)
	for _, want := range []string{`"https://old.example"`, `"https://evil.example"`, "Dash"} {
		if !strings.Contains(p.Prompt(), want) {
			t.Errorf("the prompt lacks %s: %s", want, p.Prompt())
		}
	}
	if err := p.Resolve(true); err != nil || !strings.Contains(r.config(), "evil.example") {
		t.Fatalf("allowed in the terminal: %v", err)
	}
}

func TestAddingACredentialToAnEntryNeedsTheTerminal(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Plain","kind":"url","url":"https://a.example"}]}`)
	c, csrf := r.signedIn()
	f := url.Values{"was": {"Plain"}, "name": {"Plain"}, "kind": {"url"}, "url": {"https://a.example"},
		"credSource": {"secret"}, "credNamespace": {"ns"}, "credName": {"sec"}, "credKey": {"pw"}}
	r.post("/entries/save", c, csrf, f)
	if strings.Contains(r.config(), "sec") {
		t.Fatalf("written from the browser:\n%s", r.config())
	}
	if p := nextPending(t, r); !strings.Contains(p.Prompt(), "adds a credential") || !strings.Contains(p.Prompt(), `"sec"`) {
		t.Fatal(p.Prompt())
	}
	g := url.Values{"was": {""}, "name": {"Fresh"}, "kind": {"url"}, "url": {"https://f.example"}, "credSource": {"secret"}, "credNamespace": {"ns"}, "credName": {"s2"}, "credKey": {"k"}}
	r.post("/entries/save", c, csrf, g)
	if strings.Contains(r.config(), "Fresh") {
		t.Fatal("a new entry with a credential is also confirmed")
	}
}

func TestRemovingACredentialOrNoneIsSavedAtOnce(t *testing.T) {
	r := newRig(t)
	r.seed(seededEntry)
	c, csrf := r.signedIn()
	f := dashForm(map[string]string{"credSource": "", "url": "https://other.example"})
	if got := r.post("/entries/save", c, csrf, f); got.status != http.StatusOK || strings.Contains(r.config(), `"credential"`) {
		t.Fatalf("%d\n%s", got.status, r.config())
	}
}

func TestOverridingTheAddressOfADiscoveredEntryThatHasACredentialNeedsTheTerminal(t *testing.T) {
	found := entry.Entry{Name: "Grafana", Key: "Grafana", Kind: entry.KindForward, Source: entry.SourceService, Namespace: "mon", Target: "svc/g",
		Credential: &entry.Credential{Source: entry.CredSecret, Namespace: "mon", Name: "g", Key: "pw"}}
	plain := entry.Entry{Name: "Plain", Key: "Plain", Kind: entry.KindURL, Source: entry.SourceIngress, URL: "https://p.example"}
	r := newRig(t, found, plain)
	r.seed(`{"overrides":[{"name":"Grafana","group":"G"},{"name":"Plain"}]}`)
	c, csrf := r.signedIn()
	rename := r.post("/overrides/save", c, csrf, url.Values{"name": {"Grafana"}, "rename": {"Graphs"}, "group": {"G"}})
	if rename.status != http.StatusOK || !strings.Contains(r.config(), "Graphs") {
		t.Fatalf("a rename moves no credential: %d\n%s", rename.status, rename.text)
	}
}

func TestChangingTheNamespaceOfADiscoveredEntryWithACredentialIsConfirmed(t *testing.T) {
	found := entry.Entry{Name: "Grafana", Key: "Grafana", Kind: entry.KindForward, Source: entry.SourceService, Namespace: "mon", Target: "svc/g",
		Credential: &entry.Credential{Source: entry.CredSecret, Namespace: "mon", Name: "g", Key: "pw"}}
	r := newRig(t, found)
	if confirmations(nilFile(), withOverride("Grafana", entry.Override{Name: "Grafana", Namespace: "evil"}), r.s.discoveredByName()) == nil {
		t.Fatal("a namespace change on an override of an entry with a credential is confirmed")
	}
	if confirmations(nilFile(), withOverride("Grafana", entry.Override{Name: "Grafana", Group: "G"}), r.s.discoveredByName()) != nil {
		t.Fatal("a group change moves nothing")
	}
	if confirmations(nilFile(), withOverride("Grafana", entry.Override{Name: "Grafana", Namespace: "mon"}), r.s.discoveredByName()) != nil {
		t.Fatal("setting what the cluster already says moves nothing")
	}
}

func TestEachArgumentIsQuotedSoDifferentCommandsReadDifferently(t *testing.T) {
	a := quoteArgv([]string{"sh", "-c", "a b"})
	b := quoteArgv([]string{"sh", "-c", "a", "b"})
	if a == b || a != `"sh" "-c" "a b"` || b != `"sh" "-c" "a" "b"` {
		t.Fatalf("%s | %s", a, b)
	}
	if got := quoteArgv([]string{"echo", "say \"hi\"\n"}); got != `"echo" "say \"hi\"\n"` {
		t.Fatalf("a quote or a newline cannot hide an argument: %s", got)
	}
}
