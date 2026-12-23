package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

func replicaController(t *testing.T) (*controller, *specForwarder, *harness) {
	t.Helper()
	api := entry.Entry{Name: "API", Kind: entry.KindForward, Namespace: nsApps, Target: "app=api", RemotePort: "http", Path: "/"}
	h, fwd := resourceHarness(t, nsApps, replicaFleet(), api)
	return editController(t, h, func(string) string { return "" }), fwd, h
}

func TestTheControllerListsThePodsOfAForwardItRunsAndMarksTheOneInUse(t *testing.T) {
	c, _, h := replicaController(t)
	if _, err := c.Replicas(context.Background(), 0); !errors.Is(err, session.ErrNotRunningHere) {
		t.Fatalf("a forward that is not up has no pod to change: %v", err)
	}
	if _, err := c.Open(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	h.handle.set(forward.Status{State: forward.Up, LocalPort: 3000, Pod: podReady1})
	got, err := c.Replicas(context.Background(), 0)
	if err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	checkChoices(t, got)
	if _, err := c.Replicas(context.Background(), 9); err == nil {
		t.Fatal("no row 9")
	}
}

// checkChoices says the three pods of the fleet show as the chooser needs them.
func checkChoices(t *testing.T, got []tui.ReplicaChoice) {
	t.Helper()
	if !got[0].Current || got[1].Current || !got[0].Ready || got[1].Ready || got[0].Node != "node-1" || got[0].Age != "3h" {
		t.Fatalf("%+v", got)
	}
	if !strings.Contains(got[1].Note, "not Ready") || !strings.Contains(got[2].Note, "cannot be forwarded") {
		t.Fatalf("%+v", got)
	}
}

func TestTheControllerMovesTheForwardToAPodOfTheWorkloadOnly(t *testing.T) {
	c, fwd, h := replicaController(t)
	if _, err := c.Open(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	h.handle.set(forward.Status{State: forward.Up, LocalPort: 3000, Pod: podReady1})
	text, err := c.UsePod(context.Background(), 0, podLoose2)
	if err != nil || !strings.Contains(text, "API now goes to pod api-2") || !strings.Contains(text, "not Ready") {
		t.Fatalf("%q %v", text, err)
	}
	if spec := fwd.last(); spec.Pod != podLoose2 || spec.LocalPort != 3000 {
		t.Fatalf("%+v", spec)
	}
	if _, err := c.UsePod(context.Background(), 5, podReady1); err == nil {
		t.Fatal("no row 5")
	}
}

func TestTheControllerRefusesAPodOfAnotherAppAndAPendingPodAndStartsNothing(t *testing.T) {
	c, fwd, h := replicaController(t)
	if _, err := c.Open(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	h.handle.set(forward.Status{State: forward.Up, LocalPort: 3000, Pod: podReady1})
	before := len(fwd.specs)
	for pod, want := range map[string]string{"web-1": "is not a pod of", podWait3: "not running"} {
		if _, err := c.UsePod(context.Background(), 0, pod); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", pod, err)
		}
	}
	if len(fwd.specs) != before {
		t.Fatalf("nothing starts: %d", len(fwd.specs)-before)
	}
}
