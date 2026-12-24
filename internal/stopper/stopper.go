// Package stopper stops a forward that any kubectl deck on this machine holds: by asking the deck to stop that forward
// (Ask), or, when it does not answer, by ending the deck (Stop). It is the one package that signals a process, and it signals only one it has verified: the record's lock is held, the process is
// alive, it runs kubectl-deck, and it listens on the port of a record that names it. The architecture rule signals-only-a-verified-deck
// is checked against this package.
package stopper

import (
	"context"
	"fmt"
	"os"
	"slices"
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
	// Watch signals changes of the lock folder; nil uses the folder's file events.
	Watch func(ctx context.Context) (<-chan struct{}, error)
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
	// Stale means no deck held the lock of the record: it was removed and nothing was signalled.
	Stale
	// NotStopped means the forward was left as it is, and Why says why.
	NotStopped
	// Unanswered means the deck that holds the forward did not act on the request to stop it.
	Unanswered
)

// Result is what happened to the forward of one record.
type Result struct {
	Record  lock.Record
	Outcome Outcome
	Why     string
}

// Stop ends the forwards of the records, one signal to each deck that holds any of them. It returns a result for each
// record in the order given, then one for each other forward a signalled deck held, which ends with it. A record whose
// lock is held is never removed here: only the deck that holds it, or its end, takes it away.
func (s Stopper) Stop(ctx context.Context, records []lock.Record) []Result {
	now := s.Locks.List(ctx)
	out := make([]Result, len(records))
	byPID := map[int][]int{}
	var pids []int
	for i, r := range records {
		out[i] = Result{Record: r}
		if !s.asRead(r, now, &out[i]) {
			continue
		}
		if byPID[r.PID] == nil {
			pids = append(pids, r.PID)
		}
		byPID[r.PID] = append(byPID[r.PID], i)
	}
	for _, pid := range pids {
		out = s.stopHolder(ctx, pid, byPID[pid], lock.AlsoHeld(now, records), out)
	}
	return out
}

// asRead says whether a deck still holds the record as it was read, when the person was asked about it: another deck may
// have taken its place since. A record nobody holds is removed.
func (s Stopper) asRead(r lock.Record, now []lock.Record, out *Result) bool {
	if !s.Locks.Running(r.Stem) {
		s.Locks.Discard(r.Stem)
		out.Outcome, out.Why = Stale, "the deck that held it ended"
		return false
	}
	i := slices.IndexFunc(now, func(n lock.Record) bool { return n.Stem == r.Stem })
	if i < 0 || now[i].PID != r.PID || now[i].LocalPort != r.LocalPort {
		out.Outcome, out.Why = NotStopped, "its record changed since it was read, so nothing was signalled; look again"
		return false
	}
	return true
}

// stopHolder checks the process that the records at the indexes name, signals it once when any record it holds passes
// every check, and waits for all of them to end. others are the further records that name the process.
func (s Stopper) stopHolder(ctx context.Context, pid int, at []int, others []lock.Record, out []Result) []Result {
	p, alive := s.open(pid)
	if !alive {
		leave(at, out, fmt.Sprintf("pid %d could not be opened, though a deck holds the record; nothing was signalled", pid))
		return out
	}
	defer p.Release()
	others = slices.DeleteFunc(slices.Clone(others), func(r lock.Record) bool { return r.PID != pid })
	ports := make([]int, 0, len(at)+len(others))
	for _, i := range at {
		ports = append(ports, out[i].Record.LocalPort)
	}
	for _, r := range others {
		ports = append(ports, r.LocalPort)
	}
	if why := s.verifiedRecords(ctx, pid, ports); why != "" {
		leave(at, out, why)
		return out
	}
	for _, r := range others {
		at = append(at, len(out))
		out = append(out, Result{Record: r})
	}
	if err := p.Terminate(); err != nil {
		leave(at, out, fmt.Sprintf("pid %d could not be signalled: %v", pid, err))
		return out
	}
	s.await(ctx, pid, at, out)
	return out
}

func (s Stopper) open(pid int) (Process, bool) {
	if pid <= 0 || s.Open == nil {
		return nil, false
	}
	return s.Open(pid)
}

// verifiedRecords says why the process is not verified to be a deck that holds the records of these ports, or "" when
// one of the ports shows that it is. The first port's problem is the one reported.
func (s Stopper) verifiedRecords(ctx context.Context, pid int, ports []int) string {
	if pid == s.Self {
		return "this deck holds it"
	}
	name, err := s.Verify.Program(ctx, pid)
	if err != nil {
		return fmt.Sprintf("pid %d could not be checked: %v", pid, err)
	}
	if !IsDeck(name) {
		return fmt.Sprintf("pid %d does not run as %s (a renamed or wrapped program is not signalled); stop it where it runs", pid, Program)
	}
	first := ""
	for _, port := range ports {
		why := s.portProblem(ctx, pid, port)
		if why == "" {
			return ""
		}
		if first == "" {
			first = why
		}
	}
	return first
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

func leave(at []int, out []Result, why string) {
	for _, i := range at {
		out[i].Outcome, out[i].Why = NotStopped, why
	}
}

// await waits for the state that says the deck stopped: no lock and no listener for each record. A deck that ended
// without removing its record (Windows ends a process at once) has it removed here.
func (s Stopper) await(ctx context.Context, pid int, at []int, out []Result) {
	wait, cancel := context.WithTimeout(ctx, s.Wait)
	defer cancel()
	tick := time.NewTicker(max(s.Poll, time.Millisecond))
	defer tick.Stop()
	waiting := at
	for {
		waiting = s.ended(wait, pid, waiting, out)
		if len(waiting) == 0 {
			return
		}
		select {
		case <-wait.Done():
			leave(waiting, out, s.gaveUp(ctx, pid))
			return
		case <-tick.C:
		}
	}
}

// gaveUp says why the wait ended: the person cancelled it, or the deadline passed.
func (s Stopper) gaveUp(ctx context.Context, pid int) string {
	if ctx.Err() != nil {
		return fmt.Sprintf("the wait was cancelled after pid %d was signalled; see kubectl deck list --forwards", pid)
	}
	return fmt.Sprintf("pid %d was signalled and still holds it after %s; look at its terminal", pid, s.Wait)
}

// ended marks the records that are gone and returns the others.
func (s Stopper) ended(ctx context.Context, pid int, at []int, out []Result) []int {
	var still []int
	for _, i := range at {
		r := out[i].Record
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
	if port <= 0 {
		return false
	}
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
