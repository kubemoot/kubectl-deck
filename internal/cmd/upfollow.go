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

// followRecheck is how often a waiting deck looks at the holder's record and port. A holder that ends normally changes
// the lock folder, which wakes the wait at once; one that is killed changes nothing, and the only signal of that, a
// blocking wait on its lock, cannot be interrupted and so would outlive up. This short interval stands in for it.
const followRecheck = 250 * time.Millisecond

// holderWait is the wait for a reason to try a held forward again.
type holderWait struct {
	s       *session.Session
	e       entry.Entry
	changes <-chan struct{}
	cancel  context.CancelFunc
	// known is the holder last seen answering.
	known holderID
}

// holderID tells one holder of a forward from the next.
type holderID struct {
	pid, port int
	started   time.Time
	// address changes when the holder's forward does, with the same holder.
	address string
}

func idOf(r lock.Info) holderID { return holderID{r.PID, r.LocalPort, r.Started, r.Address} }

// newHolderWait starts the wait for the holder that was reported on the port. Another one that is there by now is news.
func newHolderWait(ctx context.Context, s *session.Session, e entry.Entry, port int) *holderWait {
	ctx, cancel := context.WithCancel(ctx)
	changes, err := s.Locks.Watch(ctx)
	if err != nil {
		changes = nil // the interval stands in
	}
	w := &holderWait{s: s, e: e, changes: changes, cancel: cancel}
	if r, ok := s.Holder(e); ok && r.LocalPort == port {
		w.known = idOf(r)
	}
	return w
}

// close ends the watch of the folder and returns when it is gone.
func (w *holderWait) close() {
	lock.EndWatch(w.cancel, w.changes)
}

// next blocks until the record shows a reason to try the forward. It returns false when the context ended.
func (w *holderWait) next(ctx context.Context) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-w.changes:
		case <-time.After(followRecheck):
		}
		if ctx.Err() != nil {
			return false
		}
		if w.changed() {
			return true
		}
	}
}

// changed says no deck holds the forward any more, or another one than the known one does. Only the followed record and
// its lock are looked at; a connection is made only by the take over that follows.
func (w *holderWait) changed() bool {
	r, ok := w.s.Holder(w.e)
	return !ok || idOf(r) != w.known
}

// seen notes the holder there is now, and says whether it is another than the one known.
func (w *holderWait) seen() bool {
	r, ok := w.s.Holder(w.e)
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
	defer wait.close()
	for wait.next(ctx) {
		res, err := s.TakeOver(ctx, e, port, keepClosed)
		switch {
		case ctx.Err() != nil:
			return
		case errors.Is(err, lock.ErrHeld), errors.Is(err, session.ErrHolderStarting):
		case err != nil:
			f.tell(ctx, upEvent{group: group, err: fmt.Errorf("%s: the deck that held it is gone and up could not take it over: %w", sanitize.Line(e.Name), err)})
			return
		case res.Reused:
			before := wait.known
			if !wait.seen() {
				continue
			}
			ev := upEvent{group: group}
			if before.pid != wait.known.pid || before.port != wait.known.port || !before.started.Equal(wait.known.started) {
				ev.words, port = "another deck holds it now, at "+res.Address, portOf(res.Address)
			}
			f.tell(ctx, ev)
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
