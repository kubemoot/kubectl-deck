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
	// maxConfirm bounds the answer read from standard input.
	maxConfirm = 16
	// confirmWord is the long form of the yes the question takes.
	confirmWord = "yes"
	// noStopTerminal is why stop does not run with nobody to ask.
	noStopTerminal = "kubectl deck stop asks to confirm; with no terminal, pass --yes"
)

func (a *app) stopCmd() *cobra.Command {
	var all, yes bool
	cmd := &cobra.Command{
		Use:   "stop <entry | kind/name>",
		Short: "Stop forwards that are up, in this or another terminal",
		Long: `Stop the port-forwards deck holds, whichever terminal runs them. Name an entry, or a target such as
svc/grafana, deploy/api or pod/web-0 as kubectl deck list --forwards shows it; --all stops every forward. -n limits the
match to a namespace, and is needed when the name matches forwards in more than one; --context limits it to the forwards
of that context. No call goes to the cluster.

deck asks before it stops anything; --yes answers for a script, and with no terminal and no --yes it refuses. It signals
only a process it has verified: the record's lock is held, the process runs kubectl-deck and it listens on the port of
one of its records. A record whose lock no deck holds is removed, and nothing is signalled. A deck that is signalled stops
all its forwards and exits (a menu says why in its terminal), and the confirmation names the others that stop with it.
On Windows the process is ended at once.`,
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
			return a.runStop(cmd, name, yes)
		},
	}
	cmd.SetFlagErrorFunc(usageFlagError)
	cmd.Flags().BoolVar(&all, stopAllFlag, false, "stop every forward that is up, in every terminal")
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
func (a *app) runStop(cmd *cobra.Command, name string, yes bool) error {
	ctx := cmd.Context()
	locks := a.forwardSession().Locks
	records := locks.List(ctx)
	chosen, err := chooseForwards(records, name, *a.flags.Namespace, *a.flags.Context)
	if err != nil {
		return err
	}
	if len(chosen) == 0 {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "no forward is up")
		return nil
	}
	if !yes && !confirmStop(cmd.InOrStdin(), cmd.ErrOrStderr(), chosen, records) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "nothing was stopped")
		return nil
	}
	return reportStops(cmd.OutOrStdout(), a.stopForwards(ctx, locks, chosen))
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
	return append(done, a.newStopper(locks).Stop(ctx, others)...)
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
	found := keepRecords(within, func(r lock.Record) bool { return r.Entry == name })
	if len(found) == 0 {
		found = keepRecords(within, func(r lock.Record) bool { return strings.EqualFold(r.Entry, name) })
	}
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

// confirmStop lists what stops, the chosen forwards and the others their decks hold, and reads a yes. A stale record
// stops nothing, so with only stale records there is nothing to ask.
func confirmStop(in io.Reader, w io.Writer, chosen, all []lock.Record) bool {
	live := keepRecords(chosen, func(r lock.Record) bool { return r.State != lock.Stale })
	if len(live) == 0 {
		return true
	}
	_, _ = fmt.Fprintln(w, "Stop these forwards?")
	for _, r := range live {
		_, _ = fmt.Fprintln(w, "  "+sanitize.Line(recordWords(r)))
	}
	if others := lock.AlsoHeld(all, chosen); len(others) > 0 {
		_, _ = fmt.Fprintln(w, "The same deck also holds these, which stop with it:")
		for _, r := range others {
			_, _ = fmt.Fprintln(w, "  "+sanitize.Line(recordWords(r)))
		}
	}
	_, _ = fmt.Fprint(w, "y/N: ")
	answer, err := bufio.NewReader(io.LimitReader(in, maxConfirm)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	return isYes(answer)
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
