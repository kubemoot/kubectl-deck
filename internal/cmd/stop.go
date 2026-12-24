package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/stopper"
)

const (
	stopAllFlag = "all"
	stopYesFlag = "yes"
	// stopForceFlag ends the whole deck when it does not answer, without asking.
	stopForceFlag = "force"
	// maxConfirm bounds the answer read from standard input.
	maxConfirm = 16
	// confirmWord is the long form of the yes the question takes.
	confirmWord = "yes"
	// noStopTerminal is why stop does not run with nobody to ask.
	noStopTerminal = "kubectl deck stop asks to confirm; with no terminal, pass --yes"
)

func (a *app) stopCmd() *cobra.Command {
	var all, yes, force bool
	cmd := &cobra.Command{
		Use:   "stop <entry | kind/name>",
		Short: "Stop forwards that are up, in this or another terminal",
		Long: `Stop the port-forwards deck holds, whichever terminal runs them. Name an entry, or a target such as
svc/grafana, deploy/api or pod/web-0 as kubectl deck list --forwards shows it; --all stops every forward. -n limits the
match to a namespace, and is needed when the name matches forwards in more than one; --context limits it to the forwards
of that context. No call goes to the cluster.

deck asks before it stops anything; --yes answers for a script, and with no terminal and no --yes it refuses. Only the
named forward stops: the deck that holds it is asked to stop it, keeps running with its other forwards and says so.

A deck that does not answer (an older one, a hung process) can only be stopped as a whole. stop asks before it does,
naming the forwards that stop with it; --yes does not answer this question, --force does. It signals only a process it
has verified: the record's lock is held, the process runs kubectl-deck and it listens on the port of one of its records.
A record whose lock no deck holds is removed, and nothing is signalled. On Windows the process is ended at once.`,
		Example: `  kubectl deck stop grafana
  kubectl deck stop svc/headlamp -n headlamp
  kubectl deck stop pod/web-0 -n team --yes
  kubectl deck stop --all`,
		Args: func(_ *cobra.Command, args []string) error {
			if all == (len(args) == 1) || len(args) > 1 {
				return usageError{"name one forward to stop, or pass --all"}
			}
			return nil
		},
		ValidArgsFunction: func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			return a.completeForwards(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if !yes && !a.terminal() {
				return usageError{noStopTerminal}
			}
			name := ""
			if !all {
				name = args[0]
			}
			return a.runStop(cmd, name, yes, force)
		},
	}
	cmd.SetFlagErrorFunc(usageFlagError)
	cmd.Flags().BoolVar(&all, stopAllFlag, false, "stop every forward that is up, in every terminal")
	cmd.Flags().BoolVar(&force, stopForceFlag, false, "when a deck does not answer, end that whole deck without asking")
	cmd.Flags().BoolVar(&yes, stopYesFlag, false, "do not ask to confirm (for scripts)")
	return cmd
}

func (a *app) completeForwards(cmd *cobra.Command) []string {
	var names []string
	for _, r := range a.forwardSession().Locks.List(cmd.Context()) {
		if r.Entry != "" && !slices.Contains(names, r.Entry) {
			names = append(names, r.Entry)
		}
	}
	return names
}

// runStop stops the forwards the name matches, or all of them when the name is empty.
func (a *app) runStop(cmd *cobra.Command, name string, yes, force bool) error {
	ctx := cmd.Context()
	locks := a.forwardSession().Locks
	records := locks.List(ctx)
	chosen, err := chooseForwards(records, name, *a.flags.Namespace, *a.flags.Context)
	if err != nil {
		return err
	}
	sayNewName(cmd.ErrOrStderr(), name, chosen)
	if len(chosen) == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "no forward is up")
		return nil
	}
	in := bufio.NewReader(cmd.InOrStdin())
	if !yes && !confirmStop(in, cmd.ErrOrStderr(), chosen) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "nothing was stopped")
		return nil
	}
	results := a.stopForwards(ctx, locks, chosen)
	if err := ctx.Err(); err != nil {
		return err // cancelled while waiting: no deck is ended, --force or not
	}
	ask := !yes && a.terminal()
	results = a.endUnanswered(ctx, locks, results, func(silent []lock.Record) bool {
		return (force || ask && confirmWholeDeck(in, cmd.ErrOrStderr(), silent, records)) && ctx.Err() == nil
	})
	return reportStops(cmd.OutOrStdout(), results)
}

