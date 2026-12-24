package stopper

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// DefaultAnswer is how long Ask waits for a deck to act. A deck that watches its folder acts at once; the deadline is a
// safety net for one that cannot (an older deck, a hung process).
const DefaultAnswer = 5 * time.Second

// Ask asks the deck that holds each record to stop that forward only, and waits until the record is gone or another
// deck has it. It returns a result for each record in the order given. Nothing is signalled.
func (s Stopper) Ask(ctx context.Context, records []lock.Record) []Result {
	wait, cancel := context.WithTimeout(ctx, s.answerWait())
	changes := s.watch(wait) // before the requests, so no answer is missed
	defer endWatch(cancel, changes)
	now := s.Locks.List(ctx)
	out := make([]Result, len(records))
	var waiting []int
	for i, r := range records {
		out[i] = Result{Record: r}
		if s.asRead(r, now, &out[i]) && s.request(r, &out[i]) {
			waiting = append(waiting, i)
		}
	}
	s.awaitAnswers(wait, changes, waiting, out)
	return out
}

// endWatch ends the watch of the folder and returns when it is gone, so nothing of Ask outlives it.
func endWatch(cancel context.CancelFunc, changes <-chan struct{}) {
	cancel()
	if changes == nil {
		return
	}
	for range changes {
	}
}

func (s Stopper) answerWait() time.Duration {
	if s.Wait > 0 {
		return s.Wait
	}
	return DefaultAnswer
}

func (s Stopper) watch(ctx context.Context) <-chan struct{} {
	watch := s.Watch
	if watch == nil {
		watch = s.Locks.Watch
	}
	changes, err := watch(ctx)
	if err != nil {
		return nil // the records are read on the interval instead
	}
	return changes
}

// request writes the request for the record, and says whether an answer is to be waited for.
func (s Stopper) request(r lock.Record, out *Result) bool {
	why := ""
	switch {
	case r.PID == s.Self:
		why = "this deck holds it"
	case r.LocalPort <= 0:
		why = "it is starting and has no port yet; try again"
	default:
		if err := s.Locks.RequestStop(r); err != nil {
			why = fmt.Sprintf("the request could not be written: %v", err)
		}
	}
	if why != "" {
		out.Outcome, out.Why = NotStopped, why
	}
	return why == ""
}

// awaitAnswers waits for each record to leave its holder, woken by the folder's events and, should one be missed, by the
// interval.
func (s Stopper) awaitAnswers(ctx context.Context, changes <-chan struct{}, waiting []int, out []Result) {
	tick := time.NewTicker(max(s.Poll, time.Millisecond))
	defer tick.Stop()
	for {
		waiting = s.unanswered(ctx, waiting, out)
		if len(waiting) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			s.withdraw(ctx, waiting, out)
			return
		case _, open := <-changes:
			if !open {
				changes = nil
			}
		case <-tick.C:
		}
	}
}

// unanswered marks the records their holders have let go of and returns the others.
func (s Stopper) unanswered(ctx context.Context, at []int, out []Result) []int {
	if len(at) == 0 {
		return nil
	}
	now := map[string]lock.Record{}
	for _, r := range s.Locks.List(ctx) {
		now[r.Stem] = r
	}
	var still []int
	for _, i := range at {
		r := out[i].Record
		if s.holds(r, now) {
			still = append(still, i)
			continue
		}
		s.Locks.Discard(r.Stem)
		out[i].Outcome = Stopped
	}
	return still
}

// holds says whether the deck of the record still holds its forward.
func (s Stopper) holds(r lock.Record, now map[string]lock.Record) bool {
	if !s.Locks.Running(r.Stem) {
		return false
	}
	n, recorded := now[r.Stem]
	return !recorded || n.PID == r.PID // no record yet: it is being removed, or a new holder has not written it
}

// withdraw takes the requests back: unanswered when the deadline passed, left alone when the person cancelled.
func (s Stopper) withdraw(ctx context.Context, at []int, out []Result) {
	cancelled := errors.Is(ctx.Err(), context.Canceled)
	for _, i := range at {
		s.Locks.DropRequest(out[i].Record.Stem)
		if cancelled {
			out[i].Outcome, out[i].Why = NotStopped, "the wait was cancelled"
			continue
		}
		out[i].Outcome = Unanswered
		out[i].Why = fmt.Sprintf("pid %d did not answer the request to stop it (an older or a hung deck)", out[i].Record.PID)
	}
}
