package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// The states of an entry that up reports.
const (
	upUp      = "up"
	upReused  = "up (held by another deck)"
	upLink    = "link"
	upFailed  = "failed"
	upSkipped = "skipped"
	upReady   = "ready"
	upWaiting = forward.Waiting
)

const upNeedsContext = "up needs --context <name>: it is made for scripts, and a script must never act on whatever context happens to be current"

const upProduction = "this context is production in the settings, so up does not forward unless --forward is given; no credential is copied either way"

// upLine is one entry as up reports it.
type upLine struct {
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty"`
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	// Changed marks a line written again because the address is no longer the one said before.
	Changed bool `json:"changed,omitempty"`
}

// errUpFailed ends an up whose forwards did not all start; the lines already said which.
var errUpFailed = errors.New("not every forward started; see the failed lines")

func (a *app) upCmd() *cobra.Command {
	var tags []string
	var o upOptions
	cmd := &cobra.Command{
		Use:   "up [name...] [-- command [args...]]",
		Short: "Start the forwards of entries for a script, with no menu and no browser",
		Long: `Start the port-forwards of the named entries, and of every entry that has all the tags given with --tag, and hold
them until Ctrl-C or SIGTERM. It opens no menu and no browser and copies nothing to the clipboard. --context is
required: a script must never act on whatever context is current.

With --on-first-use, or for an entry whose settings say start on-first-use, up binds the local port at once and starts
the forward on the first connection to it; the line says "waiting for first use".

up waits until the app behind each forward answers, when the forward is known to lead to a web app: the entry has a
path, it comes from the catalog, its port's name or appProtocol says http, https, web, ui, http2, h2c or
kubernetes.io/h2c, or --health-path is given. Any other forward, such as a database, is ready when it is up. An answer
is a status below 500, so a redirect or a login wall counts.
--health-path asks another path. --wait-timeout (default 2m) is a safety net: an app that has not answered by then is
failed, with what was last seen, and its forward stopped; 0 does not wait. A forward that starts on first use is not
waited for.

up then prints one line per entry on standard output, with its name,
address and state separated by tabs, and a last line "ready". A script waits for that line. -o json prints the same as one
JSON object per line. -o env prints DECK_<NAME>_URL=<url> for each forward that is up, then "# ready", and holds them like
up does: a CI job runs it in the background, waits for that line and takes the variables. With -o env any entry that
fails ends up with status 1 and no "# ready". A forward another deck already holds is used as it is; when that deck ends, up takes the forward
over, on the same local port when it is free, and says so on standard error. A link entry is only printed, and a command
entry is not run. Changes of a forward's state after "ready" go to standard error.

With -- and a command, up starts the forwards, waits until every app answers, then runs the command with its input and
output attached. If one cannot come up, the command does not run. The command's environment has DECK_<NAME>_URL and
DECK_<NAME>_PORT for each forward, <NAME> being the entry name uppercased with every other character turned into "_";
two names that give the same variables are refused. SIGINT and SIGTERM go to the command; an
interrupt the terminal gives it anyway is not sent again, and otherwise a second SIGINT ends deck and leaves the command
running. When it exits, up
stops the forwards it started and exits with the command's status. The lines up prints go to standard error.

Exit status: 0 after a clean stop, 1 when a forward failed to start (the others stay up until you stop up; when none
started, up ends at once) or one could not be taken over (up ends at once), 2 for a usage error, 3 when nothing
matched. In a context the settings mark as production, up refuses without --forward. With -- and a command, a forward that cannot be taken over does not end up: it is said on standard error, the
command goes on, and up exits with the command's status.`,
		Example: `  kubectl deck up grafana --context homelab
  kubectl deck up --tag lab --context homelab -o json
  kubectl deck up grafana --context homelab -o env > urls.env &
  kubectl deck up grafana prometheus --context staging -n monitoring
  kubectl deck up grafana --context homelab --health-path /api/health -- ./smoke-test.sh
  kubectl deck up grafana --context homelab -- sh -c 'curl -sf "$DECK_GRAFANA_URL"'`,
		Args: cobra.ArbitraryArgs,
		ValidArgsFunction: func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			if cmd.ArgsLenAtDash() >= 0 {
				return nil, cobra.ShellCompDirectiveDefault
			}
			return a.completeNames(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			names, command, err := splitAtDash(args, cmd.ArgsLenAtDash())
			if err != nil {
				return err
			}
			if err := checkUpOutput(o.output, command); err != nil {
				return err
			}
			want, err := a.checkUp(names, tags, o)
			if err != nil {
				return err
			}
			return a.runUp(cmd, names, want, command, o)
		},
	}
	addTagFlag(cmd, &tags, "also start every entry that has all the given tags (repeat the flag, or separate with commas)")
	cmd.Flags().StringVarP(&o.output, "output", "o", outputText, "output format: text, json or env (DECK_<NAME>_URL lines for CI)")
	cmd.Flags().BoolVar(&o.onFirstUse, "on-first-use", false, "bind each local port at once and start each forward on the first connection to it")
	cmd.Flags().StringVar(&o.healthPath, healthPathFlag, "", "wait for this path of each app to answer, in place of the path of its entry")
	cmd.Flags().DurationVar(&o.wait, waitTimeoutFlag, waitTimeout, "give up on an app that has not answered after this long (a safety net); 0 does not wait")
	cmd.Flags().BoolVar(&a.forward, "forward", false, "forward even in a context the settings mark as production, where up refuses without it; no credential is copied or sent")
	cmd.SetFlagErrorFunc(usageFlagError)
	return cmd
}

