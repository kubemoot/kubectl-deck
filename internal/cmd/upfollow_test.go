package cmd

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// otherDeck holds Grafana's forward as another process would, listening on a port; the result lets go of both.
func otherDeck(t *testing.T, h *harness) (port int, goes func()) {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port = l.Addr().(*net.TCPAddr).Port
	e := tagged()[0]
	key := lock.Key{Cluster: fakeIdentity, Namespace: e.Namespace, Target: e.Target, RemotePort: string(e.RemotePort), LocalPort: e.LocalPort}
	held, err := (lock.Store{Dir: h.dir + "/run"}).Acquire(key, lock.Info{LocalPort: port, Namespace: e.Namespace, Target: e.Target})
	if err != nil {
		t.Fatal(err)
	}
	var gone atomic.Bool
	goes = func() {
		if gone.CompareAndSwap(false, true) {
			_ = l.Close()
			held.Release()
		}
	}
	t.Cleanup(goes)
	return port, goes
}

// portForwarder answers up on the port asked for, or fails as told.
type portForwarder struct {
	h    *fakeHandle
	fail error
	got  *atomic.Int64
}

func (f portForwarder) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	f.got.Store(int64(spec.LocalPort))
	if f.fail != nil {
		return nil, f.fail
	}
	f.h.set(forward.Status{State: forward.Up, LocalPort: spec.LocalPort})
	return f.h, nil
}

func followingUp(t *testing.T, fail error) (h *harness, port int, goes func(), asked *atomic.Int64, done chan error, cancel context.CancelFunc) {
	t.Helper()
	h = upHarness(t)
	asked = &atomic.Int64{}
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
		s.Forwarder = portForwarder{h: h.handle, fail: fail, got: asked}
		s.PortFree = func(int) bool { return true }
	})
	port, goes = otherDeck(t, h)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done = make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, "up", "Grafana", "--context", "c") }()
	h.out.waitFor("ready")
	if !strings.Contains(h.out.String(), upReused) {
		t.Fatalf("%q", h.out)
	}
	return h, port, goes, asked, done, cancel
}

func TestUpTakesOverAForwardWhoseHolderGoesAway(t *testing.T) {
	h, port, goes, asked, done, cancel := followingUp(t, nil)
	goes()
	h.errOut.waitFor("took over the forward at")
	if got := int(asked.Load()); got != port {
		t.Errorf("port %d, the holder used %d", got, port)
	}
	if n := strings.Count(h.errOut.String(), "Grafana:"); n != 1 {
		t.Errorf("one line about it: %q", h.errOut)
	}
	h.handle.set(forward.Status{State: forward.Reconnecting, Reason: "pod replaced", LocalPort: port})
	h.errOut.waitFor("pod replaced")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestUpThatCannotTakeOverSaysWhyAndExitsOne(t *testing.T) {
	_, _, goes, _, done, _ := followingUp(t, errors.New("no way through"))
	goes()
	err := <-done
	if err == nil || exitStatus(err) != 1 || !strings.Contains(err.Error(), "Grafana: the deck that held it is gone") || !strings.Contains(err.Error(), "no way through") {
		t.Fatalf("%v", err)
	}
}

func TestUpFollowingAnotherDeckEndsCleanly(t *testing.T) {
	h, _, _, asked, done, cancel := followingUp(t, nil)
	cancel()
	if err := <-done; err != nil || asked.Load() != 0 {
		t.Fatalf("%v %d %q", err, asked.Load(), h.errOut)
	}
}
