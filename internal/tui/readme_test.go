package tui

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/readmeblock"
)

// sampleRows are generic dashboards: no real names or addresses.
func sampleRows() []menu.Row {
	return []menu.Row{
		{Name: "Grafana", Group: "Observability", Kind: "forward", Target: "monitoring/svc/grafana", RemotePort: "service", LocalPort: 3000,
			Opens: "grafana.localhost:3000/", Login: "admin, password from monitoring/grafana", Source: "service", Object: "grafana", Status: "up",
			Description: "Dashboards and alerts", Openable: true},
		{Name: "Prometheus", Group: "Observability", Kind: "forward", Target: "monitoring/svc/prometheus", RemotePort: "http",
			Opens: "localhost/", Source: "catalog", Description: "Metrics and queries", Openable: true},
		{Name: "Alertmanager", Group: "Observability", Kind: "forward", Target: "monitoring/svc/alertmanager", RemotePort: "http",
			Opens: "localhost/", Source: "catalog", Description: "Alert routing", Openable: true},
		{Name: "Argo CD", Group: "Platform", Kind: "url", Opens: "https://argocd.example.org", Source: "ingress", Description: "GitOps delivery", Openable: true},
		{Name: "Headlamp", Group: "Platform", Kind: "forward", Target: "headlamp/svc/headlamp", RemotePort: "http",
			Opens: "localhost/", Source: "catalog", Description: "Kubernetes web UI", Openable: true},
	}
}

// TestTheReadmeSampleScreenIsARealRender: the screen in the README is drawn by the view, so it cannot drift.
func TestTheReadmeSampleScreenIsARealRender(t *testing.T) {
	c := &fakeCtl{rows: sampleRows(), changes: make(chan struct{}, 1), noNotes: true,
		hdr: &Header{Context: "kind-deck-tutorial", Cluster: "https://127.0.0.1:38443", User: "dev", K8s: "v1.35.1"}}
	m := New(context.Background(), c).WithOptions(Options{Banner: true, Mouse: true, Version: "vX.Y.Z", Repository: "https://github.com/kubemoot/kubectl-deck"})
	m = sized(m, 140, 26)
	lines := strings.Split(viewText(m), "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	body := "```text\n" + strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n```"
	if err := readmeblock.Check("../../README.md", "sample", body, os.WriteFile); err != nil {
		t.Fatal(err)
	}
}
