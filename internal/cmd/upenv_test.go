package cmd

import (
	"context"
	"strings"
	"syscall"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const envFlag = "-o=env"

// runEnvUntil runs up -o env until the ready line, then ends it.
func runEnvUntil(t *testing.T, h *harness, args ...string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, args...) }()
	h.out.waitFor(envReady)
	cancel()
	return <-done
}

func TestUpEnvPrintsAURLPerForwardThenReady(t *testing.T) {
	entries := tagged()
	entries[0].Name, entries[0].Path = "argo-cd.web", "/"
	h := newHarness(t, entries...)
	if err := runEnvUntil(t, h, upVerb, "--tag", "lab", ctxFlag, "c", envFlag); err != nil {
		t.Fatal(err)
	}
	want := "DECK_ARGO_CD_WEB_URL=http://argo-cd-web.localhost:3000\n" + envReady + "\n"
	if h.out.String() != want {
		t.Fatalf("%q", h.out.String())
	}
}

func TestUpEnvEndsWithNoReadyLineWhenAnEntryFails(t *testing.T) {
	h := newHarness(t, sample()...)
	h.app.appAnswers = func(context.Context, string) (int, error) { return 0, syscall.ECONNREFUSED }
	err := h.run(t, upVerb, grafana, ctxFlag, "c", envFlag, "--wait-timeout", shortTO)
	if exitStatus(err) != 1 || h.out.String() != "" || !strings.Contains(h.errOut.String(), "connection refused") {
		t.Fatalf("%v %q %q", err, h.out.String(), h.errOut.String())
	}
}

func TestUpEnvRefusesACommandAndNamesThatClash(t *testing.T) {
	h := newHarness(t, sample()...)
	if err := h.run(t, upVerb, grafana, ctxFlag, "c", envFlag, "--", "true"); exitStatus(err) != exitUsage {
		t.Fatalf("%v", err)
	}
	clash := func(name string) entry.Entry {
		e := sample()[0]
		e.Name = name
		return e
	}
	h = newHarness(t, clash("a-b"), clash("a b"))
	if err := h.run(t, upVerb, "a-b", "a b", ctxFlag, "c", envFlag); exitStatus(err) != exitUsage {
		t.Fatalf("%v", err)
	}
}

func TestOnlyForwardsThatHaveAnAddressWriteAVariable(t *testing.T) {
	var out strings.Builder
	for _, state := range []string{upUp, upReused, string(upWaiting), upLink, upFailed, upSkipped} {
		if err := writeEnvLine(&out, upLine{Name: "x y", Address: "http://x.localhost:1/ui/", State: state}); err != nil {
			t.Fatal(err)
		}
	}
	if want := strings.Repeat("DECK_X_Y_URL=http://x.localhost:1/ui/\n", 3); out.String() != want {
		t.Fatalf("%q", out.String())
	}
}
