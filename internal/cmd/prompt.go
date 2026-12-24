package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"k8s.io/cli-runtime/pkg/genericclioptions"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// promptCommands are the subcommands the menu's prompt runs.
var promptCommands = []string{"open", "routes", "status", "annotate", "stop"}

// menuHold is what a command run from the menu's prompt has in place of its own session and terminal.
type menuHold struct {
	// ownStop stops a forward the menu holds, which no other process may be asked to.
	ownStop func(stem string) error
}

// release ends a command's session: it stops the forwards, except for a command of the prompt, whose session is the
// menu's.
func (a *app) release(s *session.Session) {
	if a.menu == nil {
		s.Close()
	}
}

// menuApp is an app whose commands run inside the menu: the menu's session, no terminal to ask on, and the menu's
// settings of the global flags.
func (a *app) menuApp(s *session.Session) *app {
	return &app{
		flags: genericclioptions.NewConfigFlags(false), getenv: a.getenv,
		newSession:  func(context.Context, io.Writer) (*session.Session, error) { return s, nil },
		liveSession: func() *session.Session { return s },
		newStopper:  a.newStopper, terminal: func() bool { return false }, inspect: a.inspect, routeBook: a.routeBook,
		publicInspect: a.publicInspect, menu: &menuHold{ownStop: s.StopForwardStem},
	}
}

// runPrompt runs a line typed at the menu's prompt with the same commands the command line has, and gives what it
// printed.
func (a *app) runPrompt(ctx context.Context, s *session.Session, line string) tui.CommandOutput {
	args, err := promptArgs(line)
	if err != nil {
		return tui.CommandOutput{Failed: err.Error()}
	}
	b := a.menuApp(s)
	var out lockedBuffer
	root := newRoot(b, Streams{In: strings.NewReader(""), Out: &out, Err: &out})
	// registering the global flags set their defaults, so the menu's own choices go in after it
	b.noBrowser, b.insecure, b.settingsFlag = a.noBrowser, a.insecure, a.settingsFlag
	// the namespace the menu was started for, unless the line names one; stop reads -n as a filter of the forwards, so
	// it gets none, as on the command line
	if len(s.Namespaces) > 0 && args[0] != "stop" {
		*b.flags.Namespace = s.Namespaces[0]
	}
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error { return menuFlags(cmd) }
	root.SetArgs(args)
	err = root.ExecuteContext(ctx)
	res := tui.CommandOutput{Lines: out.lines()}
	if err != nil {
		res.Failed = err.Error()
	}
	return res
}

// menuFlags refuses a global flag the menu cannot honor: the menu keeps its own cluster, kubeconfig and settings. -n is
// honored, and stop takes --context to choose among forwards.
func menuFlags(cmd *cobra.Command) error {
	var refused []string
	cmd.InheritedFlags().VisitAll(func(f *pflag.Flag) {
		if f.Changed && f.Name != "namespace" && (f.Name != "context" || cmd.Name() != "stop") {
			refused = append(refused, "--"+f.Name)
		}
	})
	if len(refused) > 0 {
		return usageError{strings.Join(refused, ", ") + " cannot change inside the menu; press x to switch the context"}
	}
	return nil
}

// promptArgs splits the line into arguments and refuses a command the prompt does not run.
func promptArgs(line string) ([]string, error) {
	args, err := splitCommandLine(line)
	switch {
	case err != nil:
		return nil, err
	case len(args) == 0:
		return nil, errors.New("type a command: " + strings.Join(promptCommands, ", "))
	case !slices.Contains(promptCommands, args[0]):
		return nil, fmt.Errorf("the prompt runs %s only, not %s; run it in a terminal", strings.Join(promptCommands, ", "), sanitize.Line(args[0]))
	}
	return args, nil
}

// splitCommandLine splits a line at spaces, keeping a quoted part, with single or double quotes, as one argument.
func splitCommandLine(line string) ([]string, error) {
	var l lineSplit
	for _, r := range line {
		l.take(r)
	}
	if l.quote != 0 {
		return nil, errors.New("a quote is not closed")
	}
	l.end()
	return l.args, nil
}

// lineSplit is the state of splitting a line.
type lineSplit struct {
	args    []string
	word    strings.Builder
	quote   rune
	started bool
}

func (l *lineSplit) end() {
	if l.started {
		l.args = append(l.args, l.word.String())
	}
	l.word.Reset()
	l.started = false
}

func (l *lineSplit) take(r rune) {
	switch {
	case l.quote != 0 && r == l.quote:
		l.quote = 0
	case l.quote == 0 && (r == '"' || r == '\''):
		l.quote, l.started = r, true
	case l.quote == 0 && unicode.IsSpace(r):
		l.end()
	default:
		l.word.WriteRune(r)
		l.started = true
	}
}

// lockedBuffer collects what a command prints on both its streams.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lockedBuffer) lines() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	text := strings.TrimRight(l.buf.String(), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// RunCommand runs a line of the menu's prompt.
func (c *controller) RunCommand(ctx context.Context, line string) tui.CommandOutput {
	if c.run == nil {
		return tui.CommandOutput{Failed: "this menu has no command prompt"}
	}
	return c.run(ctx, c.s, line)
}

// AnnotateLine is the command that shows the annotations of the Service of the entry at position i.
func (c *controller) AnnotateLine(i int) (string, error) {
	e, err := c.at(i)
	if err != nil {
		return "", err
	}
	name, ok := entry.ServiceName(e.Target)
	if e.Kind != entry.KindForward || !ok {
		return "", errors.New(sanitize.Line(e.Name) + " has no Service, so there is nothing to annotate")
	}
	return "annotate svc/" + name + " -n " + e.Namespace, nil
}
