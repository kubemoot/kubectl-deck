package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/clipboard"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const showInSettings = `{"entries":[{"name":"Lab only","kind":"url","url":"https://l.example","showIn":["staging","dev"]},{"name":"Everywhere","kind":"url","url":"https://e.example"}]}`

func TestListLeavesOutEntriesOfOtherContextsAndAllContextsBringsThemBackWithShowIn(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	if err := os.WriteFile(h.cfg, []byte(showInSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "list", "-o", "name"); err != nil {
		t.Fatal(err)
	}
	if out := h.out.String(); strings.Contains(out, "Lab only") || !strings.Contains(out, "Everywhere") {
		t.Fatalf("only what shows in this context:\n%s", out)
	}
}

func TestListAllContextsBringsEveryEntryBackAndWideSaysWhereEachShows(t *testing.T) {
	h := newHarness(t, tableEntries()...)
	if err := os.WriteFile(h.cfg, []byte(showInSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := h.run(t, "list", "--all-contexts", "-o", "wide"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if !strings.Contains(out, "SHOW IN") || !strings.Contains(out, "Lab only") || !strings.Contains(out, "staging,dev") {
		t.Fatalf("every entry, with where it shows:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "Everywhere") && !strings.HasSuffix(strings.TrimSpace(line), "All") {
			t.Errorf("an entry that names no context shows in All: %q", line)
		}
	}
}

func switchController(t *testing.T) *controller {
	t.Helper()
	c, _ := switchControllerAt(t)
	return c
}

// switchControllerAt is switchController and the path of the settings file it reads.
func switchControllerAt(t *testing.T) (*controller, string) {
	t.Helper()
	h := newHarness(t, tableEntries()...)
	c := editController(t, h, func(string) string { return "" })
	c.host = nil
	c.s.Pin.Infos = []cluster.ContextInfo{{Name: c.s.Pin.Context, Cluster: "prod-k8s", User: "admin"}, {Name: "homelab", Cluster: "lab-k8s-1", User: "me", Namespace: "apps"}}
	c.s.Connect = func(_ context.Context, name string) (*session.Connection, error) {
		if name == "dead" {
			return nil, errors.New("cannot switch to dead: its API server did not answer")
		}
		return &session.Connection{
			Pin: &cluster.Pinned{Context: name, Server: "https://home.example", ClusterName: "lab-k8s-1", Identity: "https://home.example#u"},
			Discover: func(context.Context, discovery.Request) discovery.Result {
				return discovery.Result{Entries: []entry.Entry{{Name: "Argo", Kind: entry.KindURL, URL: "https://argo.example", Source: entry.SourceCatalog}}}
			},
			Forwarder: c.s.Forwarder,
			Auth:      func(entry.Entry) auth.Authenticator { return fakeAuth{} },
		}, nil
	}
	return c, h.cfg
}

func TestTheControllerListsContextsAndSwitchesTheMenuAndHeader(t *testing.T) {
	c := switchController(t)
	choices := c.Contexts()
	if len(choices) != 2 || !choices[0].Current || choices[1].Name != "homelab" || choices[1].Namespace != "apps" || choices[1].Current {
		t.Fatalf("%+v", choices)
	}
	res, err := c.SwitchContext(context.Background(), "homelab")
	if err != nil || res.Message != "Switched to homelab (lab-k8s-1)" {
		t.Fatalf("%q %v", res.Message, err)
	}
	assertSwitched(t, c)
}

func assertSwitched(t *testing.T, c *controller) {
	t.Helper()
	if rows := c.Rows(); len(rows) != 1 || rows[0].Name != "Argo" {
		t.Fatalf("the menu is the new context's: %+v", rows)
	}
	if h := c.Header(); h.Context != "homelab" || h.Cluster != "lab-k8s-1" {
		t.Fatalf("%+v", h)
	}
}

func TestAFailedSwitchLeavesTheMenuAndTheHeaderAsTheyWere(t *testing.T) {
	c := switchController(t)
	before := len(c.Rows())
	ctx := c.Header().Context
	if _, err := c.SwitchContext(context.Background(), "dead"); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("%v", err)
	}
	if len(c.Rows()) != before || c.Header().Context != ctx {
		t.Fatal("nothing changed")
	}
}

func TestASwitchFailureIsToldInWordsWithAdviceAndWhereDeckStays(t *testing.T) {
	unauth := fmt.Errorf("cannot switch to staging: its API server https://s.example did not answer: %w", apierrors.NewUnauthorized("x"))
	want := "Could not switch to staging: the cluster refused your credentials (Unauthorized). kubectl fails the same way; renew that context's credentials. Still on prod."
	if got := switchFailure("staging", "prod", unauth).Error(); got != want {
		t.Fatalf("%q", got)
	}
	withServer := switchFailure("admin@lab-k8s-1", "docker-desktop", &serverError{server: "https://10.0.0.20:6443", err: apierrors.NewUnauthorized("x")}).Error()
	wantServer := "Could not switch to admin@lab-k8s-1: the cluster refused your credentials (Unauthorized). kubectl fails the same way; renew that context's credentials. Its server in your kubeconfig is https://10.0.0.20:6443. Still on docker-desktop."
	if withServer != wantServer {
		t.Fatalf("%q", withServer)
	}
	for text, part := range map[string]string{
		"dial tcp 10.0.0.1:6443: connect: connection refused": "the cluster did not answer (connection refused). Check that the cluster is running",
		"x509: certificate has expired":                       "a certificate problem (certificate has expired)",
		"exec: executable kubelogin not found":                "the credential plugin kubelogin is not installed or not on your PATH",
		"cannot switch to staging: its API server is odd":     "Could not switch to staging: its API server is odd. Still on prod.",
	} {
		if got := switchFailure("staging", "prod", errors.New(text)).Error(); !strings.Contains(got, part) {
			t.Errorf("%q: %q", text, got)
		}
	}
	if err := switchFailure("x", "y", session.ErrNoSwitch); !errors.Is(err, session.ErrNoSwitch) {
		t.Fatal("a session that cannot switch says so as it was")
	}
}

func TestASwitchWhoseMenuCannotBeBuiltChangesNothingAndKeepsTheClipboard(t *testing.T) {
	c, cfg := switchControllerAt(t)
	board := &memBoard{text: "token-of-this-cluster"}
	var tr copyTracker
	c.s.ClearCopy = tr.clear
	tr.note(board, clipboard.Hash(board.text))
	pin, before := c.s.Current(), len(c.Rows())
	if err := os.WriteFile(cfg, []byte(`{"entries": 7}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := c.SwitchContext(context.Background(), "homelab")
	if err == nil || !strings.Contains(err.Error(), "its menu could not be built") || !strings.Contains(err.Error(), "Still on "+sanitize.Line(pin.Context)) {
		t.Fatalf("the failure is told, and where deck still is: %v", err)
	}
	if c.s.Current() != pin || c.s.Switched() || len(c.Rows()) != before || c.Header().Context != pin.Context {
		t.Fatal("the session and the menu are as they were")
	}
	if board.text == "" {
		t.Fatal("the clipboard is cleared only after the switch commits")
	}
}

func TestALinkCheckThatStartedBeforeASwitchDropsItsAnswers(t *testing.T) {
	c, cfg := switchControllerAt(t)
	release, started := make(chan struct{}), make(chan struct{}, 8)
	c.reach = func(context.Context, string) int {
		started <- struct{}{}
		<-release
		return 200
	}
	if err := os.WriteFile(cfg, []byte(`{"settings":{"checkLinks":"all"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.reload(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { c.Check(context.Background()); close(done) }()
	<-started
	if _, err := c.SwitchContext(context.Background(), "homelab"); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.checks) != 0 {
		t.Fatalf("the old cluster's codes were kept: %v", c.checks)
	}
}
