package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/browser"
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// apiServer answers the two things a connection asks first: the server version, and the kube-system namespace.
func apiServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version":
			_, _ = fmt.Fprint(w, `{"major":"1","minor":"35","gitVersion":"v1.35.0"}`)
		case "/api/v1/namespaces/kube-system":
			_, _ = fmt.Fprint(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"kube-system","uid":"abc-123"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// kubeconfigFor writes a kubeconfig with one context per name, each reaching the server at the address given.
func kubeconfigFor(t *testing.T, current string, servers map[string]string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("apiVersion: v1\nkind: Config\ncurrent-context: " + current + "\nclusters:\n")
	for name, addr := range servers {
		fmt.Fprintf(&b, "- name: %s\n  cluster: {server: %s}\n", name, addr)
	}
	b.WriteString("users:\n- name: u\n  user: {token: t}\ncontexts:\n")
	for name := range servers {
		fmt.Fprintf(&b, "- name: %s\n  context: {cluster: %s, user: u, namespace: team}\n", name, name)
	}
	path := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func realApp(t *testing.T, kubeconfig, namespace string) *app {
	t.Helper()
	dir := t.TempDir()
	a := newApp()
	a.getenv = func(k string) string {
		switch k {
		case "XDG_CONFIG_HOME":
			return filepath.Join(dir, "config")
		case "XDG_STATE_HOME":
			return filepath.Join(dir, "state")
		case "XDG_RUNTIME_DIR":
			return filepath.Join(dir, "run")
		}
		return ""
	}
	a.flags.KubeConfig, a.flags.Namespace = &kubeconfig, &namespace
	var ctxName string
	a.flags.Context = &ctxName
	return a
}

func TestTheRealSessionPinsTheContextAndWiresEveryPartToTheCluster(t *testing.T) {
	srv := apiServer(t)
	cfg := kubeconfigFor(t, "lab", map[string]string{"lab": srv.URL, "other": srv.URL})
	a := realApp(t, cfg, "")
	s, err := a.realSession(context.Background(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	assertWired(t, s)
	// A switch to another context of the same kubeconfig connects to it.
	conn, err := s.Connect(context.Background(), "other")
	if err != nil || conn.Pin.Context != "other" || conn.Forwarder == nil || conn.Discover == nil {
		t.Fatalf("switching: %+v %v", conn, err)
	}
}

// assertWired checks the pin and that every part of the session is in place.
func assertWired(t *testing.T, s *session.Session) {
	t.Helper()
	if s.Pin.Context != "lab" || s.Pin.Namespace != "team" || !strings.Contains(s.Pin.Identity, "abc-123") {
		t.Fatalf("pinned %+v", s.Pin)
	}
	for name, wired := range map[string]bool{"forwarder": s.Forwarder != nil, "discovery": s.Discover != nil, "auth": s.Auth != nil, "connect": s.Connect != nil,
		"pages": s.Pages != nil, "browser": s.Browser != nil, "locks": s.Locks.Dir != ""} {
		if !wired {
			t.Errorf("the %s is not wired", name)
		}
	}
	if len(s.Namespaces) != 0 {
		t.Fatalf("without -n every namespace is read: %v", s.Namespaces)
	}
	if _, ok := s.Browser.(browser.Opener); !ok {
		t.Fatalf("the real browser opens addresses: %T", s.Browser)
	}
	// Each kind of entry gets an authenticator, and none needs the clipboard until it is used.
	if s.Auth(entry.Entry{Name: "x", Kind: entry.KindURL, URL: "https://x.example"}) == nil {
		t.Fatal("no authenticator for an entry")
	}
}

func TestTheRealSessionReadsOnlyTheNamespaceTheFlagNames(t *testing.T) {
	srv := apiServer(t)
	a := realApp(t, kubeconfigFor(t, "lab", map[string]string{"lab": srv.URL}), "team-a")
	s, err := a.realSession(context.Background(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if len(s.Namespaces) != 1 || s.Namespaces[0] != "team-a" || s.Pin.Namespace != "team-a" {
		t.Fatalf("namespaces %v, pinned %q", s.Namespaces, s.Pin.Namespace)
	}
}

func TestTheRealSessionRefusesAKubeconfigWithoutAUsableContextInWords(t *testing.T) {
	srv := apiServer(t)
	cfg := kubeconfigFor(t, "", map[string]string{"lab": srv.URL})
	a := realApp(t, cfg, "")
	if _, err := a.realSession(context.Background(), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no kubernetes context") {
		t.Fatalf("no current context: %v", err)
	}
	name := "nope"
	a.flags.Context = &name
	if _, err := a.realSession(context.Background(), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), `no context named "nope"`) {
		t.Fatalf("an unknown --context: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "absent")
	a = realApp(t, missing, "")
	if _, err := a.realSession(context.Background(), &bytes.Buffer{}); err == nil {
		t.Fatal("a kubeconfig that is not there is refused")
	}
}

func TestASwitchToAContextThatDoesNotAnswerIsRefusedBeforeAnythingChanges(t *testing.T) {
	srv := apiServer(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	cfg := kubeconfigFor(t, "lab", map[string]string{"lab": srv.URL, "down": deadURL})
	a := realApp(t, cfg, "")
	s, err := a.realSession(context.Background(), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	_, err = s.Connect(context.Background(), "down")
	var se *serverError
	if err == nil || !errors.As(err, &se) || se.server == "" {
		t.Fatalf("an unreachable server is a serverError naming the server: %v", err)
	}
	if _, err := s.Connect(context.Background(), "ghost"); err == nil || !strings.Contains(err.Error(), "cannot switch to ghost") {
		t.Fatalf("an unknown context: %v", err)
	}
}

func TestTheOpenerIsTheRealBrowserOrOneThatPrintsTheAddress(t *testing.T) {
	a := realApp(t, "", "")
	if _, ok := a.opener(a.storeOrFail(t), &bytes.Buffer{}).(browser.Opener); !ok {
		t.Fatal("by default the real browser")
	}
	a.noBrowser = true
	var out bytes.Buffer
	if _, ok := a.opener(a.storeOrFail(t), &out).(*printOpener); !ok {
		t.Fatal("--no-browser prints the address")
	}
}

func (a *app) storeOrFail(t *testing.T) (s config.Store) {
	t.Helper()
	store, err := a.store(&bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestLinksAreOnlyOfferedToATerminalThatTakesThemWithColorOn(t *testing.T) {
	a := realApp(t, "", "")
	// Under test standard error is no terminal, so no run offers hyperlinks.
	if a.linksOn() {
		t.Fatal("standard error is not a terminal here")
	}
}
