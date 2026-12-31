package cmd

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// countedAuth counts how often a login is prepared.
type countedAuth struct{ n *atomic.Int32 }

func (a countedAuth) Prepare(context.Context, entry.Entry) (auth.Result, error) {
	a.n.Add(1)
	return auth.Result{Hint: "password copied"}, nil
}

// countedHarness is a harness whose Grafana has a login, and the count of the logins prepared.
func countedHarness(t *testing.T, entries ...entry.Entry) (*harness, *atomic.Int32) {
	t.Helper()
	h := newHarness(t, entries...)
	var n atomic.Int32
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
		s.Auth = func(entry.Entry) auth.Authenticator { return countedAuth{&n} }
	})
	return h, &n
}

func grafanaWithLogin() entry.Entry {
	e := tableEntries()[0]
	e.User, e.LoginHint, e.LoginToken = "admin", "read it from the chart", "grafana"
	e.Credential = &entry.Credential{Source: entry.CredSecret, Name: "grafana", Namespace: "mon"}
	return e
}

func TestARouteLinkCarriesNoLogin(t *testing.T) {
	book := routeBookOf(nil)
	e := grafanaWithLogin()
	e.Login = entry.LoginClipboard
	run := book.Begin()
	q, _ := routeQuery(e)
	found := run.Find(context.Background(), routes.Job{Key: e.Name, Query: q}, nil)
	c := &controller{public: answered(t), s: &session.Session{}}
	c.lookAtRoute(context.Background(), run, e, 0, found[0], nil)
	link, _, ok := publicLink(e, book)
	if !ok || !link.PublicRoute || link.Credential != nil || link.User != "" || link.LoginHint != "" || link.LoginToken != "" || link.Login != "" {
		t.Fatalf("%v %+v", ok, link)
	}
}

func TestOpenThroughARouteCopiesNoLoginAndSaysToSignInThere(t *testing.T) {
	h, n := countedHarness(t, grafanaWithLogin())
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := h.run(t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	got := h.errOut.String()
	if n.Load() != 0 || strings.Contains(got, "copied") || !strings.Contains(got, publicWord) || !strings.Contains(got, "sign in there") {
		t.Fatalf("%d logins prepared: %q", n.Load(), got)
	}
}

func TestOpenForwardStillCopiesTheLogin(t *testing.T) {
	h, n := countedHarness(t, grafanaWithLogin())
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if err := openUntilBrowser(t, h, "Grafana", "--forward"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 1 {
		t.Fatalf("%d logins prepared", n.Load())
	}
}

func TestAnAddressThePersonSetKeepsItsLogin(t *testing.T) {
	e := grafanaWithLogin()
	e.Kind, e.URL, e.Target, e.Source = entry.KindURL, publicURL, "", entry.SourceFile
	h, n := countedHarness(t, e)
	if err := h.run(t, "open", "Grafana"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 1 || !strings.Contains(h.errOut.String(), "password copied") {
		t.Fatalf("%d logins prepared: %q", n.Load(), h.errOut)
	}
}

// crossBook is a book whose one route to mon/grafana is in another namespace, with no grant.
func crossBook(*cluster.Pinned) *routes.Book {
	u := httpRouteObject("tenant", "grafana", "grafana.example.com")
	u.Object["spec"].(map[string]any)["rules"] = []any{map[string]any{"backendRefs": []any{map[string]any{"name": "grafana", "namespace": "mon"}}}}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(k8sruntime.NewScheme(), listKinds, u)
	return routes.NewBook(dyn, fake.NewSimpleClientset())
}

func TestOpenDoesNotTakeARouteOfAnotherNamespaceAndSaysWhy(t *testing.T) {
	var sent atomic.Int32
	h, _ := countedHarness(t, grafanaWithLogin())
	h.app.routeBook, h.app.publicInspect = crossBook, counting(t, &sent)
	if err := openUntilBrowser(t, h, "Grafana"); err != nil {
		t.Fatal(err)
	}
	if sent.Load() != 0 || len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://grafana.localhost:") {
		t.Fatalf("%d requests sent, opened %v", sent.Load(), h.br.opened)
	}
	if got := h.errOut.String(); !strings.Contains(got, "not used: no ReferenceGrant") {
		t.Fatalf("%q", got)
	}
}
