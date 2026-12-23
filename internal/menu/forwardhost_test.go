package menu

import (
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func fwdEntry(name string) entry.Entry {
	return entry.Entry{Name: name, Kind: entry.KindForward, Namespace: "mon", Target: "svc/x", RemotePort: "http", Path: "/ui"}
}

func TestTheRowShowsTheAddressTheBrowserGets(t *testing.T) {
	up := forward.Status{State: forward.Up, LocalPort: 3000}
	r := NewRow(fwdEntry("Kubernetes Dashboard"), up)
	if r.Opens != "kubernetes-dashboard.localhost:3000/ui" || r.Address != "http://kubernetes-dashboard.localhost:3000/ui" {
		t.Errorf("%q %q", r.Opens, r.Address)
	}
	idle := NewRow(fwdEntry("Kubernetes Dashboard"), forward.Status{})
	if !strings.HasPrefix(idle.Opens, "kubernetes-dashboard.localhost/ui (port chosen") || idle.Address != "" {
		t.Errorf("%q %q", idle.Opens, idle.Address)
	}
}

func TestTheRowShowsTheSlugAListGaveTheEntry(t *testing.T) {
	e := fwdEntry("Grafana")
	e.Slug = "grafana-monitoring"
	if r := NewRow(e, forward.Status{State: forward.Up, LocalPort: 3001}); r.Address != "http://grafana-monitoring.localhost:3001/ui" {
		t.Errorf("%q", r.Address)
	}
}

func TestTheRowOfAnEntryOnPlainLocalhostSaysSo(t *testing.T) {
	e := fwdEntry("Kubemoot Dashboard")
	e.Host = entry.HostLocalhost
	r := NewRow(e, forward.Status{State: forward.Up, LocalPort: 3000})
	if r.Opens != "localhost:3000/ui" || r.Address != "http://localhost:3000/ui" {
		t.Errorf("%q %q", r.Opens, r.Address)
	}
	if idle := NewRow(e, forward.Status{}); !strings.HasPrefix(idle.Opens, "localhost/ui (port chosen") {
		t.Errorf("%q", idle.Opens)
	}
}

func TestAHostileNameStillGivesAPlainAddress(t *testing.T) {
	r := NewRow(fwdEntry(hostile), forward.Status{State: forward.Up, LocalPort: 3000})
	if !strings.HasSuffix(r.Address, "-evil.localhost:3000/ui") || strings.ContainsAny(r.Address, "\x1b\x07\u202e ") {
		t.Errorf("%q", r.Address)
	}
}

func TestALinkKeepsItsOwnAddress(t *testing.T) {
	e := entry.Entry{Name: "Wiki", Kind: entry.KindURL, URL: "https://wiki.example/"}
	if r := NewRow(e, forward.Status{}); r.Opens != "https://wiki.example/" || r.Address != "https://wiki.example/" {
		t.Errorf("%q %q", r.Opens, r.Address)
	}
}