// endUnanswered offers to end the whole decks that did not answer for their forwards, and ends them when allowed says so.
func (a *app) endUnanswered(ctx context.Context, locks lock.Store, results []stopper.Result, allowed func([]lock.Record) bool) []stopper.Result {
	var answered []stopper.Result
	var silent []lock.Record
	for _, r := range results {
		if r.Outcome == stopper.Unanswered {
			silent = append(silent, r.Record)
		} else {
			answered = append(answered, r)
		}
	}
	if len(silent) == 0 {
		return results
	}
	if allowed(silent) {
		return append(answered, a.newStopper(locks).Stop(ctx, silent)...)
	}
	for i := range results {
		if results[i].Outcome == stopper.Unanswered {
			results[i].Outcome = stopper.NotStopped
			results[i].Why += "; pass --force to end that whole deck"
		}
	}
	return results
}

// sayNewName notes that the name asked for is one the entry had before it was renamed.
func sayNewName(w io.Writer, name string, chosen []lock.Record) {
	if name == "" || len(chosen) == 0 {
		return
	}
	r := chosen[0]
	sayRenamed(w, name, entry.Entry{Name: r.Entry, Base: r.Base, Key: r.Former})
}

// stopForwards stops the records. From the menu's prompt the menu ends its own forwards itself, since a deck never
// signals itself; the others are stopped as ever.
func (a *app) stopForwards(ctx context.Context, locks lock.Store, chosen []lock.Record) []stopper.Result {
	var done []stopper.Result
	others := chosen
	if a.menu != nil {
		others = nil
		for _, r := range chosen {
			if r.PID == os.Getpid() && a.menu.ownStop(r.Stem) == nil {
				done = append(done, stopper.Result{Record: r, Outcome: stopper.Stopped})
			} else {
				others = append(others, r)
			}
		}
	}
	if len(others) == 0 {
		return done
	}
	return append(done, a.newAsker(locks).Ask(ctx, others)...)
}

// chooseForwards are the records the name means: all of them for an empty name, else those of the entry of that name,
// else those of the target written kind/name. A namespace and a context narrow the choice.
func chooseForwards(records []lock.Record, name, namespace, contextName string) ([]lock.Record, error) {
	within := keepRecords(records, func(r lock.Record) bool {
		return (namespace == "" || r.Namespace == namespace) && (contextName == "" || r.Context == contextName)
	})
	if name == "" {
		return within, nil
	}
	found := entry.ByName(within, name, func(r lock.Record) entry.Names {
		return entry.Names{Name: r.Entry, Base: r.Base, Former: r.Former}
	})
	if ref, err := entry.ParseRef(name); len(found) == 0 && err == nil {
		found = keepRecords(within, func(r lock.Record) bool { return targets(r, ref) })
	}
	return found, oneNamespace(found, name)
}

// targets says whether the record forwards to the object.
func targets(r lock.Record, ref entry.Ref) bool {
	written := r.As
	if written == "" {
		written = r.Target
	}
	got, err := entry.ParseRef(written)
	return err == nil && got == ref
}

// oneNamespace refuses a name with no match, or with matches in more than one namespace.
func oneNamespace(found []lock.Record, name string) error {
	if len(found) == 0 {
		return fmt.Errorf("no forward of %q is up; run kubectl deck list --forwards", sanitize.Line(name))
	}
	var spaces []string
	for _, r := range found {
		if !slices.Contains(spaces, r.Namespace) {
			spaces = append(spaces, r.Namespace)
		}
	}
	if len(spaces) > 1 {
		return fmt.Errorf("%q is up in more than one namespace (%s); add -n <namespace>", sanitize.Line(name), sanitize.Line(strings.Join(spaces, ", ")))
	}
	return nil
}

