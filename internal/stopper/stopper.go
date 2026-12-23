// Package stopper stops a forward that any kubectl deck on this machine holds, by asking that deck to end. It is the one
// package that signals a process, and it signals only one it has verified: the record's lock is held, the process is
// alive, it runs kubectl-deck, and it listens on the record's port. The architecture rule signals-only-a-verified-deck
// is checked against this package.
package stopper

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/portholder"
)

// Program is the name of the one program deck signals.
const Program = "kubectl-deck"

// The wait for a stopped deck. The normal path ends when the record's lock and the listener are gone; the deadline is a
// safety net.
const (
	DefaultWait = 10 * time.Second
	DefaultPoll = 50 * time.Millisecond
)

// Process is an open handle to a running process. Holding it from before the checks to the signal keeps the signal on
// the process that was checked, whatever happens to its id meanwhile.
type Process interface {
	Terminate() error
	Release()
}

// Stopper stops forwards by their records.
type Stopper struct {
	Locks  lock.Store
	Verify portholder.Verifier
	// Open gives a handle to the process, or false when no process has the id.
	Open func(pid int) (Process, bool)
	// Self is this process's id: deck never signals itself.
	Self int
	Wait time.Duration
	Poll time.Duration
}

// New is the Stopper of this machine.
func New(locks lock.Store) Stopper {
	return Stopper{Locks: locks, Verify: portholder.Verify(execx.OS{}), Open: openProcess, Self: os.Getpid(), Wait: DefaultWait, Poll: DefaultPoll}
}

// Outcome is what happened to one forward.
type Outcome int

// The outcomes.
const (
	// Stopped means the deck that held the forward ended it.
	Stopped Outcome = iota
	// Stale means no deck held the record any more: it was removed and nothing was signalled.
	Stale
	// NotStopped means the forward was left as it is, and Why says why.
	NotStopped
)

// Result is what happened to the forward of one record.
type Result struct {
	Record  lock.Record
	Outcome Outcome
	Why     string
}

// Stop ends the forwards of the records, one signal to each deck that holds any of them, and returns a result for each
// record in the order given.
func (s Stopper) Stop(ctx context.Context, records []lock.Record) []Result {
	out := make([]Result, len(records))
	byPID := map[int][]int{}
	var pids []int
	for i, r := range records {
		out[i] = Result{Record: r}
		if byPID[r.PID] == nil {
			pids = append(pids, r.PID)
		}
		byPID[r.PID] = append(byPID[r.PID], i)
	}
	for _, pid := range pids {
		s.stopHolder(ctx, pid, records, byPID[pid], out)
	}
	return out
}

// stopHolder checks the process that the records at the indexes name, signals it once when a record passes every check,
// and waits for those records to end.
func (s Stopper) stopHolder(ctx context.Context, pid int, records []lock.Record, at []int, out []Result) {
	held := s.stillHeld(records, at, out)
	if len(held) == 0 {
		return
	}
	p, alive := s.open(pid)
	if !alive {
		s.forget(records, held, out, fmt.Sprintf("no process has pid %d", pid))
		return
	}
	defer p.Release()
	verified := s.verifiedRecords(ctx, pid, records, held, out)
	if len(verified) == 0 {
		return
	}
	if err := p.Terminate(); err != nil {
		leave(verified, out, fmt.Sprintf("pid %d could not be signalled: %v", pid, err))
		return
	}
	s.await(ctx, pid, records, verified, out)
}

// stillHeld are the records whose lock a deck holds; the others are stale and are removed.
func (s Stopper) stillHeld(records []lock.Record, at []int, out []Result) []int {
	var held []int
	for _, i := range at {
		if s.Locks.Running(records[i].Stem) {
			held = append(held, i)
			continue
		}
		s.Locks.Discard(records[i].Stem)
		out[i].Outcome, out[i].Why = Stale, "the deck that held it ended"
	}
	return held
}

func (s Stopper) open(pid int) (Process, bool) {
	if pid <= 0 || s.Open == nil {
		return nil, false
	}
	return s.Open(pid)
}

