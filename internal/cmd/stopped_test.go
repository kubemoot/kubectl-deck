package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
)

const saidStopped = "Grafana stopped by another terminal"

// askElsewhere waits for the one forward of the harness and asks for it to stop, as another terminal's stop does.
func askElsewhere(t *testing.T, h *harness) {
	t.Helper()
	locks := lock.Store{Dir: h.dir + "/run"}
	records := locks.List(context.Background())
	if len(records) != 1 {
		t.Fatalf("%+v", records)
	}
	got := stopper.Stopper{Locks: locks, Wait: 10 * time.Second, Poll: time.Millisecond}.Ask(context.Background(), records)
	if got[0].Outcome != stopper.Stopped {
		t.Fatalf("%+v", got)
	}
}

func TestUpAndOpenSayTheirForwardWasStoppedElsewhereAndEnd(t *testing.T) {
	cases := map[string]struct {
		args  []string
		ready func(*harness)
	}{
		"up":   {[]string{"up", "Grafana", "--context", "c"}, func(h *harness) { h.out.waitFor("ready") }},
		"open": {[]string{"open", "Grafana", "--forward", "--no-browser"}, func(h *harness) { h.errOut.waitFor("press Ctrl-C") }},
	}
	for name, c := range cases {
		h := upHarness(t)
		done := make(chan error, 1)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		go func() { done <- h.runCtx(ctx, t, c.args...) }()
		c.ready(h)
		askElsewhere(t, h)
		if err := <-done; err != nil || ctx.Err() != nil || !strings.Contains(h.errOut.String(), saidStopped) {
			t.Errorf("%s: %v %q", name, err, h.errOut)
		}
		if strings.Contains(h.errOut.String(), "Grafana: forward") {
			t.Errorf("%s: a state was said for the stopped forward: %q", name, h.errOut)
		}
	}
}
