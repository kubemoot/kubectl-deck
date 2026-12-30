package forward

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// errDown is what a call gets when the cluster does not answer: a refused dial.
var errDown = &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}

// link is a fake cluster connection a test cuts and restores. While it is cut every call and every watch open fails.
type link struct {
	mu      sync.Mutex
	down    bool
	gets    int
	watches []*watch.RaceFreeFakeWatcher
	opened  chan struct{}
}

func newLink(cs *fake.Clientset) *link {
	l := &link{opened: make(chan struct{}, 64)}
	cs.PrependReactor("*", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if a.GetVerb() == "get" && a.GetResource().Resource == "services" {
			l.gets++
		}
		if l.down {
			return true, nil, errDown
		}
		return false, nil, nil
	})
	cs.PrependWatchReactor("*", func(k8stesting.Action) (bool, watch.Interface, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.down {
			return true, nil, errDown
		}
		w := watch.NewRaceFreeFake()
		l.watches = append(l.watches, w)
		select {
		case l.opened <- struct{}{}:
		default:
		}
		return true, w, nil
	})
	return l
}

func (l *link) set(down bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.down = down
}

func (l *link) reads() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.gets
}

// closeWatches ends every open watch, so each is opened again.
func (l *link) closeWatches() {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, w := range l.watches {
		w.Stop()
	}
	l.watches = nil
}

// event delivers one change on every open watch.
func (l *link) event() {
	l.mu.Lock()
	all := append([]*watch.RaceFreeFakeWatcher(nil), l.watches...)
	l.mu.Unlock()
	for _, w := range all {
		w.Modify(service())
	}
}

// Forward dials through the link: while it is cut the forward cannot start.
type cutBackend struct {
	Backend
	link *link
}

func (b cutBackend) Forward(ctx context.Context, ns, pod string, local, remote int, ready func(int)) error {
	b.link.mu.Lock()
	down := b.link.down
	b.link.mu.Unlock()
	if down {
		return errDown
	}
	return b.Backend.Forward(ctx, ns, pod, local, remote, ready)
}

// signals is a Signals a test fires.
type signals struct {
	ch      chan struct{}
	stopped chan struct{}
}

func newSignals() *signals {
	return &signals{ch: make(chan struct{}, 1), stopped: make(chan struct{})}
}

func (s *signals) Subscribe() (<-chan struct{}, func()) {
	return s.ch, func() { close(s.stopped) }
}

type rig struct {
	h    Handle
	be   *fakeBackend
	link *link
	sig  *signals
	port int
	// lost is the state the forward reported when it first found the cluster not answering.
	lost Status
}

// lostRig is a forward that was up, whose connection ended while the cluster did not answer.
func lostRig(t *testing.T, whileUp ...func(port int)) rig {
	t.Helper()
	cs := fake.NewClientset(service(httpPort()), slice("a", "http", 3000, endpoint{pod: "g-1", ready: yes()}))
	l, sig, be := newLink(cs), newSignals(), newFakeBackend()
	c := &Client{Kubernetes: cs, Backend: cutBackend{be, l}, RetryDelay: time.Millisecond, Events: sig}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	up := waitFor(t, h, "up", upOn("g-1"))
	for _, f := range whileUp {
		f(up.LocalPort)
	}
	l.set(true)
	l.closeWatches()
	be.kill <- errors.New("lost connection to pod")
	lost := waitFor(t, h, "lost and unreachable", unreachable)
	drain(h) // the states on the way here are not the ones the test waits for next
	return rig{h: h, be: be, link: l, sig: sig, port: up.LocalPort, lost: lost}
}

func drain(h Handle) {
	for {
		select {
		case <-h.Updates():
		default:
			return
		}
	}
}

func unreachable(s Status) bool { return s.State == Lost && s.Unreachable }

func (r rig) upAgain(t *testing.T) {
	t.Helper()
	got := waitFor(t, r.h, "up again", upOn("g-1"))
	if got.LocalPort != r.port || got.Unreachable {
		t.Fatalf("came back as %+v, want port %d", got, r.port)
	}
	calls := r.be.Calls()
	if last := calls[len(calls)-1]; last.Local != r.port {
		t.Fatalf("forwarded on %d, want %d", last.Local, r.port)
	}
}

