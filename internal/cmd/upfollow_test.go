package cmd

import (
	"context"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

// slowListener is a forwarder whose forward comes up after a moment and then answers on its port, so a second deck that
// wakes with the first finds the lock held and nothing answering yet.
type slowListener struct{}

type listening struct {
	*fakeHandle
	l net.Listener
}

func (h listening) Stop() {
	_ = h.l.Close()
	h.fakeHandle.Stop()
}

func (slowListener) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	time.Sleep(200 * time.Millisecond) // the window under test: locked, not yet serving
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(spec.LocalPort))
	if err != nil {
		return nil, err
	}
	h := &fakeHandle{updates: make(chan forward.Status, 4), done: make(chan struct{})}
	h.set(forward.Status{State: forward.Up, LocalPort: l.Addr().(*net.TCPAddr).Port})
	return listening{h, l}, nil
}

type follower struct {
	h      *harness
	done   chan error
	cancel context.CancelFunc
}

func twoFollowers(t *testing.T) (followers [2]follower, goes func()) {
	t.Helper()
	var shared string
	for i := range followers {
		h := upHarness(t)
		if i == 0 {
			shared = h.dir
			_, goes = otherDeck(t, h)
		}
		h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) {
			s.Forwarder, s.Locks = slowListener{}, lock.Store{Dir: shared + "/run"}
		})
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		f := follower{h: h, done: make(chan error, 1), cancel: cancel}
		go func() { f.done <- f.h.runCtx(ctx, t, "up", "Grafana", "--context", "c") }()
		h.out.waitFor("ready")
		followers[i] = f
	}
	return followers, goes
}

// winner waits for one of the two to take the forward over and gives the winner's and the loser's positions.
func winner(t *testing.T, followers [2]follower) (won, lost int) {
	t.Helper()
	for deadline := time.After(10 * time.Second); ; {
		for i, f := range followers {
			if strings.Contains(f.h.errOut.String(), "took over the forward at") {
				return i, 1 - i
			}
		}
		select {
		case <-deadline:
			t.Fatal("neither took over")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestOfTwoFollowersOneTakesOverAndTheOtherSaysSoAndFollowsIt(t *testing.T) {
	followers, goes := twoFollowers(t)
	goes()
	won, lost := winner(t, followers)
	loser := followers[lost]
	loser.h.errOut.waitFor("another deck holds it now, at http://")
	followers[won].cancel()
	if err := <-followers[won].done; err != nil {
		t.Fatal(err)
	}
	loser.h.errOut.waitFor("took over the forward at")
	loser.cancel()
	if err := <-loser.done; err != nil {
		t.Fatal(err)
	}
}

// A winner can take the lock again before a waiting deck wakes on it, so the new holder has to be seen from its record
// while the lock is never seen free.
func TestAFollowerSeesANewHolderWhoseLockItNeverSawFree(t *testing.T) {
	h := upHarness(t)
	e := tagged()[0]
	key := lock.Key{Cluster: fakeIdentity, Namespace: e.Namespace, Target: e.Target, RemotePort: string(e.RemotePort), LocalPort: e.LocalPort}
	first, second := listenPort(t), listenPort(t)
	held, err := (lock.Store{Dir: h.dir + "/run"}).Acquire(key, lock.Info{LocalPort: first, Started: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- h.runCtx(ctx, t, "up", "Grafana", "--context", "c") }()
	h.out.waitFor("ready")
	if err := held.Update(lock.Info{LocalPort: second, Started: time.Now()}); err != nil {
		t.Fatal(err)
	}
	h.errOut.waitFor("another deck holds it now, at http://grafana.localhost:" + strconv.Itoa(second))
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func listenPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}
