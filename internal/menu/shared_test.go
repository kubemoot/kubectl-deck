package menu

import (
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func TestSourceDetailNamesTheObjectNotTheNameShown(t *testing.T) {
	r := NewRow(entry.Entry{Name: "Team Metrics", Object: "kube-prometheus-stack-prometheus", Source: entry.SourceService}, forward.Status{})
	if got := r.SourceDetail(); got != "annotation on Service kube-prometheus-stack-prometheus" {
		t.Fatal(got)
	}
	if got := NewRow(entry.Entry{Name: "x", Source: entry.SourceService}, forward.Status{}).SourceDetail(); got != "annotation" {
		t.Fatal(got)
	}
}
