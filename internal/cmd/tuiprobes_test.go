package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

func TestTheControllerReadsThePodsOfAForwardRowForThePane(t *testing.T) {
	c := probeSession(t, unreadyAPI(true), apiForward())
	var reader tui.ProbeReader = c
	lines, err := reader.Probes(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{"pods: 0 of 1 ready", "pod api-1: started unknown, not ready", "readiness: none", probeMessage} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in:\n%s", want, got)
		}
	}
}

func TestTheControllerRefusesAPaneReadForARowThatIsNotAForwardOrIsMissing(t *testing.T) {
	url := entry.Entry{Name: "Docs", Kind: entry.KindURL, URL: "https://example.com"}
	c := probeSession(t, replicaFleet(), url)
	if _, err := c.Probes(context.Background(), 0); err == nil {
		t.Fatal("a link has no pods")
	}
	if _, err := c.Probes(context.Background(), 9); err == nil {
		t.Fatal("no row 9")
	}
	missing := probeSession(t, nil, entry.Entry{Name: "Gone", Kind: entry.KindForward, Namespace: nsApps, Target: "svc/none", RemotePort: "80"})
	if _, err := missing.Probes(context.Background(), 0); err == nil || err.Error() == "" {
		t.Fatalf("a missing Service is told in words: %v", err)
	}
}
