package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// annotatedLink is Grafana as discovery lists an annotated route with a login.
func annotatedLink() entry.Entry {
	g := grafanaWithLogin()
	e := entry.Entry{Name: g.Name, Kind: entry.KindURL, URL: publicURL, AnnotatedURL: publicURL, Source: entry.SourceHTTPRoute, Namespace: "mon",
		Behind: &entry.Behind{Target: g.Target, RemotePort: g.RemotePort, User: g.User, Credential: g.Credential}}
	return e
}

func TestOpenAnAnnotationLinkCopiesNothingAndSaysWhereTheLoginIsUsed(t *testing.T) {
	h, n := countedHarness(t, annotatedLink())
	if err := h.run(t, openVerb, "Grafana"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 0 || len(h.br.opened) != 1 || h.br.opened[0] != publicURL || !strings.Contains(h.errOut.String(), "open --forward") {
		t.Fatalf("%d logins, opened %v: %q", n.Load(), h.br.opened, h.errOut)
	}
}

func TestOpenForwardOfAnAnnotationLinkCopiesTheLogin(t *testing.T) {
	h, n := countedHarness(t, annotatedLink())
	if err := openUntilBrowser(t, h, "Grafana", "--forward"); err != nil {
		t.Fatal(err)
	}
	if n.Load() != 1 || len(h.br.opened) != 1 || !strings.HasPrefix(h.br.opened[0], "http://grafana.localhost:") {
		t.Fatalf("%d logins, opened %v", n.Load(), h.br.opened)
	}
}

func TestTheMenuOfAnAnnotationLinkSaysWhereTheLoginIsUsedAndPForwards(t *testing.T) {
	h, n := countedHarness(t, annotatedLink())
	c := editController(t, h, func(string) string { return "" })
	row := c.Rows()[0]
	if !row.Forwardable || !strings.Contains(row.Login, "only through the forward") || row.Credential != "" {
		t.Fatalf("%+v", row)
	}
	if _, err := c.Open(context.Background(), 0); err != nil || n.Load() != 0 || c.s.RunningForwards() != 0 {
		t.Fatalf("enter: %v, %d logins", err, n.Load())
	}
	if _, err := c.OpenForward(context.Background(), 0); err != nil || n.Load() != 1 || c.s.RunningForwards() != 1 {
		t.Fatalf("p: %v, %d logins", err, n.Load())
	}
}
