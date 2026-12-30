package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/safego"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	envPrefix  = "DECK_"
	envURL     = "_URL"
	envPort    = "_PORT"
	upNoneToDo = "up -- needs a command after --"
	// exitInterrupted is the exit status when a signal ended deck before the command ran, as a shell tells it.
	exitInterrupted = 130
)

// commandExit ends deck with the exit status of the command it ran, with nothing more to say.
type commandExit struct{ code int }

func (e commandExit) Error() string { return "the command exited with status " + strconv.Itoa(e.code) }

// splitAtDash separates the names before -- from the command after it; dash is -1 when there is no --.
func splitAtDash(args []string, dash int) (names, command []string, err error) {
	if dash < 0 {
		return args, nil, nil
	}
	if dash == len(args) {
		return nil, nil, usageError{upNoneToDo}
	}
	return args[:dash], args[dash:], nil
}

// envName is the entry's name as it appears in an environment variable: uppercased, with every character that is not an
// ASCII letter or digit turned into an underscore.
func envName(name string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		case r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		}
		return '_'
	}, name)
}

// checkEnvNames refuses two forwards whose names give the same variables.
func checkEnvNames(entries []entry.Entry) error {
	taken := map[string]string{}
	for _, e := range entries {
		if e.Kind != entry.KindForward {
			continue
		}
		key := envName(e.Name)
		if other, ok := taken[key]; ok {
			return usageError{fmt.Sprintf("%q and %q both give %s%s%s; rename one of them",
				sanitize.Line(other), sanitize.Line(e.Name), envPrefix, key, envURL)}
		}
		taken[key] = e.Name
	}
	return nil
}

// commandEnv is the address and local port of each forward, as variables for the command.
func commandEnv(entries []entry.Entry, lines []upLine) []string {
	var env []string
	for i, e := range entries {
		if e.Kind != entry.KindForward {
			continue
		}
		key := envPrefix + envName(e.Name)
		env = append(env, key+envURL+"="+lines[i].Address, key+envPort+"="+strconv.Itoa(portOf(lines[i].Address)))
	}
	return env
}

// childSignals are the signals deck passes to the command. A terminal sends Ctrl+C to the command along with deck, so
// at a terminal an interrupt is not passed on a second time, and the command decides what a repeated one means.
func childSignals(terminal bool) (<-chan os.Signal, func()) {
	wanted := []os.Signal{syscall.SIGTERM}
	if !terminal {
		wanted = append(wanted, os.Interrupt)
	}
	ch := make(chan os.Signal, len(wanted)+1)
	signal.Notify(ch, wanted...)
	return ch, func() { signal.Stop(ch) }
}

// atATerminal says whether a person's terminal is on the command line's input or error stream.
func (a *app) atATerminal() bool {
	for _, stream := range []any{a.streams.In, a.streams.Err} {
		if f, ok := stream.(*os.File); ok && isTerminal(f) {
			return true
		}
	}
	return false
}

// runWith starts the forwards and, when every one is up, runs the command beside them; it stops the forwards it started
// when the command ends and ends with the command's exit status.
func (a *app) runWith(cmd *cobra.Command, s *session.Session, entries []entry.Entry, command []string, asJSON bool) error {
	if err := checkEnvNames(entries); err != nil {
		return err
	}
	if _, err := execx.LookPath(command[0]); err != nil {
		return fmt.Errorf("%s cannot be run: it was not found", sanitize.Line(command[0]))
	}
	// The signals are taken before the forwards start, so none that arrives meanwhile is lost to the command.
	signals, stopSignals := childSignals(a.atATerminal())
	defer stopSignals()
	ctx := cmd.Context()
	lines, last, err := startAndReport(ctx, cmd.ErrOrStderr(), s, entries, asJSON)
	if errors.Is(err, errEndedEarly) {
		return a.endUp(cmd, s, commandExit{exitInterrupted})
	}
	if err != nil {
		return err
	}
	if failed := failedStart(lines); failed != nil {
		return a.endUp(cmd, s, failed)
	}
	beside := watchBeside(ctx, cmd.ErrOrStderr(), s, entries, lines, last, asJSON)
	status, err := execx.Attached(command, commandEnv(entries, lines), a.streams.In, a.streams.Out, a.streams.Err, signals)
	beside()
	if errors.Is(err, execx.ErrLeftRunning) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "a second interrupt: deck ends, and the command is left running")
		err = commandExit{exitInterrupted}
	}
	if err == nil && status != 0 {
		err = commandExit{status}
	}
	return a.endUp(cmd, s, err)
}

// watchBeside says on w what happens to the forwards while the command runs, taking over one whose holder ends, until the
// returned function is called.
func watchBeside(ctx context.Context, w io.Writer, s *session.Session, entries []entry.Entry, lines []upLine, last []forward.Status, asJSON bool) func() {
	// The command goes on when deck is told to end, until it ends itself.
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	following := followHeld(ctx, s, entries, lines)
	done := make(chan struct{})
	safego.Go(func() {
		defer close(done)
		// A forward that cannot be taken over is said, and the others are still watched: the command goes on.
		// The command's variables are final, since every forward started now; an address that changes all the same is
		// said where the first lines were.
		said := &saidAddresses{out: w, asJSON: asJSON, lines: slices.Clone(lines)}
		_ = watchUp(ctx, w, s, entries, last, following, func(err error) error {
			_, _ = fmt.Fprintln(w, sanitize.Line(err.Error()))
			return nil
		}, said)
	})
	return func() {
		cancel()
		<-done
		following.stop()
	}
}