// upOptions are the flags of up.
type upOptions struct {
	output     string
	onFirstUse bool
	healthPath string
	wait       time.Duration
}

// checkUpProduction refuses to start forwards in a production context that did not ask for them with --forward.
func (a *app) checkUpProduction(s *session.Session) error {
	if s.Production() && !a.forward {
		return usageError{upProduction}
	}
	return nil
}

// usageFlagError makes a bad flag a usage error, so it exits with status 2.
func usageFlagError(_ *cobra.Command, err error) error { return usageError{err.Error()} }

// checkUpOutput refuses an output form up does not have, and env with a command, which has the variables itself.
func checkUpOutput(output string, command []string) error {
	switch {
	case output != outputText && output != outputJSON && output != outputEnv:
		return usageError{fmt.Sprintf("--output must be %s, %s or %s", outputText, outputJSON, outputEnv)}
	case output == outputEnv && len(command) > 0:
		return usageError{"-o " + outputEnv + " holds the forwards and cannot be combined with --; the command gets the variables without it"}
	}
	return nil
}

func (a *app) checkUp(names, tags []string, o upOptions) ([]string, error) {
	switch {
	case *a.flags.Context == "":
		return nil, usageError{upNeedsContext}
	case len(names) == 0 && len(tags) == 0:
		return nil, usageError{"up needs at least one entry name, or --tag"}
	}
	if err := checkWaitFlags(o.healthPath, o.wait); err != nil {
		return nil, err
	}
	return tagFlag(tags)
}

func (a *app) runUp(cmd *cobra.Command, names, tags, command []string, o upOptions) error {
	ctx := cmd.Context()
	s, err := a.clusterSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer s.Close()
	if err := a.checkUpProduction(s); err != nil {
		return err
	}
	sayWaitOnce(cmd.ErrOrStderr(), s)
	m, err := s.Load(ctx)
	if err != nil {
		return err
	}
	printNotes(cmd.ErrOrStderr(), m)
	entries, err := a.upEntries(cmd.ErrOrStderr(), m, names, tags)
	if err != nil {
		return err
	}
	a.sayUnusedRoutes(ctx, cmd.ErrOrStderr(), s, m, entries)
	report := upReport{
		format: o.output, errOut: cmd.ErrOrStderr(),
		wait: appWait{path: o.healthPath, timeout: o.wait, check: a.appAnswers},
	}
	if len(command) > 0 {
		startNow(cmd.ErrOrStderr(), s, entries, o.onFirstUse)
		return a.runWith(cmd, s, entries, command, report)
	}
	s.HonorStart = true
	if o.onFirstUse {
		startOnFirstUse(entries)
	}
	return a.holdUp(cmd, s, entries, report)
}

