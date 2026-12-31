package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func TestUpWithACommandStartsAnOnFirstUseForwardNowAndSaysSo(t *testing.T) {
	for _, flag := range []bool{true, false} {
		h := upHarness(t)
		fw := &recordingForwarder{fakeForwarder: fakeForwarder{h: h.handle}}
		h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Forwarder = fw })
		t.Setenv(childEnv, "report")
		args := []string{"Grafana", "--", os.Args[0]}
		if flag {
			args = append([]string{"--on-first-use"}, args...)
		}
		if err := upWith(t, h, args...); err != nil {
			t.Fatal(err)
		}
		// The command's address is the final one: nothing is left to start that could change it.
		if !strings.Contains(h.out.String(), "DECK_GRAFANA_URL=http://grafana.localhost:3000\n") || strings.Contains(h.errOut.String(), "address changed") {
			t.Errorf("out %q err %q", h.out, h.errOut)
		}
		if len(fw.specs) != 1 || fw.specs[0].OnFirstUse || fw.specs[0].Fallback != nil {
			t.Fatalf("%+v", fw.specs)
		}
		if said := strings.Contains(h.errOut.String(), "not on its first use"); said != flag {
			t.Errorf("--on-first-use %v: %q", flag, h.errOut)
		}
	}
}

// endingForwarder is told to end while its forward starts.
type endingForwarder struct {
	fakeForwarder
	end context.CancelFunc
}

func (f endingForwarder) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	f.end()
	return f.fakeForwarder.Start(ctx, spec)
}

func TestUpToldToEndBeforeTheCommandStartsExits130(t *testing.T) {
	h := upHarness(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
		s.Forwarder = endingForwarder{fakeForwarder: fakeForwarder{h: h.handle}, end: cancel}
	})
	t.Setenv(childEnv, "report")
	err := h.runCtx(ctx, t, "up", "Grafana", "--context", "c", "--", os.Args[0])
	if exitStatus(err) != exitInterrupted || h.out.String() != "" {
		t.Fatalf("%v: %q", err, h.out)
	}
}

func TestUpWithACommandSaysATakeOverFailedAndTheCommandGoesOn(t *testing.T) {
	h := upHarness(t)
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
		s.Forwarder = portForwarder{h: h.handle, fail: errors.New("no way through")}
		s.PortFree = func(int) bool { return true }
	})
	_, goes := otherDeck(t, h)
	t.Setenv(childEnv, "wait")
	in, feed := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- h.runIn(t, in, "up", "Grafana", "--context", "c", "--", os.Args[0]) }()
	h.out.waitFor("child-ready")
	goes()
	h.errOut.waitFor("no way through")
	_, _ = feed.Write([]byte("end\n"))
	_ = feed.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTheWatchGoesOnAfterAFailureThatIsAllowedTo(t *testing.T) {
	h := upHarness(t)
	s, err := h.app.newSession(context.Background(), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	entries := tagged()[:1]
	f := &following{events: make(chan upEvent), held: map[int]bool{0: true}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out strings.Builder
	var failures []string
	done := make(chan error, 1)
	go func() {
		done <- watchUp(ctx, upWatch{w: &out, s: s, entries: entries, last: make([]forward.Status, 1), f: f, failed: func(err error) error {
			failures = append(failures, err.Error())
			return nil
		}})
	}()
	f.events <- upEvent{group: []int{0}, err: errors.New("first")}
	f.events <- upEvent{group: []int{0}, words: "still watched"}
	cancel()
	if err := <-done; err != nil || len(failures) != 1 || !strings.Contains(out.String(), "still watched") {
		t.Fatalf("%v %v %q", err, failures, out.String())
	}
}
