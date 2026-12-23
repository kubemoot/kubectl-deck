package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// upHarness is a harness whose clipboard and browser must stay untouched.
func upHarness(t *testing.T) *harness {
	t.Helper()
	return newHarness(t, tagged()...)
}

// runUpUntil runs up, waits for the text on standard output, then ends the run as a signal does.
func runUpUntil(t *testing.T, h *harness, text string, args ...string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, args...) }()
	h.out.waitFor(text)
	cancel()
	return <-done
}

// refusingForwarder refuses the target it names and starts every other with the harness's handle.
type refusingForwarder struct {
	fakeForwarder
	bad string
}

func (f refusingForwarder) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	if spec.Target == f.bad {
		return nil, errors.New("boom")
	}
	return f.fakeForwarder.Start(ctx, spec)
}

func (h *harness) failTarget(target string) {
	real := h.app.newSession
	h.app.newSession = h.sessionWith(real, func(s *session.Session) {
		s.Forwarder = refusingForwarder{fakeForwarder: fakeForwarder{h: h.handle}, bad: target}
	})
}

func TestUpHoldsTheForwardsAndPrintsALinePerEntryThenReady(t *testing.T) {
	h := upHarness(t)
	if err := runUpUntil(t, h, "ready", "up", "--context", "c", "--tag", "lab"); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	want := "Grafana\thttp://grafana.localhost:3000\tup\nProxmox\thttps://pve.example:8006\tlink\nready\n"
	if out != want {
		t.Fatalf("%q", out)
	}
	if len(h.br.opened) != 0 {
		t.Fatalf("up opens no browser: %v", h.br.opened)
	}
}

func TestUpJSONIsOneObjectPerLine(t *testing.T) {
	h := upHarness(t)
	if err := runUpUntil(t, h, "ready", "up", "Grafana", "--context", "c", "-o", "json"); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(h.out.String()), "\n")
	var first, last upLine
	if len(lines) != 2 || json.Unmarshal([]byte(lines[0]), &first) != nil || json.Unmarshal([]byte(lines[1]), &last) != nil {
		t.Fatalf("%q", lines)
	}
	if first.State != upUp || first.Address == "" || last.State != upReady {
		t.Fatalf("%+v %+v", first, last)
	}
}

func TestUpSaysWhenAForwardChanges(t *testing.T) {
	h := upHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, "up", "Grafana", "--context", "c") }()
	h.out.waitFor("ready")
	h.handle.set(forward.Status{State: forward.Reconnecting, Reason: "pod replaced", LocalPort: 3000})
	h.errOut.waitFor("pod replaced")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestUpServesTheRestAndExitsOneWhenAForwardFails(t *testing.T) {
	es := tagged()
	es[1] = es[0]
	es[1].Name, es[1].Target = "Broken", "svc/broken"
	h := newHarness(t, es...)
	h.failTarget("svc/broken")
	err := runUpUntil(t, h, "ready", "up", "--context", "c", "--tag", "lab")
	if !errors.Is(err, errUpFailed) || exitStatus(err) != 1 {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(h.out.String(), "Broken\t-\tfailed: boom") || !strings.Contains(h.out.String(), "Grafana\thttp://") {
		t.Fatalf("%q", h.out.String())
	}
}

func TestUpEndsAtOnceWhenNothingStarted(t *testing.T) {
	h := upHarness(t)
	h.failTarget("svc/grafana")
	err := h.run(t, "up", "Grafana", "--context", "c")
	if !errors.Is(err, errUpFailed) {
		t.Fatalf("%v", err)
	}
}

func TestUpRefusals(t *testing.T) {
	for _, c := range []struct {
		args []string
		exit int
		says string
	}{
		{[]string{"up", "Grafana"}, exitUsage, "--context"},
		{[]string{"up", "--context", "c"}, exitUsage, "entry name"},
		{[]string{"up", "--context", "c", "--tag", "Bad"}, exitUsage, "tag"},
		{[]string{"up", "Grafana", "--context", "c", "-o", "wide"}, exitUsage, "--output"},
		{[]string{"up", "Grafana", "--context", "c", "--nope"}, exitUsage, "nope"},
		{[]string{"up", "nothing", "--context", "c"}, exitNotFound, "nothing"},
		{[]string{"up", "--context", "c", "--tag", "prod"}, exitNotFound, "prod"},
		{[]string{"up", "Grafana", "nothing", "--context", "c"}, exitNotFound, "nothing"},
	} {
		h := upHarness(t)
		err := h.run(t, c.args...)
		if err == nil || exitStatus(err) != c.exit || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%v: %v", c.args, err)
		}
		if h.out.String() != "" {
			t.Errorf("%v printed %q", c.args, h.out.String())
		}
	}
}

func TestUpThatIsToldToEndStopsItsForwardsAndSaysSo(t *testing.T) {
	h := upHarness(t)
	h.app.terminated = func() bool { return true }
	if err := runUpUntil(t, h, "ready", "up", "Grafana", "--context", "c"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "kubectl deck stop") && !strings.Contains(h.errOut.String(), "stopped") {
		t.Fatalf("%q", h.errOut.String())
	}
}
