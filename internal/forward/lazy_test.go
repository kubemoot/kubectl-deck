package forward

import (
	"context"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// stoppedCount is a refused forward that records how often it was stopped.
type stoppedCount struct {
	Handle
	stops int
}

func (h *stoppedCount) Status() Status { return Status{State: Reconnecting, Denied: true} }

func (h *stoppedCount) Stop() { h.stops++ }

// The steps of a follower are called in the order of the interleaving: it sees that it follows the forward, a new
// connection drops that forward, and only then does it turn to the fallback.
func TestAStaleFollowerDoesNotFallBack(t *testing.T) {
	t.Run("before the next forward started", func(t *testing.T) { staleFollower(t, nil) })
	t.Run("after it", func(t *testing.T) { staleFollower(t, &stoppedCount{}) })
}

func staleFollower(t *testing.T, newer *stoppedCount) {
	t.Helper()
	old, asked := &stoppedCount{}, 0
	l := &lazy{ctx: context.Background(), changed: make(chan struct{}), updates: make(chan Status, updateBuffer), inner: old, noFallback: true}
	l.spec.Fallback = func(context.Context) (Forwarder, string, bool) {
		asked++
		return nil, "", false
	}
	if !l.follows(old) {
		t.Fatal("the follower must start out following")
	}
	l.retryRefused()
	if newer != nil {
		l.inner = newer
	}
	want := l.inner

	next := l.fallBack(old, old.Status())

	if next != nil || asked != 0 || l.noFallback {
		t.Errorf("next = %v, asked %d times, noFallback = %v", next, asked, l.noFallback)
	}
	if l.inner != want || old.stops != 1 {
		t.Errorf("inner = %v, old stopped %d times", l.inner, old.stops)
	}
	if newer != nil && newer.stops != 0 {
		t.Errorf("the newer forward was stopped %d times", newer.stops)
	}
}

// scriptedHandle reports a fixed state now, whatever its earlier updates said.
type scriptedHandle struct {
	stoppedCount
	now     Status
	updates chan Status
	done    chan struct{}
}

func (h *scriptedHandle) Status() Status         { return h.now }
func (h *scriptedHandle) Updates() <-chan Status { return h.updates }
func (h *scriptedHandle) Done() <-chan struct{}  { return h.done }

var staleRefusal = Status{State: Reconnecting, Denied: true, Reason: "forbidden"}

func refusedThenUp(fallback Fallback) (*lazy, *scriptedHandle) {
	inner := &scriptedHandle{
		now: Status{State: Up, Pod: "g-1"}, updates: make(chan Status, updateBuffer), done: make(chan struct{}),
	}
	l := &lazy{ctx: context.Background(), changed: make(chan struct{}), updates: make(chan Status, updateBuffer), inner: inner}
	l.spec.Fallback = fallback
	return l, inner
}

func noFallbackFor(asked *int) Fallback {
	return func(context.Context) (Forwarder, string, bool) {
		*asked++
		return nil, "", false
	}
}

// The question of a fallback can take longer than the next attempt, which then succeeds.
func TestARefusalOvertakenByASuccessIsNotShown(t *testing.T) {
	asked := 0
	l, inner := refusedThenUp(noFallbackFor(&asked))
	if next := l.fallBack(inner, staleRefusal); next != Handle(inner) {
		t.Fatalf("next = %v", next)
	}
	if got := l.Status(); got.State != Up || got.Denied {
		t.Errorf("status = %+v", got)
	}
}

// An update read late says what was true when it was sent, not now.
func TestAQueuedRefusalBehindASuccessDoesNotFallBack(t *testing.T) {
	asked := 0
	l, inner := refusedThenUp(noFallbackFor(&asked))
	inner.updates <- staleRefusal
	l.wg.Add(1)
	safego.Go(func() { l.follow(inner) })
	for len(inner.updates) > 0 {
		<-l.updates
	}
	close(inner.done)
	l.wg.Wait()
	if got := l.Status(); got.State != Up || got.Denied || asked != 0 {
		t.Errorf("status = %+v, asked %d times", got, asked)
	}
}