// holdUp starts the forwards, says they are ready and holds them until the run is told to end.
func (a *app) holdUp(cmd *cobra.Command, s *session.Session, entries []entry.Entry, report upReport) error {
	ctx := cmd.Context()
	if report.format == outputEnv {
		if err := checkEnvNames(entries); err != nil {
			return err
		}
	}
	lines, last, err := startAndReport(ctx, s, entries, report.to(cmd.OutOrStdout(), upLine{State: upReady}))
	if errors.Is(err, errEndedEarly) {
		return a.endUp(cmd, s, nil)
	}
	if err != nil {
		return err
	}
	failed := failedStart(lines)
	// A job that reads variables must not go on with one missing, so env ends on any failure.
	if failed != nil && (s.RunningForwards() == 0 || report.format == outputEnv) {
		return a.endUp(cmd, s, failed)
	}
	following := followHeld(ctx, s, entries, lines)
	said := &saidAddresses{out: cmd.OutOrStdout(), format: report.format, lines: lines}
	lost := watchUp(ctx, upWatch{w: cmd.ErrOrStderr(), s: s, entries: entries, last: last, f: following, failed: endOnFailure, said: said})
	following.stop() // a take over that is under way ends before the forwards are stopped
	if lost != nil {
		failed = lost
	}
	return a.endUp(cmd, s, failed)
}

// errEndedEarly is that of a run told to end while the forwards were starting.
var errEndedEarly = errors.New("ended while the forwards were starting")

// upReport is how up says what it started: where the lines go, in which form, and how it waits for the apps.
type upReport struct {
	// out takes the lines, errOut what is said while waiting.
	out, errOut io.Writer
	// format is the form of the lines: text, json or env.
	format string
	wait   appWait
	// tail are lines written after those of the entries.
	tail []upLine
}

// to is the report written to out, with the tail after the lines.
func (r upReport) to(out io.Writer, tail ...upLine) upReport {
	r.out, r.tail = out, tail
	return r
}

// write writes the lines of the entries, then the tail. env writes nothing when an entry failed: the failures are
// said on errOut instead.
func (r upReport) write(lines []upLine) error {
	if r.format == outputEnv && failedStart(lines) != nil {
		for _, l := range lines {
			if l.State == upFailed {
				_ = writeUpLine(r.errOut, l, outputText)
			}
		}
		return nil
	}
	return writeUpLines(r.out, slices.Concat(lines, r.tail), r.format)
}

// startAndReport starts every entry, waits for the apps and writes their lines, then those of the tail. It returns the
// lines with the states the forwards had before they were written: whatever reacts to a line may change a state at once,
// and that change must not be taken as the starting state. A run told to end meanwhile writes nothing.
func startAndReport(ctx context.Context, s *session.Session, entries []entry.Entry, r upReport) ([]upLine, []forward.Status, error) {
	lines := startAll(ctx, s, entries)
	if ctx.Err() == nil {
		awaitApps(ctx, r.errOut, s, entries, lines, r.wait)
	}
	if ctx.Err() != nil {
		return nil, nil, errEndedEarly
	}
	last := statuses(s, entries)
	return lines, last, r.write(lines)
}

// endUp stops the forwards, releases their locks and says so when a termination signal ended the run.
func (a *app) endUp(cmd *cobra.Command, s *session.Session, result error) error {
	s.Close()
	a.sayTerminated(cmd.ErrOrStderr())
	return result
}

func failedStart(lines []upLine) error {
	if slices.ContainsFunc(lines, func(l upLine) bool { return l.State == upFailed }) {
		return errUpFailed
	}
	return nil
}

// upEntries are the named entries, then the entries that have every tag and are not hidden. A name that matches no
// entry, and nothing matching at all, end up before anything is started.
func (a *app) upEntries(errOut io.Writer, m *session.Menu, names, tags []string) ([]entry.Entry, error) {
	var out []entry.Entry
	add := func(e entry.Entry) {
		if !slices.ContainsFunc(out, func(x entry.Entry) bool { return x.Name == e.Name }) {
			out = append(out, e)
		}
	}
	for _, name := range names {
		e, err := find(m.Entries, name, *a.flags.Namespace)
		var none noEntryError
		if errors.As(err, &none) {
			return nil, notFoundError{err.Error()}
		}
		if err != nil {
			return nil, err
		}
		sayRenamed(errOut, name, e)
		add(e)
	}
	if len(tags) > 0 {
		for _, e := range withTags(m.Entries, tags) {
			if !e.Hide {
				add(e)
			}
		}
	}
	if len(out) == 0 {
		return nil, notFoundError{"no entry has the tags " + sanitize.Line(strings.Join(tags, ", "))}
	}
	return out, nil
}

