package settings

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestEachFieldThatSendsACredentialSomewhereIsConfirmedOnAnEntry(t *testing.T) {
	cred := &entry.Credential{Source: entry.CredSecret, Namespace: "ns", Name: "s", Key: "k"}
	base := entry.Entry{Name: "E", Kind: entry.KindForward, Namespace: "ns", Target: "svc/x", RemotePort: "80", LocalPort: 3000, Context: "prod", Credential: cred}
	cases := map[string]func(*entry.Entry){
		"context":    func(e *entry.Entry) { e.Context = "staging" },
		"remotePort": func(e *entry.Entry) { e.RemotePort = "8080" },
		"localPort":  func(e *entry.Entry) { e.LocalPort = 3001 },
		"namespace":  func(e *entry.Entry) { e.Namespace = "other" },
		"target":     func(e *entry.Entry) { e.Target = "svc/y" },
		"path":       func(e *entry.Entry) { e.Path = "/p" },
		"url":        func(e *entry.Entry) { e.URL = "https://x.example" },
	}
	for field, change := range cases {
		next := base
		change(&next)
		cs := confirmations(&config.File{Entries: []entry.Entry{base}}, &config.File{Entries: []entry.Entry{next}}, nil)
		if len(cs) != 1 || !strings.Contains(cs[0].text, field) {
			t.Errorf("%s: %+v", field, cs)
		}
	}
}

func TestEachFieldThatSendsACredentialSomewhereIsConfirmedOnAnOverride(t *testing.T) {
	found := entry.Entry{Name: "D", Key: "D", Kind: entry.KindForward, Namespace: "ns", Target: "svc/x", RemotePort: "80", LocalPort: 3000, Context: "prod",
		Credential: &entry.Credential{Source: entry.CredSecret, Namespace: "ns", Name: "s", Key: "k"}}
	cases := map[string]entry.Override{
		"context":    {Name: "D", Context: "staging"},
		"remotePort": {Name: "D", RemotePort: "8080"},
		"localPort":  {Name: "D", LocalPort: 3001},
		"namespace":  {Name: "D", Namespace: "other"},
		"target":     {Name: "D", Target: "svc/y"},
		"path":       {Name: "D", Path: "/p"},
		"url":        {Name: "D", URL: "https://x.example"},
	}
	for field, o := range cases {
		cs := confirmations(&config.File{}, &config.File{Overrides: []entry.Override{o}}, map[string]entry.Entry{"D": found})
		if len(cs) != 1 || !strings.Contains(cs[0].text, field) {
			t.Errorf("%s: %+v", field, cs)
		}
	}
	same := entry.Override{Name: "D", Context: "prod", RemotePort: "80", LocalPort: 3000, Namespace: "ns"}
	if cs := confirmations(&config.File{}, &config.File{Overrides: []entry.Override{same}}, map[string]entry.Entry{"D": found}); cs != nil {
		t.Fatalf("restating what the cluster says moves nothing: %+v", cs)
	}
}

func TestASaveThatDoesNotPostAFieldKeepsIt(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Dash","kind":"url","url":"https://a.example","context":"prod","key":"w","group":"G","hide":true,
"credential":{"source":"secret","namespace":"ns","name":"sec","key":"pw"}}]}`)
	c, csrf := r.signedIn()
	got := r.post("/entries/save", c, csrf, url.Values{"was": {"Dash"}, "name": {"Dash"}, "description": {"now described"}})
	if got.status != http.StatusOK {
		t.Fatalf("%d %s", got.status, got.text)
	}
	text := r.config()
	for _, want := range []string{`"context": "prod"`, `"key": "w"`, `"group": "G"`, `"hide": true`, `"url": "https://a.example"`, `"name": "sec"`, "now described"} {
		if !strings.Contains(text, want) {
			t.Errorf("%s was lost:\n%s", want, text)
		}
	}
}

func TestAFormThatPostsEveryFieldStillChangesThemAndClearsWhatIsEmptied(t *testing.T) {
	r := newRig(t)
	r.seed(`{"entries":[{"name":"Dash","kind":"url","url":"https://a.example","context":"prod","group":"G","hide":true}]}`)
	c, csrf := r.signedIn()
	form := url.Values{"was": {"Dash"}, "name": {"Dash"}, "kind": {"url"}, "url": {"https://a.example"}, "group": {""}, "hide": {"off"}}
	if got := r.post("/entries/save", c, csrf, form); got.status != http.StatusOK {
		t.Fatalf("%d", got.status)
	}
	text := r.config()
	if strings.Contains(text, `"group"`) || strings.Contains(text, `"hide"`) {
		t.Fatalf("a posted empty value clears, and an unchecked box unhides:\n%s", text)
	}
	if !strings.Contains(text, `"context": "prod"`) {
		t.Fatalf("what the form never posts stays:\n%s", text)
	}
}

func TestAChangeIsRefusedWhenTheFileMovedSinceItWasAsked(t *testing.T) {
	r := newRig(t)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, commandForm("Run", "echo\nhi"))
	p := nextPending(t, r)
	r.seed(`{"banner":"off"}`)
	err := p.Resolve(true)
	if err == nil || !strings.Contains(err.Error(), "the settings changed since; review it again") {
		t.Fatalf("%v", err)
	}
	if strings.Contains(r.config(), "echo") || !strings.Contains(r.config(), `"banner":"off"`) {
		t.Fatalf("nothing was applied and the file is as it was:\n%s", r.config())
	}
	if views := r.s.pendingViews(); len(views) != 1 || !strings.Contains(views[0].Outcome, "review it again") {
		t.Fatalf("the answer says why: %+v", views)
	}
	if page := r.do("GET", "/", c, nil, nil).text; strings.Contains(page, "pending-note") {
		t.Fatal("the waiting notice is gone once the change was answered")
	}
	select {
	case <-r.s.Saved():
		t.Fatal("a refused change is not a save")
	default:
	}
}

func TestAChangeIsAppliedWhenTheFileIsAsItWas(t *testing.T) {
	r := newRig(t)
	r.seed(`{"banner":"off"}`)
	c, csrf := r.signedIn()
	r.post("/entries/save", c, csrf, commandForm("Run", "echo\nhi"))
	p := nextPending(t, r)
	if err := p.Resolve(true); err != nil || !strings.Contains(r.config(), "echo") {
		t.Fatalf("%v\n%s", err, r.config())
	}
}
