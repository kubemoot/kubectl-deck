package session

import (
	"context"
	"errors"
	"os"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// ErrNotHeldHere says a forward is held by another deck, so this one cannot stop it.
var ErrNotHeldHere = errors.New("another deck holds this forward")

// LiveForward is a forward that is up in some terminal, from deck's own lock records.
type LiveForward struct {
	lock.Record
	// ThisTerminal says this deck holds the forward, or another deck started in the same terminal.
	ThisTerminal bool
	// Stoppable says this deck started the forward and can stop it.
	Stoppable bool
}

// Forwards is every forward deck has a record of, sorted into those that are up and a count of the records that are
// not: a record whose lock nobody holds is stale, and a forward whose port does not answer yet is starting. Neither is
// listed as live.
type Forwards struct {
	Up       []LiveForward
	Stale    int
	Starting int
}

// LiveForwards reads the lock records of every terminal. It changes nothing.
func (s *Session) LiveForwards(ctx context.Context) Forwards {
	s.mu.Lock()
	mine := make(map[string]bool, len(s.running))
	for stem := range s.running {
		mine[stem] = true
	}
	s.mu.Unlock()
	self := os.Getpid()
	var out Forwards
	for _, r := range s.Locks.List(ctx) {
		switch r.State {
		case lock.Stale:
			out.Stale++
		case lock.Starting:
			out.Starting++
		default:
			held := r.PID == self && mine[r.Stem]
			same := held || (s.Terminal != "" && r.Terminal == s.Terminal)
			out.Up = append(out.Up, LiveForward{Record: r, ThisTerminal: same, Stoppable: held})
		}
	}
	return out
}

// StopForwardStem stops the forward this deck started whose record has the stem, and releases its lock. A forward
// another deck holds is not touched: it returns ErrNotHeldHere.
func (s *Session) StopForwardStem(stem string) error {
	s.mu.Lock()
	st := s.running[stem]
	delete(s.running, stem)
	s.mu.Unlock()
	if st == nil {
		return ErrNotHeldHere
	}
	st.handle.Stop()
	st.held.Release()
	return nil
}