// startOnFirstUse marks every entry to start on its first use, as --on-first-use asks.
func startOnFirstUse(entries []entry.Entry) {
	for i := range entries {
		entries[i].Start = entry.StartOnFirstUse
	}
}

// startNow has every forward start at once, whatever its entry or --on-first-use asks, because a command is about to
// use them; it says so when that overrides one of them.
func startNow(errOut io.Writer, s *session.Session, entries []entry.Entry, onFirstUse bool) {
	s.HonorStart = false
	overrides := func(e entry.Entry) bool {
		return e.Kind == entry.KindForward && (onFirstUse || e.Start == entry.StartOnFirstUse)
	}
	if slices.ContainsFunc(entries, overrides) {
		_, _ = fmt.Fprintln(errOut, "up -- starts every forward now, not on its first use, so that the command finds them up")
	}
}

// startAll starts the entries and returns their lines in the order given. Entries that share a forward start one after
// another, so the second finds the first; the others start together.
func startAll(ctx context.Context, s *session.Session, entries []entry.Entry) []upLine {
	lines := make([]upLine, len(entries))
	var wg sync.WaitGroup
	for _, group := range groupsByForward(entries) {
		wg.Add(1)
		safego.Go(func() {
			defer wg.Done()
			for _, i := range group {
				lines[i] = startOneUp(ctx, s, entries[i])
			}
		})
	}
	wg.Wait()
	return lines
}

// groupsByForward are the positions of the entries, those that share a forward together.
func groupsByForward(entries []entry.Entry) [][]int {
	byKey := map[string]int{}
	var groups [][]int
	for i, e := range entries {
		key := strings.Join([]string{e.Namespace, e.Target, string(e.RemotePort), fmt.Sprint(e.LocalPort)}, "\x00")
		at, ok := byKey[key]
		if !ok {
			at, byKey[key] = len(groups), len(groups)
			groups = append(groups, nil)
		}
		groups[at] = append(groups[at], i)
	}
	return groups
}

// forUp is the entry as up starts it: with no login, which it never reads.
func forUp(e entry.Entry) entry.Entry {
	e.Credential, e.LoginHint, e.User = nil, "", ""
	return e
}

// keepClosed is up's gate: it opens no browser.
func keepClosed(context.Context, string) session.Verdict { return session.Verdict{} }

// startOneUp starts the forward of one entry. It opens no browser and reads no credential.
func startOneUp(ctx context.Context, s *session.Session, e entry.Entry) upLine {
	line := upLine{Name: e.Name}
	switch {
	case e.Disabled != "":
		line.State, line.Error = upFailed, e.Disabled
		return line
	case e.Kind == entry.KindURL:
		line.State, line.Address = upLink, e.URL
		return line
	case e.Kind != entry.KindForward:
		line.State, line.Error = upSkipped, "a command entry is not run by up"
		return line
	}
	res, err := s.OpenGated(ctx, forUp(e), keepClosed)
	switch {
	case err != nil:
		line.State, line.Error = upFailed, err.Error()
	case res.Reused:
		line.State, line.Address = upReused, res.Address
	case res.Unused:
		line.State, line.Address = string(upWaiting), res.Address
	default:
		line.State, line.Address = upUp, res.Address
	}
	return line
}

// writeUpLines prints the lines: tab-separated text, one JSON object to a line, or variables.
func writeUpLines(w io.Writer, lines []upLine, format string) error {
	for _, l := range lines {
		if err := writeUpLine(w, l, format); err != nil {
			return err
		}
	}
	return nil
}

func writeUpLine(w io.Writer, l upLine, format string) error {
	switch format {
	case outputJSON:
		return writeJSONLine(w, l)
	case outputEnv:
		return writeEnvLine(w, l)
	}
	if l.State == upReady {
		_, err := fmt.Fprintln(w, upReady)
		return err
	}
	state := l.State
	if l.Changed {
		state += ", address changed"
	}
	if l.Error != "" {
		state += ": " + sanitize.Line(l.Error)
	}
	_, err := fmt.Fprintf(w, "%s\t%s\t%s\n", cell(l.Name), cell(l.Address), state)
	return err
}

