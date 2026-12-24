package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// upEvent is news of a forward another deck held: what happened in words, whether this deck now holds it, or why it
// could not.
type upEvent struct {
	group []int
	words string
	taken bool
	err   error
}

// following watches the decks that hold the forwards up uses, so none of them ends unnoticed.
type following struct {
	events chan upEvent
	// held are the positions of the entries whose forward another deck holds; only watchUp changes it once it runs.
	held   map[int]bool
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// followHeld watches each forward whose line says another deck holds it.
func followHeld(ctx context.Context, s *session.Session, entries []entry.Entry, lines []upLine) *following {
	ctx, cancel := context.WithCancel(ctx)
	f := &following{events: make(chan upEvent), held: map[int]bool{}, cancel: cancel}
	for _, group := range groupsByForward(entries) {
		first := lines[group[0]]
		if first.State != upReused {
			continue
		}
		for _, i := range group {
			f.held[i] = true
		}
		f.wg.Add(1)
		safego.Go(func() {
			defer f.wg.Done()
			f.follow(ctx, s, forUp(entries[group[0]]), group, portOf(first.Address))
		})
	}
	return f
}

func (f *following) stop() {
	f.cancel()
	f.wg.Wait()
}

func (f *following) takenOver(group []int, entries []entry.Entry, s *session.Session, last []forward.Status) {
	for _, i := range group {
		delete(f.held, i)
		// Only a forward that is up is taken as said: any other state it already has is still to be told.
		if st := s.Status(entries[i]); st.State == forward.Up {
			last[i] = st
		}
	}
}

func (f *following) tell(ctx context.Context, ev upEvent) {
	select {
	case f.events <- ev:
	case <-ctx.Done():
	}
}

// followRecheck is how often a waiting deck looks again, should a change of the lock folder be missed. A safety net: the
// folder's events and the lock are what normally wake it.
const followRecheck = time.Second

// holderWait is the wait for a reason to try a held forward again.
type holderWait struct {
	s       *session.Session
	e       entry.Entry
	changes <-chan struct{}
	gone    <-chan error
	// known is the holder last seen answering.
	known holderID
}

// holderID tells one holder of a forward from the next.
type holderID struct {
	pid, port int
	started   time.Time
}

func idOf(r lock.Record) holderID { return holderID{r.PID, r.LocalPort, r.Started} }

// newHolderWait starts the wait for the holder that was reported on the port. Another one that is there by now is news.
func newHolderWait(ctx context.Context, s *session.Session, e entry.Entry, port int) *holderWait {
	changes, err := s.Locks.Watch(ctx)
	if err != nil {
		changes = nil // the interval stands in
	}
	w := &holderWait{s: s, e: e, changes: changes}
	if r, ok := s.Holder(ctx, e); ok && r.LocalPort == port {
		w.known = idOf(r)
	}
	return w
}

// next blocks until there is a reason to try the forward: its lock was let go of, or its record shows no holder or a new
// one that answers. Every change of the lock folder is looked at, since a holder that follows another can have the lock
// again before this deck wakes on it. It returns false when the context ended.
func (w *holderWait) next(ctx context.Context) (bool, error) {
	for ctx.Err() == nil {
		if w.gone == nil {
			w.gone = w.s.HolderGone(w.e)
		}
		select {
		case <-ctx.Done():
		case err := <-w.gone:
			w.gone = nil
			return true, err
		case <-w.changes:
		case <-time.After(followRecheck):
		}
		if ctx.Err() == nil && w.changed(ctx) {
			return true, nil
		}
	}
	return false, nil
}

// changed says the record shows that nobody holds the forward, or that another deck does and answers.
func (w *holderWait) changed(ctx context.Context) bool {
	r, ok := w.s.Holder(ctx, w.e)
	return !ok || r.State == lock.Stale || r.State == lock.Up && idOf(r) != w.known
}

// seen notes the holder that answers now, and says whether it is another than the one known.
func (w *holderWait) seen(ctx context.Context) bool {
	r, ok := w.s.Holder(ctx, w.e)
	if !ok || idOf(r) == w.known {
		return false
	}
	w.known = idOf(r)
	return true
}

// follow waits for the holder of the forward to let go of it, then takes the forward over. Another deck that got there
// first is followed in its place, once its forward answers.
func (f *following) follow(ctx context.Context, s *session.Session, e entry.Entry, group []int, port int) {
	wait := newHolderWait(ctx, s, e, port)
	for {
		more, err := wait.next(ctx)
		if !more {
			return
		}
		var res session.Opened
		if err == nil {
			res, err = s.TakeOver(ctx, e, port, keepClosed)
		}
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, lock.ErrHeld), errors.Is(err, session.ErrHolderStarting):
		case err != nil:
			f.tell(ctx, upEvent{group: group, err: fmt.Errorf("%s: the deck that held it is gone and up could not take it over: %w", sanitize.Line(e.Name), err)})
			return
		case res.Reused:
			if wait.seen(ctx) {
				f.tell(ctx, upEvent{group: group, words: "another deck holds it now, at " + res.Address})
				port = portOf(res.Address)
			}
		default:
			f.tell(ctx, upEvent{group: group, words: "the deck that held it is gone; took over the forward at " + res.Address, taken: true})
			return
		}
	}
}

// portOf is the port of an address, or 0.
func portOf(address string) int {
	u, err := url.Parse(address)
	if err != nil {
		return 0
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return 0
	}
	return port
}
