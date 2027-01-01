package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/version"
)

// Streams are the command's input and output.
type Streams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

// NewRoot builds the command tree.
func NewRoot(streams Streams) *cobra.Command {
	return newRoot(newApp(), streams)
}

func newRoot(a *app, streams Streams) *cobra.Command {
	root := &cobra.Command{
		Use:   "kubectl-deck",
		Short: "A menu of your cluster's web UIs and tools",
		Long: `kubectl deck lists the web UIs your cluster advertises and opens one: it starts the
port-forward, keeps it up when the pod is replaced, copies the login to the clipboard and opens
your browser. Entries come from Homepage annotations (gethomepage.dev/*) on Services, HTTPRoutes and
Ingresses, and from a JSON settings file for anything that cannot be annotated.

Run with no command for the text UI: arrows or j and k move, Enter opens, Ctrl+Enter or o opens the
page's favorite, x switches context, s opens the settings page, h hides, d deletes a settings entry
(then y), ? lists every key, q quits.

deck has exactly the access your kubeconfig gives kubectl, and nothing more. It resolves the
context once when it starts and never follows a later "kubectl config use-context".`,
		Example: `  # the text UI
  kubectl deck

  # the same against another context, reading one namespace
  kubectl deck --context staging -n monitoring

  # list the entries, then open one
  kubectl deck list
  kubectl deck open grafana`,
		Args:          cobra.NoArgs,
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE:          a.runMenu,
	}
	a.streams = streams
	root.SetIn(streams.In)
	root.SetOut(sanitize.NewWriter(streams.Out))
	root.SetErr(sanitize.NewWriter(streams.Err))
	a.addFlags(root.PersistentFlags())
	root.SetHelpTemplate(root.HelpTemplate() + "\n" + version.HelpFooter() + "\n")
	root.AddCommand(a.listCmd(), a.openCmd(), versionCmd(), completionCmd(root), a.clearCmd(), a.settingsCmd(), a.annotateCmd(), a.stopCmd(), a.routesCmd(), a.upCmd(), a.statusCmd(), a.policyCmd(), a.doctorCmd())
	return root
}

// Execute runs the command line and returns the process exit code.
func Execute() int {
	silenceKlog()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// A second channel for the termination signal, so a deck that was told to end can say so.
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	defer signal.Stop(term)
	a := newApp()
	a.terminated = func() bool { return len(term) > 0 }
	root := newRoot(a, Streams{In: os.Stdin, Out: os.Stdout, Err: os.Stderr})
	if err := root.ExecuteContext(ctx); err != nil {
		sayFailure(sanitize.NewWriter(os.Stderr), err)
		return exitStatus(err)
	}
	return 0
}

// sayFailure prints why deck failed. The status of a command deck ran says enough by itself.
func sayFailure(w io.Writer, err error) {
	var ran commandExit
	if !errors.As(err, &ran) {
		_, _ = w.Write([]byte("kubectl-deck: " + err.Error() + "\n"))
	}
}

// exitStatus is the exit status of a failed command.
func exitStatus(err error) int {
	var ran commandExit
	if errors.As(err, &ran) {
		return ran.code
	}
	var u usageError
	var n notFoundError
	switch {
	case errors.As(err, &u):
		return exitUsage
	case errors.As(err, &n):
		return exitNotFound
	}
	return 1
}

// exitNotFound is the exit status of up and status when nothing has the name or the tags asked for.
const exitNotFound = 3

// notFoundError says nothing was found to act on; it exits with status 3.
type notFoundError struct{ msg string }

func (n notFoundError) Error() string { return n.msg }

// exitUsage is the exit status of a command that cannot run the way it was started: the menu with no terminal.
const exitUsage = 2

// usageError is a refusal that exits with status 2, for a script to tell from a failure.
type usageError struct{ msg string }

func (u usageError) Error() string { return u.msg }

// noTerminalMessage is what the menu says when its input or output is not a terminal.
const noTerminalMessage = "kubectl deck needs a terminal for its menu; use kubectl deck list or kubectl deck open <name>"
