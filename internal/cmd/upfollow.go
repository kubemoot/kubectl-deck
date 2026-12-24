package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"sync"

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
		last[i] = s.Status(entries[i])
	}
}

func (f *following) tell(ctx context.Context, ev upEvent) {
	select {
	case f.events <- ev:
	case <-ctx.Done():
	}
}

// follow waits for the holder of the forward to let go of its lock, then takes the forward over. Another deck that got
// there first is followed in its place.
func (f *following) follow(ctx context.Context, s *session.Session, e entry.Entry, group []int, port int) {
	for {
		var res session.Opened
		var err error
		select {
		case <-ctx.Done():
			return
		case err = <-s.HolderGone(e):
		}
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
			f.tell(ctx, upEvent{group: group, words: "another deck holds it now, at " + res.Address})
			port = portOf(res.Address)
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
