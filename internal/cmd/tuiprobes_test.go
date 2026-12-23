package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

func TestTheControllerReadsThePodsOfAForwardRowForThePane(t *testing.T) {
	c := probeSession(t, unreadyAPI(true), apiForward())
	var reader tui.ProbeReader = c
	report, err := reader.Probes(context.Background(), 0, c.Rows()[0])
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(report.Lines, "\n")
	for _, want := range []string{"pods: 0 of 1 ready", "pod api-1: started unknown, not ready", "readiness: none", probeMessage} {
		if !strings.Contains(got, want) {
			t.Errorf("lacks %q in:\n%s", want, got)
		}
	}
}

func TestTheControllerRefusesAPaneReadForARowThatIsNotAForwardOrIsMissing(t *testing.T) {
	url := entry.Entry{Name: "Docs", Kind: entry.KindURL, URL: "https://example.com"}
	c := probeSession(t, replicaFleet(), url)
	if _, err := c.Probes(context.Background(), 0, c.Rows()[0]); err == nil {
		t.Fatal("a link has no pods")
	}
	if _, err := c.Probes(context.Background(), 9, menu.Row{}); err == nil {
		t.Fatal("no row 9")
	}
	missing := probeSession(t, nil, entry.Entry{Name: "Gone", Kind: entry.KindForward, Namespace: nsApps, Target: "svc/none", RemotePort: "80"})
	if _, err := missing.Probes(context.Background(), 0, missing.Rows()[0]); err == nil || err.Error() == "" {
		t.Fatalf("a missing Service is told in words: %v", err)
	}
}

func TestTheControllerAnswersRowMovedWhenTheRowAtTheIndexIsAnotherEntry(t *testing.T) {
	other := entry.Entry{Name: "Other", Kind: entry.KindForward, Namespace: nsApps, Target: "svc/none", RemotePort: "80"}
	c := probeSession(t, unreadyAPI(true), apiForward(), other)
	rows := c.Rows()
	if _, err := c.Probes(context.Background(), 0, rows[1]); !errors.Is(err, tui.ErrRowMoved) {
		t.Fatalf("a reorder must not paint another entry's pods: %v", err)
	}
	if _, err := c.Probes(context.Background(), 0, rows[0]); err != nil {
		t.Fatalf("the row the pane meant is read: %v", err)
	}
}