func TestADroppedForwardIsLostWithTheReasonWhileTheClusterDoesNotAnswer(t *testing.T) {
	r := lostRig(t)
	if st := r.lost; !strings.Contains(st.Reason, "connection refused") || st.LocalPort != r.port {
		t.Fatalf("status = %+v", st)
	}
}

func TestAWakeMakesADroppedForwardLookAndStayLostWhileNothingAnswers(t *testing.T) {
	r := lostRig(t)
	before := r.link.reads()
	r.sig.ch <- struct{}{}
	waitFor(t, r.h, "checking", func(s Status) bool { return s.State == Reconnecting })
	// A look that news from the start of the watches asked for may still be ending, so wait for one that read.
	waitFor(t, r.h, "lost again after a look", func(s Status) bool { return unreachable(s) && r.link.reads() > before })
}

func TestADormantForwardLooksOnlyWhenThereIsNews(t *testing.T) {
	r := &run{dormant: true, updates: make(chan Status, updateBuffer), wake: make(chan struct{}, 1)}
	if _, ok := r.beginCheck(); ok {
		t.Fatal("looked with no news")
	}
	r.news()
	if _, ok := r.beginCheck(); !ok || r.status.State != Reconnecting {
		t.Fatalf("news made no look; status %+v", r.status)
	}
	r.dormant = true
	if _, ok := r.beginCheck(); ok {
		t.Fatal("one piece of news made two looks")
	}
}

func TestAWakeBringsADroppedForwardBackOnTheSamePort(t *testing.T) {
	r := lostRig(t)
	r.link.set(false)
	r.sig.ch <- struct{}{}
	r.upAgain(t)
}

func TestAPodWatchThatOpensAgainBringsADroppedForwardBack(t *testing.T) {
	r := lostRig(t)
	r.link.set(false)
	r.upAgain(t)
}

func TestAPodWatchEventMakesADroppedForwardLook(t *testing.T) {
	r := lostRig(t)
	// The watches open again while the calls still fail, then one change arrives once they work.
	r.link.set(false)
	<-r.link.opened
	r.link.event()
	r.upAgain(t)
}

func TestAProgramThatTookThePortKeepsTheForwardLostAndIsNamed(t *testing.T) {
	r := lostRig(t, func(port int) {
		other, err := loopback.Listen(port)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = other.Close() })
	})
	r.link.set(false)
	r.sig.ch <- struct{}{}
	got := waitFor(t, r.h, "port in use", func(s Status) bool { return s.State == Lost && !s.Unreachable })
	if !strings.Contains(got.Reason, ErrPortInUse.Error()) || !strings.Contains(got.Reason, loopback.Display(r.port)) {
		t.Fatalf("reason = %q", got.Reason)
	}
}

func TestStoppingADroppedForwardEndsItAndUnsubscribes(t *testing.T) {
	r := lostRig(t)
	r.h.Stop()
	<-r.sig.stopped
	if st := r.h.Status(); st.State != Stopped {
		t.Fatalf("status = %+v", st)
	}
}

func TestAForwardWhosePodWentAwayIsNotDormant(t *testing.T) {
	cs := fake.NewClientset(service(httpPort()), slice("a", "http", 3000, endpoint{pod: "g-1", ready: no()}))
	h := start(t, cs, newFakeBackend(), svcSpec())
	got := waitFor(t, h, "waiting for a pod", func(s Status) bool { return s.Reason == ReasonNoReadyPod })
	if got.State != Reconnecting || got.Unreachable {
		t.Fatalf("status = %+v", got)
	}
}

func TestOnlyADroppedForwardThatGotNoAnswerGoesDormant(t *testing.T) {
	for name, tc := range map[string]struct {
		dropped bool
		err     error
		want    bool
	}{
		"dropped and unreachable": {true, errDown, true},
		"never up":                {false, errDown, false},
		"the server answered":     {true, errors.New("boom"), false},
		"no error":                {true, nil, false},
	} {
		r := &run{dropped: tc.dropped, updates: make(chan Status, updateBuffer)}
		if got := r.cannotReach(tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
