package config

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func TestAnOverrideSetsWhenADiscoveredForwardStarts(t *testing.T) {
	found := entry.Entry{Name: "Grafana", Key: "Grafana", Kind: entry.KindForward, Namespace: "mon", Target: "svc/g", RemotePort: "80"}
	if e := mergeOneFrom(t, found, entry.Override{Name: "Grafana", Start: entry.StartOnFirstUse}); e.Start != entry.StartOnFirstUse {
		t.Errorf("start %q", e.Start)
	}
	found.Start = entry.StartOnFirstUse
	if e := mergeOneFrom(t, found, entry.Override{Name: "Grafana", Group: "Mine"}); e.Start != entry.StartOnFirstUse {
		t.Errorf("an override that says nothing of start keeps it: %q", e.Start)
	}
}
