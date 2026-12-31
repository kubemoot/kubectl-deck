package forward

import (
	"context"
	"testing"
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
