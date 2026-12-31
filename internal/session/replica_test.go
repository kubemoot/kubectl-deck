package session

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

const (
	replicaPort = 3000
	podOld      = "grafana-aaa"
	podNew      = "grafana-bbb"
)

// queueForwarder gives a new handle on each Start, in order, and keeps the specs it was started with.
type queueForwarder struct {
	mu      sync.Mutex
	starts  []forward.Spec
	handles []*fakeHandle
}

func (q *queueForwarder) Start(_ context.Context, spec forward.Spec) (forward.Handle, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.starts = append(q.starts, spec)
	h := q.handles[len(q.starts)-1]
	return h, nil
}

func (q *queueForwarder) specs() []forward.Spec {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]forward.Spec(nil), q.starts...)
}

func handleOn(state forward.State, pod, reason string) *fakeHandle {
	h := &fakeHandle{
		updates: make(chan forward.Status, 4), done: make(chan struct{}),
		status: forward.Status{State: state, Pod: pod, LocalPort: replicaPort, Reason: reason},
	}
	if state != forward.Up {
		h.updates <- h.status // the forwarder reports a state that is not up as an update
	}
	return h
}

func queued(r *rig, hs ...*fakeHandle) *queueForwarder {
	q := &queueForwarder{handles: hs}
	r.s.Forwarder = q
	return q
}

func TestOpeningAnEntryWithAPodStartsTheForwardPinnedToItWithTheEntrysOwnLock(t *testing.T) {
	r := newRig(t)
	q := queued(r, handleOn(forward.Up, podOld, ""))
	e := fwdEntry()
	e.Pod = podOld
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if specs := q.specs(); len(specs) != 1 || specs[0].Pod != podOld || specs[0].Target != "svc/grafana" {
		t.Fatalf("%+v", specs)
	}
	plain := fwdEntry()
	if got := r.s.Status(plain); got.Pod != podOld {
		t.Fatalf("the forward is the entry's own, whatever pod it uses: %+v", got)
	}
	if !r.s.HoldsForward(plain) || r.s.ForwardPod(plain) != podOld {
		t.Fatal("this deck holds it")
	}
}

func TestAPodChosenHereIsRefusedWhenAnotherTerminalHoldsTheForward(t *testing.T) {
	r := newRig(t)
	q := queued(r, handleOn(forward.Up, podOld, ""))
	port := answering(t)
	held, err := r.s.Locks.Acquire(forwardKey(identity, fwdEntry()), lock.Info{PID: 4312, LocalPort: port, Entry: "grafana", Terminal: "other"})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	e := fwdEntry()
	e.Pod = podOld
	if _, err := r.s.Open(context.Background(), e); !errors.Is(err, ErrPodElsewhere) {
		t.Fatalf("%v", err)
	}
	if len(q.specs()) != 0 {
		t.Fatal("nothing starts")
	}
	if err := r.s.CanUsePod(context.Background(), fwdEntry()); !errors.Is(err, ErrPodElsewhere) {
		t.Fatalf("%v", err)
	}
	if err := r.s.UsePod(context.Background(), fwdEntry(), podNew); !errors.Is(err, ErrPodElsewhere) {
		t.Fatalf("%v", err)
	}
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatalf("with no pod chosen the forward of the other terminal is reused as before: %v", err)
	}
}

func TestUsePodMovesThisTerminalsForwardOnTheSameLocalPortAndLock(t *testing.T) {
	r := newRig(t)
	first, second := handleOn(forward.Up, podOld, ""), handleOn(forward.Up, podNew, "")
	q := queued(r, first, second)
	e := fwdEntry()
	if _, err := r.s.Open(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if err := r.s.UsePod(context.Background(), e, podNew); err != nil {
		t.Fatal(err)
	}
	specs := q.specs()
	if len(specs) != 2 || specs[1].Pod != podNew || specs[1].LocalPort != replicaPort || specs[1].Target != specs[0].Target {
		t.Fatalf("%+v", specs)
	}
	if !first.stopped.Load() || second.stopped.Load() {
		t.Fatalf("the old forward stops, the new one runs: %v %v", first.stopped.Load(), second.stopped.Load())
	}
	checkMoved(t, r, e)
}

// checkMoved says the one forward of the entry goes to the new pod and still holds its lock.
func checkMoved(t *testing.T, r *rig, e entry.Entry) {
	t.Helper()
	if r.s.ForwardPod(e) != podNew || r.s.RunningForwards() != 1 {
		t.Fatalf("%+v", r.s.Status(e))
	}
	if st, _ := r.s.Locks.Inspect(context.Background(), forwardKey(identity, e)); st == lock.Free {
		t.Fatal("the forward keeps its lock")
	}
}

func TestUsePodGoesBackToThePreviousPodWhenTheNewOneCannotBeForwardedTo(t *testing.T) {
	r := newRig(t)
	q := queued(r, handleOn(forward.Up, podOld, ""), handleOn(forward.Lost, "", "pod grafana-bbb is not running"), handleOn(forward.Up, podOld, ""))
	if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil {
		t.Fatal(err)
	}
	err := r.s.UsePod(context.Background(), fwdEntry(), podNew)
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("%v", err)
	}
	specs := q.specs()
	if len(specs) != 3 || specs[2].Pod != "" || specs[2].LocalPort != replicaPort {
		t.Fatalf("the old choice (none) is restored: %+v", specs)
	}
	if r.s.ForwardPod(fwdEntry()) != podOld {
		t.Fatalf("%+v", r.s.Status(fwdEntry()))
	}
}

func TestUsePodWithoutARunningForwardOrForANonForwardIsRefused(t *testing.T) {
	r := newRig(t)
	queued(r)
	if err := r.s.UsePod(context.Background(), fwdEntry(), podNew); !errors.Is(err, ErrNotRunningHere) {
		t.Fatalf("%v", err)
	}
	link := fwdEntry()
	link.Kind = "url"
	if err := r.s.UsePod(context.Background(), link, podNew); err == nil || !strings.Contains(err.Error(), "not a forward") {
		t.Fatalf("%v", err)
	}
	if r.s.HoldsForward(link) {
		t.Fatal("a link holds no forward")
	}
}