func statuses(s *session.Session, entries []entry.Entry) []forward.Status {
	out := make([]forward.Status, len(entries))
	for i, e := range entries {
		out[i] = s.Status(e)
	}
	return out
}

// upWatch is what watchUp watches and where it says what it sees.
type upWatch struct {
	w       io.Writer
	s       *session.Session
	entries []entry.Entry
	last    []forward.Status
	f       *following
	// failed is given a forward that could not be taken over; its error ends the watch.
	failed func(error) error
	// said says again an address that changes; nil says nothing.
	said *saidAddresses
}

// watchUp says on u.w when the state of a forward changes, and when one held by another deck passes to this one or to
// another, until the context ends. A forward that could not be taken over is given to u.failed, and its error ends the
// watch. An address that changes is said again by u.said.
func watchUp(ctx context.Context, u upWatch) error {
	w, s, entries, last, f, failed, said := u.w, u.s, u.entries, u.last, u.f, u.failed, u.said
	for {
		said.again(s, entries)
		select {
		case <-ctx.Done():
			return nil
		case ev := <-f.events:
			if err := f.hear(w, ev, entries, s, last, failed); err != nil {
				return err
			}
		case <-s.Changes():
			// The last forward was stopped elsewhere and none is watched: there is nothing left to stay up for.
			if sayStopped(w, s, entries, last) && s.RunningForwards() == 0 && len(f.held) == 0 {
				return nil
			}
		}
		sayChanges(w, s, entries, last, f.held)
	}
}

// hear says what an event of a followed forward brought.
func (f *following) hear(w io.Writer, ev upEvent, entries []entry.Entry, s *session.Session, last []forward.Status, failed func(error) error) error {
	if ev.err != nil {
		return failed(ev.err)
	}
	// The state is read before the line is printed: whatever reacts to the line may change it at once.
	if ev.taken {
		f.takenOver(ev.group, entries, s, last)
	}
	if ev.words != "" {
		_, _ = fmt.Fprintf(w, "%s: %s\n", sanitize.Line(entries[ev.group[0]].Name), sanitize.Line(ev.words))
	}
	return nil
}

// endOnFailure ends the watch on a forward that could not be taken over, as up without a command does.
func endOnFailure(err error) error { return err }

// saidAddresses are the lines up wrote, so that an address that changes is said again where it was said first.
type saidAddresses struct {
	out    io.Writer
	format string
	lines  []upLine
}

// again writes the line of each entry whose forward answers on another address than the one said last.
func (a *saidAddresses) again(s *session.Session, entries []entry.Entry) {
	if a == nil {
		return
	}
	for i, e := range entries {
		now := s.Address(e)
		if now == "" || a.lines[i].Address == "" || now == a.lines[i].Address {
			continue
		}
		a.lines[i].Address, a.lines[i].Changed = now, true
		if s.Status(e).State != "" {
			a.lines[i].State = upUp // taken over: this deck holds it now
		}
		// A reader that went away is not a reason to stop holding the forwards.
		_ = writeUpLine(a.out, a.lines[i], a.format)
	}
}

// sayStopped writes a line for each forward another terminal stopped, and says whether there was one.
func sayStopped(w io.Writer, s *session.Session, entries []entry.Entry, last []forward.Status) bool {
	notes := s.TakeStopNotes()
	for _, n := range notes {
		_, _ = fmt.Fprintln(w, sanitize.Line(n.Words()))
		for i, e := range entries {
			if s.Stem(e) == n.Stem {
				last[i] = forward.Status{}
			}
		}
	}
	return len(notes) > 0
}

// sayChanges writes the state of each forward that changed; a forward another deck holds has none here.
func sayChanges(w io.Writer, s *session.Session, entries []entry.Entry, last []forward.Status, held map[int]bool) {
	for i, e := range entries {
		if st := s.Status(e); !held[i] && st.State != "" && st != last[i] {
			last[i] = st
			_, _ = fmt.Fprintf(w, "%s: %s\n", sanitize.Line(e.Name), statusLine(st))
		}
	}
}
