package session

import (
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	nameGrafana = "Grafana"
	nsMonitor   = "monitoring"
)

func TestForwardURLOpensOnAHostOfTheEntrysOwn(t *testing.T) {
	cases := []struct {
		name string
		e    entry.Entry
		want string
	}{
		{"name", entry.Entry{Name: nameGrafana, RemotePort: "http", Path: "/d"}, "http://grafana.localhost:1234/d"},
		{"spaces and case", entry.Entry{Name: "Kubernetes  Dashboard", RemotePort: "443"}, "https://kubernetes-dashboard.localhost:1234"},
		{"assigned slug", entry.Entry{Name: nameGrafana, Slug: "grafana-monitoring", RemotePort: "80"}, "http://grafana-monitoring.localhost:1234"},
		{"plain localhost", entry.Entry{Name: nameGrafana, Host: entry.HostLocalhost, RemotePort: "80", Path: "/x"}, "http://localhost:1234/x"},
		{"explicit entry", entry.Entry{Name: nameGrafana, Host: entry.HostEntry, RemotePort: "80"}, "http://grafana.localhost:1234"},
		{"non-ascii name", entry.Entry{Name: "你好", RemotePort: "80"}, ""},
		{"hostile name", entry.Entry{Name: "evil.example/@x", RemotePort: "80"}, "http://evil-example-x.localhost:1234"},
	}
	for _, c := range cases {
		got := forwardURL(c.e, 1234)
		if c.want == "" {
			if !strings.HasPrefix(got, "http://entry-") || !strings.HasSuffix(got, ".localhost:1234") {
				t.Errorf("%s: %s", c.name, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func TestTwoForwardsOfOneNameOpenOnDifferentHosts(t *testing.T) {
	es := []entry.Entry{
		{Name: nameGrafana, Kind: entry.KindForward, Namespace: nsMonitor, Target: "svc/g", RemotePort: "80"},
		{Name: "grafana", Kind: entry.KindForward, Namespace: "team", Target: "svc/g", RemotePort: "80"},
	}
	entry.AssignSlugs(es)
	a, b := forwardURL(es[0], 3000), forwardURL(es[1], 3000)
	if a == b || !strings.Contains(a, "grafana-monitoring.localhost") || !strings.Contains(b, "grafana-team.localhost") {
		t.Errorf("%s and %s", a, b)
	}
}