// verifiedRecords are the records the process is verified to hold. A process that is not kubectl-deck makes its records
// stale; anything that cannot be checked, or a port it does not listen on, leaves the record and signals nothing.
func (s Stopper) verifiedRecords(ctx context.Context, pid int, records []lock.Record, held []int, out []Result) []int {
	if pid == s.Self {
		leave(held, out, "this deck holds it")
		return nil
	}
	name, err := s.Verify.Program(ctx, pid)
	if err != nil {
		leave(held, out, fmt.Sprintf("pid %d could not be checked: %v", pid, err))
		return nil
	}
	if !IsDeck(name) {
		s.forget(records, held, out, fmt.Sprintf("pid %d is not %s", pid, Program))
		return nil
	}
	var verified []int
	for _, i := range held {
		if why := s.portProblem(ctx, pid, records[i].LocalPort); why != "" {
			out[i].Outcome, out[i].Why = NotStopped, why
			continue
		}
		verified = append(verified, i)
	}
	return verified
}

// portProblem says why the process is not verified to hold the port, or "".
func (s Stopper) portProblem(ctx context.Context, pid, port int) string {
	if port <= 0 {
		return fmt.Sprintf("it is starting and has no port yet, so pid %d was not signalled", pid)
	}
	holds, err := s.Verify.Holds(ctx, pid, port)
	switch {
	case err != nil:
		return fmt.Sprintf("port %d of pid %d could not be checked: %v", port, pid, err)
	case !holds:
		return fmt.Sprintf("pid %d does not listen on port %d now (starting or reconnecting), so it was not signalled", pid, port)
	}
	return ""
}

func (s Stopper) forget(records []lock.Record, at []int, out []Result, why string) {
	for _, i := range at {
		s.Locks.Forget(records[i].Stem)
		out[i].Outcome, out[i].Why = Stale, why
	}
}

func leave(at []int, out []Result, why string) {
	for _, i := range at {
		out[i].Outcome, out[i].Why = NotStopped, why
	}
}

// await waits for the state that says the deck stopped: no lock and no listener for each record. A deck that ended
// without removing its record (Windows ends a process at once) has it removed here.
func (s Stopper) await(ctx context.Context, pid int, records []lock.Record, at []int, out []Result) {
	ctx, cancel := context.WithTimeout(ctx, s.Wait)
	defer cancel()
	tick := time.NewTicker(max(s.Poll, time.Millisecond))
	defer tick.Stop()
	waiting := at
	for {
		waiting = s.ended(ctx, pid, records, waiting, out)
		if len(waiting) == 0 {
			return
		}
		select {
		case <-ctx.Done():
			leave(waiting, out, fmt.Sprintf("pid %d was signalled and still holds it after %s; look at its terminal", pid, s.Wait))
			return
		case <-tick.C:
		}
	}
}

// ended marks the records that are gone and returns the others.
func (s Stopper) ended(ctx context.Context, pid int, records []lock.Record, at []int, out []Result) []int {
	var still []int
	for _, i := range at {
		r := records[i]
		if s.Locks.Running(r.Stem) || s.listens(ctx, pid, r.LocalPort) {
			still = append(still, i)
			continue
		}
		s.Locks.Discard(r.Stem)
		out[i].Outcome = Stopped
	}
	return still
}

// listens says whether the process still listens on the port; a process that is gone cannot be read and listens nowhere.
func (s Stopper) listens(ctx context.Context, pid, port int) bool {
	holds, err := s.Verify.Holds(ctx, pid, port)
	return err == nil && holds
}

// IsDeck says whether the program path or name is kubectl-deck, with or without the .exe of Windows, and with either
// path separator. Linux marks the file of a program that was replaced while it ran with " (deleted)".
func IsDeck(program string) bool {
	name := strings.TrimSuffix(program, " (deleted)")
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if len(name) > len(exeSuffix) && strings.EqualFold(name[len(name)-len(exeSuffix):], exeSuffix) {
		name = name[:len(name)-len(exeSuffix)]
	}
	return name == Program
}

const exeSuffix = ".exe"
