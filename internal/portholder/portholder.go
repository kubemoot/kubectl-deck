// Package portholder says what holds a local port that deck wanted, in words a person can act on. It never guesses: a
// holder is named only when a deck's own record, or what the operating system lets this user see, says so. Anything
// else is "a process deck cannot see". What the OS shows is read for the port deck is already blocked on, never listed
// as a general view of the machine, and only the process name and id are used: a command line can hold a secret.
package portholder

import (
	"context"
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// Process is a program the operating system showed holding a port.
type Process struct {
	PID int
	// Name is the program's name, empty when the OS did not give it.
	Name string
	// PortForward says the program is kubectl running port-forward.
	PortForward bool
	// Foreign says the OS named the process but this user may not open it, so it belongs to someone else (Windows).
	Foreign bool
}

// Finder looks for the process that listens on a local port. It answers false when the OS shows none to this user.
type Finder interface {
	Find(ctx context.Context, port int) (Process, bool)
}

// FinderFunc adapts a function to Finder.
type FinderFunc func(ctx context.Context, port int) (Process, bool)

// Find calls f.
func (f FinderFunc) Find(ctx context.Context, port int) (Process, bool) { return f(ctx, port) }

// Kind says how a holder was found.
type Kind int

// The kinds of holder.
const (
	// Unseen means nothing deck can read names the holder.
	Unseen Kind = iota
	// Deck means a kubectl deck's lock record holds the port.
	Deck
	// Program means the OS showed the process.
	Program
)

// Holder is what holds a port.
type Holder struct {
	Kind Kind
	// Deck is the record of the deck that holds the port, for Kind Deck.
	Deck lock.Record
	// Mine says that deck is this process.
	Mine bool
	// Process is the program, for Kind Program.
	Process Process
	// WSL says deck runs under WSL, where a Windows program may hold the port without any Linux process showing it.
	WSL bool
}

// Resolver finds the holder of a port.
type Resolver struct {
	Locks lock.Store
	// OS looks the port up in the operating system; nil means the OS shows nothing.
	OS Finder
	// Self is this process's id, to tell this deck from another.
	Self int
	WSL  bool
}

// Who names what holds the port: a deck from the lock records first, then a process the OS shows, else Unseen.
func (r Resolver) Who(ctx context.Context, port int) Holder {
	for _, rec := range r.Locks.List(ctx) {
		if rec.State != lock.Stale && rec.LocalPort == port {
			return Holder{Kind: Deck, Deck: rec, Mine: rec.PID == r.Self, WSL: r.WSL}
		}
	}
	if r.OS != nil {
		if p, ok := r.OS.Find(ctx, port); ok {
			return Holder{Kind: Program, Process: p, WSL: r.WSL}
		}
	}
	return Holder{Kind: Unseen, WSL: r.WSL}
}

// Sentence says the holder in plain words, as the object of "held by": it never holds a secret.
func (h Holder) Sentence() string {
	switch h.Kind {
	case Deck:
		return h.deckSentence()
	case Program:
		return processSentence(h.Process)
	}
	if h.WSL {
		return "a process deck cannot see; under WSL a Windows program may hold it, and deck cannot see Windows processes"
	}
	return "a process deck cannot see"
}

func (h Holder) deckSentence() string {
	rec := h.Deck
	what := "another kubectl deck"
	if h.Mine {
		what = "this deck"
	}
	var facts []string
	if !h.Mine && rec.PID > 0 {
		facts = append(facts, fmt.Sprintf("pid %d", rec.PID))
	}
	if rec.Entry != "" {
		facts = append(facts, "entry "+sanitize.Line(rec.Entry))
	}
	if rec.Context != "" {
		facts = append(facts, "context "+sanitize.Line(rec.Context))
	}
	if rec.Terminal != "" && !h.Mine {
		facts = append(facts, "terminal "+sanitize.Line(rec.Terminal))
	}
	if len(facts) == 0 {
		return what
	}
	return what + " (" + strings.Join(facts, ", ") + ")"
}

func processSentence(p Process) string {
	name := sanitize.Line(p.Name)
	switch {
	case p.Foreign:
		name = "another user's process"
	case p.PortForward:
		name = "a kubectl port-forward"
	case name == "":
		name = "a process"
	default:
		name = "the program " + name
	}
	if p.PID > 0 {
		return fmt.Sprintf("%s (pid %d)", name, p.PID)
	}
	return name
}
