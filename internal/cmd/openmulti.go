package cmd

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// maxConcurrentProbes bounds how many ports are forwarded and looked at at the same time.
const maxConcurrentProbes = 8

// lookLimit is the one deadline over the whole look at every port, forward start-up included, so that many silent ports
// cannot add up. A port not finished by then is reported as having given no answer.
var lookLimit = 3 * time.Second

// errNoAnswer is what a port that did not finish within lookLimit is reported as.
var errNoAnswer = errors.New("no answer within the time limit")

// looked is what one candidate port gave: its entry, the report of the look, or why it could not be forwarded.
type looked struct {
	port resource.Port
	e    entry.Entry
	rep  portcheck.Report
	err  error
}

// label names a port for a line: its number, and its name when it has one.
func label(p resource.Port) string {
	if p.Name == "" {
		return fmt.Sprintf("port %d", p.Number)
	}
	return fmt.Sprintf("port %d (%s)", p.Number, sanitize.Line(p.Name))
}

func (l looked) line() string {
	if errors.Is(l.err, errNoAnswer) {
		return label(l.port) + ": " + errNoAnswer.Error()
	}
	if l.err != nil {
		return label(l.port) + ": could not forward: " + sanitize.Line(l.err.Error())
	}
	return label(l.port) + ": " + l.rep.Line
}

// openChoices is open for an object with several ports, none named like a web page, and no --port: it forwards to each
// candidate and looks at it, a few at a time. When exactly one serves a web page, that one opens and the others stop.
// Otherwise nothing opens, every port is listed with what it answered, and the person passes --port.
func (a *app) openChoices(ctx context.Context, cmd *cobra.Command, s *session.Session, plan openPlan) error {
	errOut := cmd.ErrOrStderr()
	held := heldPorts(s, plan.choices) // forwards that were up before the look stay up after it
	if err := a.awaitPod(ctx, s, plan.choices); err != nil {
		return err
	}
	results := a.lookAtAll(ctx, s, plan.choices)
	chosen := onlyPage(results)
	if ctx.Err() != nil {
		chosen = -1
	}
	for i, r := range results {
		if i != chosen && !held[i] {
			s.StopForward(r.e)
		}
	}
	if err := ctx.Err(); err != nil {
		return err // Ctrl-C while looking: every forward is stopped above
	}
	if plan.choices.More > 0 {
		_, _ = fmt.Fprintf(errOut, "%d more ports were not looked at: deck looks at %d at most; pass --port to choose one\n", plan.choices.More, resource.MaxProbePorts)
	}
	if chosen < 0 {
		for _, r := range results {
			_, _ = fmt.Fprintln(errOut, r.line())
		}
		return errors.New("no single port serves a web page; pass --port with one of these ports")
	}
	pick := results[chosen]
	_, _ = fmt.Fprintf(errOut, "chose %s: the only port that serves a web page\n", label(pick.port))
	return a.openLooked(ctx, cmd, s, pick)
}

// heldPorts says which candidate ports this session forwards already, by position.
func heldPorts(s *session.Session, plan *resource.Plan) []bool {
	out := make([]bool, len(plan.Choices))
	for i, port := range plan.Choices {
		out[i] = s.Status(plan.EntryFor(port)).State != ""
	}
	return out
}

// awaitPod waits for a ready pod before the ports are looked at, the way a single-port open waits: with none ready no
// port can answer. The first port's forward waits and stays up for the look that follows.
func (a *app) awaitPod(ctx context.Context, s *session.Session, plan *resource.Plan) error {
	first := plan.Choices[0]
	e := plan.EntryFor(first)
	if !s.Unready(ctx, e) {
		return nil
	}
	_, err := a.lookAt(ctx, s, e, first)
	return err
}

// onlyPage is the index of the one port that serves a web page, or -1 when none or several do.
func onlyPage(results []looked) int {
	chosen := -1
	for i, r := range results {
		if r.err != nil || !r.rep.Page {
			continue
		}
		if chosen >= 0 {
			return -1
		}
		chosen = i
	}
	return chosen
}

// openLooked opens the page of the port that was chosen, on the forward that is already up, and holds it.
func (a *app) openLooked(ctx context.Context, cmd *cobra.Command, s *session.Session, pick looked) error {
	errOut := cmd.ErrOrStderr()
	gate := func(context.Context, string) session.Verdict {
		return session.Verdict{Open: true, Link: pick.rep.Address, Report: pick.rep.Line}
	}
	res, err := s.OpenGated(ctx, pick.e, gate)
	if err != nil {
		return err
	}
	a.hideUnopened(&res)
	reportOpen(errOut, res)
	if res.Held {
		return a.holdOpen(ctx, cmd, s, pick.e, false)
	}
	return nil
}

// lookAtAll forwards to every candidate port and looks at it, at most maxConcurrentProbes at a time, all within
// lookLimit, and returns the results in the order of the ports. A port that has not finished at the limit, or was not
// started, has errNoAnswer.
func (a *app) lookAtAll(ctx context.Context, s *session.Session, plan *resource.Plan) []looked {
	lctx, cancel := context.WithTimeout(ctx, lookLimit)
	defer cancel()
	results := make([]looked, len(plan.Choices))
	slots := make(chan struct{}, maxConcurrentProbes)
	var wg sync.WaitGroup
	for i, port := range plan.Choices {
		results[i] = looked{port: port, e: plan.EntryFor(port)}
		select {
		case slots <- struct{}{}:
		case <-lctx.Done():
			results[i].err = errNoAnswer
			continue
		}
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			defer func() { <-slots }()
			results[i].rep, results[i].err = a.lookAt(lctx, s, results[i].e, port)
			if lctx.Err() != nil && ctx.Err() == nil {
				results[i].err = errNoAnswer
			}
		})
	}
	wg.Wait()
	return results
}

// lookAt forwards to one port and looks at it, with what the port says of itself. The gate always keeps the browser
// closed: which port opens is decided once every port has been looked at.
func (a *app) lookAt(ctx context.Context, s *session.Session, e entry.Entry, port resource.Port) (portcheck.Report, error) {
	return a.lookDeclared(ctx, s, e, port.Said())
}

// lookDeclared forwards to the entry's port and looks at it, given the protocol the port declares. A look reads no
// credential and changes no login: the entry goes in without one and marked as a look, so no Secret is read, nothing is
// copied to the clipboard, and a header login that is already open stays open.
func (a *app) lookDeclared(ctx context.Context, s *session.Session, e entry.Entry, declared string) (portcheck.Report, error) {
	e.Credential, e.LookOnly = nil, true
	var rep portcheck.Report
	gate := func(ctx context.Context, link string) session.Verdict {
		rep = a.inspect(ctx, link, declared)
		if e.Via == entry.ViaProxy {
			rep = throughProxy(rep)
		}
		return session.Verdict{Link: rep.Address, Report: rep.Line}
	}
	_, err := s.OpenGated(ctx, e, gate)
	return rep, err
}
