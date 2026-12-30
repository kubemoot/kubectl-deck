package cmd

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func TestUpOnFirstUseSaysEachForwardWaits(t *testing.T) {
	h := upHarness(t)
	h.handle.status = forward.Status{State: forward.Waiting, LocalPort: 3000}
	fw := &recordingForwarder{fakeForwarder: fakeForwarder{h: h.handle}}
	build := h.app.newSession
	h.app.newSession = h.sessionWith(build, func(s *session.Session) { s.Forwarder = fw })
	if err := runUpUntil(t, h, "up", "Grafana", "--context", "c", "--on-first-use"); err != nil {
		t.Fatal(err)
	}
	if out := h.out.String(); !strings.Contains(out, "waiting for first use") {
		t.Fatalf("%q", out)
	}
	if len(fw.specs) != 1 || !fw.specs[0].OnFirstUse {
		t.Fatalf("%+v", fw.specs)
	}
}

type recordingForwarder struct {
	fakeForwarder
	specs []forward.Spec
}

func (f *recordingForwarder) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	f.specs = append(f.specs, spec)
	return f.fakeForwarder.Start(ctx, spec)
}

func TestStatusSaysTheStateOfAForwardAnotherDeckHolds(t *testing.T) {
	for _, format := range []string{outputText, outputJSON} {
		h := statusHarness(t, statusCluster(true))
		var holder lock.Info
		h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
			m, err := s.Load(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			e, err := find(m.Entries, "Grafana", "")
			if err != nil {
				t.Fatal(err)
			}
			held, err := s.Locks.Acquire(lock.Key{Cluster: s.Current().Identity, Namespace: e.Namespace, Target: e.Target,
				RemotePort: string(e.RemotePort), LocalPort: e.LocalPort}, lock.Info{PID: os.Getpid(), LocalPort: 3999, State: lock.StateLost, Reason: "no answer"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(held.Release)
			holder, _ = s.Holder(e)
		})
		if err := h.run(t, "status", "Grafana", "-n", "mon", "-o", format); err != nil {
			t.Fatal(err)
		}
		if holder.State != lock.StateLost {
			t.Fatalf("holder %+v", holder)
		}
		checkStatusForward(t, format, h.out.String())
	}
}

func checkStatusForward(t *testing.T, format, out string) {
	t.Helper()
	if format == outputText {
		if !strings.Contains(out, "forward: lost on local port 3999") || !strings.Contains(out, "no answer") {
			t.Errorf("%q", out)
		}
		return
	}
	var got statusJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.Forward == nil || got.Forward.State != lock.StateLost {
		t.Errorf("%v %q", err, out)
	}
}
