package session

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/kubemoot/kubectl-deck/internal/entry"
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
// not: a record whose lock nobody holds is stale, and a forward whose port does not answer is starting. Neither is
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
	stopStarted(st)
	return nil
}

// Notes say, in words, what is left out of the live list: stale records and forwards held but not answering. It is
// empty when nothing was left out. The command line and the overlay print the same sentences.
func (f Forwards) Notes() []string {
	var out []string
	if f.Stale > 0 {
		out = append(out, fmt.Sprintf("%d stale %s ignored: the deck that held %s ended", f.Stale, plural(f.Stale, "record", "records"), plural(f.Stale, "it", "them")))
	}
	if f.Starting > 0 {
		out = append(out, fmt.Sprintf("%d %s held but not answering, so not listed as up", f.Starting, plural(f.Starting, "forward is", "forwards are")))
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// HeldElsewhere says, for the entries of the current cluster, whether a forward this deck did not start is up for one.
// It reads the lock records once, tries no lock and changes nothing.
func (s *Session) HeldElsewhere(ctx context.Context) func(entry.Entry) bool {
	records := s.Locks.Peek(ctx)
	s.mu.Lock()
	stems := map[string]bool{}
	for _, r := range records {
		if r.State == lock.Up && s.running[r.Stem] == nil {
			stems[r.Stem] = true
		}
	}
	s.mu.Unlock()
	identity := ""
	if len(stems) > 0 {
		identity = s.Current().Identity
	}
	return func(e entry.Entry) bool {
		return e.Kind == entry.KindForward && stems[forwardKey(identity, e).Name()]
	}
}
