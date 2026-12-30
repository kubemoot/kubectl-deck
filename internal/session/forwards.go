package session

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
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
// not: a record whose process is gone is stale, and a forward whose port does not answer is starting. Neither is
// listed as live.
type Forwards struct {
	Up       []LiveForward
	Stale    int
	Starting int
	// All are every record that was read, whatever its state.
	All []lock.Record
}

// LiveForwards reads the lock records of every terminal. It changes nothing and tries no lock (lock.Store.Peek).
func (s *Session) LiveForwards(ctx context.Context) Forwards {
	s.mu.Lock()
	mine := make(map[string]bool, len(s.running))
	for stem := range s.running {
		mine[stem] = true
	}
	s.mu.Unlock()
	self := os.Getpid()
	var out Forwards
	out.All = s.Locks.Peek(ctx)
	for _, r := range out.All {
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
	for _, r := range f.All {
		if r.State == lock.Starting && r.Reason != "" && (r.Info.State == lock.StateLost || r.Info.State == lock.StateReconnecting) {
			out = append(out, fmt.Sprintf("%s is %s: %s (pid %d)", r.Entry, r.Info.State, r.Reason, r.PID))
		}
		if r.State == lock.Up && r.Changed {
			out = append(out, fmt.Sprintf("%s: its address is now %s (pid %d)", r.Entry, r.Address, r.PID))
		}
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// HeldElsewhere gives, for the entries of the current cluster, the state of a forward this deck did not start: "up",
// waiting for first use, lost or reconnecting, and empty when there is none. It goes by LiveForwards, as the list of
// forwards does, so the two never disagree.
func (s *Session) HeldElsewhere(ctx context.Context) func(entry.Entry) string {
	stems := elsewhereStates(s.LiveForwards(ctx))
	identity := ""
	if len(stems) > 0 {
		c, err := s.Identified(ctx)
		if err != nil {
			return func(entry.Entry) string { return "" } // a cluster that is down has no identity to match
		}
		identity = c.Pin.Identity
	}
	return func(e entry.Entry) string {
		if e.Kind != entry.KindForward {
			return ""
		}
		return stems[forwardKey(identity, e).Name()]
	}
}

// elsewhereStates is the state of each forward other decks hold, by its file stem.
func elsewhereStates(f Forwards) map[string]string {
	mine := map[string]bool{}
	states := map[string]string{}
	for _, live := range f.Up {
		mine[live.Stem] = live.Stoppable
		if !live.Stoppable {
			states[live.Stem] = heldState(live.Record, string(forward.Up))
		}
	}
	for _, r := range f.All {
		if _, up := mine[r.Stem]; !up && r.State == lock.Starting {
			if state := heldState(r, ""); state != "" {
				states[r.Stem] = state
			}
		}
	}
	return states
}

// heldState is the state the record carries when it is one that is not plain up, else otherwise.
func heldState(r lock.Record, otherwise string) string {
	switch r.Info.State {
	case lock.StateWaiting, lock.StateLost, lock.StateReconnecting:
		return r.Info.State
	}
	return otherwise
}

// Holder is the record of the entry's forward while a deck holds it, read without connecting to its port.
func (s *Session) Holder(e entry.Entry) (lock.Info, bool) { return s.Locks.Holding(s.Stem(e)) }