func keepRecords(records []lock.Record, keep func(lock.Record) bool) []lock.Record {
	var out []lock.Record
	for _, r := range records {
		if keep(r) {
			out = append(out, r)
		}
	}
	return out
}

// recordWords names the forward of a record in one line.
func recordWords(r lock.Record) string {
	v := newForwardView(session.LiveForward{Record: r})
	words := []string{v.name()}
	if v.Entry != "" {
		words = append(words, v.where())
	}
	words = append(words, fmt.Sprintf("port %d", v.Port), fmt.Sprintf("pid %d", v.PID))
	if v.Terminal != "" {
		words = append(words, v.Terminal)
	}
	return strings.Join(words, ", ")
}

// confirmStop lists what stops and reads a yes. A stale record stops nothing, so with only stale records there is nothing
// to ask.
func confirmStop(in *bufio.Reader, w io.Writer, chosen []lock.Record) bool {
	live := keepRecords(chosen, func(r lock.Record) bool { return r.State != lock.Stale })
	if len(live) == 0 {
		return true
	}
	_, _ = fmt.Fprintln(w, "Stop these forwards?")
	writeRecords(w, live)
	return readYes(in, w)
}

// confirmWholeDeck says which decks did not answer and what else ends with them, and reads a yes.
func confirmWholeDeck(in *bufio.Reader, w io.Writer, silent, all []lock.Record) bool {
	_, _ = fmt.Fprintln(w, "The deck that holds these did not answer:")
	writeRecords(w, silent)
	if others := lock.AlsoHeld(all, silent); len(others) > 0 {
		_, _ = fmt.Fprintln(w, "It also holds these, which stop with it:")
		writeRecords(w, others)
	}
	_, _ = fmt.Fprintln(w, "Stop the whole deck?")
	return readYes(in, w)
}

func writeRecords(w io.Writer, records []lock.Record) {
	for _, r := range records {
		_, _ = fmt.Fprintln(w, "  "+sanitize.Line(recordWords(r)))
	}
}

// readYes prompts and reads one line of at most maxConfirm bytes.
func readYes(in *bufio.Reader, w io.Writer) bool {
	_, _ = fmt.Fprint(w, "y/N: ")
	answer, err := readLine(in, maxConfirm)
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	return isYes(answer)
}

// readLine reads up to the end of a line or limit bytes, leaving what follows for the next question.
func readLine(in *bufio.Reader, limit int) (string, error) {
	var line []byte
	for len(line) < limit {
		b, err := in.ReadByte()
		if err != nil {
			return string(line), err
		}
		line = append(line, b)
		if b == '\n' {
			break
		}
	}
	return string(line), nil
}

func isYes(answer string) bool {
	a := strings.ToLower(strings.TrimSpace(answer))
	return a == "y" || a == confirmWord
}

// stopWords says what happened to one forward.
func stopWords(r stopper.Result) string {
	what := sanitize.Line(recordWords(r.Record))
	switch r.Outcome {
	case stopper.Stopped:
		return "stopped " + what
	case stopper.Stale:
		return fmt.Sprintf("removed the stale record of %s: %s; nothing was signalled", what, sanitize.Line(r.Why))
	}
	return fmt.Sprintf("not stopped: %s: %s", what, sanitize.Line(r.Why))
}

// reportStops prints a line for each forward and fails when one is left running.
func reportStops(w io.Writer, results []stopper.Result) error {
	left := 0
	for _, r := range results {
		_, _ = fmt.Fprintln(w, stopWords(r))
		if r.Outcome == stopper.NotStopped {
			left++
		}
	}
	if left > 0 {
		return fmt.Errorf("%d of %d forwards were not stopped", left, len(results))
	}
	return nil
}

// asker is the stopper that asks, with its own short wait for an answer.
func asker(locks lock.Store) stopper.Stopper {
	s := stopper.New(locks)
	s.Wait = stopper.DefaultAnswer
	return s
}
