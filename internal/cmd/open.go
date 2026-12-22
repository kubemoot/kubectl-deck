package cmd

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func (a *app) openCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "open <name>",
		Short: "Open one entry",
		Long: `Open the entry called <name>: start its port-forward (or reuse the one another terminal runs), copy
its credential to the clipboard, and open the browser. For a forwarded entry deck keeps running to hold
the forward and stops it, with its lock, when you press Ctrl-C. A command entry runs its program with no
shell. Names match exactly, then without regard to case. When two entries share a name (in different
namespaces), the menu shows both as "name (namespace)"; a plain name that fits more than one is refused and the
qualified names are listed. Give -n <namespace>, or the qualified name, to choose.`,
		Example: `  kubectl deck open grafana
  kubectl deck open "Argo CD" --context staging
  kubectl deck open proxmox
  kubectl deck open grafana -n monitoring
  kubectl deck open "grafana (monitoring)"
  kubectl deck open grafana --page Homelab
  kubectl deck open --favorite
  kubectl deck open --favorite --page Homelab`,
		Args: openArgs,
		ValidArgsFunction: func(cmd *cobra.Command, _ []string, _ string) ([]string, cobra.ShellCompDirective) {
			return a.completeNames(cmd), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.favorite {
				return a.runOpen(cmd, "")
			}
			return a.runOpen(cmd, args[0])
		},
	}
	cmd.Flags().StringVar(&a.page, "page", "", "look for the entry only on this page of the settings file")
	cmd.Flags().BoolVar(&a.favorite, "favorite", false, "open the favorite entry of the page (--page, else the page open last in this context) instead of naming an entry")
	return cmd
}

// openArgs wants one name, or none with --favorite, which names no entry.
func openArgs(cmd *cobra.Command, args []string) error {
	if fav, _ := cmd.Flags().GetBool("favorite"); fav {
		if len(args) > 0 {
			return errors.New("--favorite opens the page's favorite; it takes no entry name")
		}
		return nil
	}
	return cobra.ExactArgs(1)(cmd, args)
}

func (a *app) completeNames(cmd *cobra.Command) []string {
	s, err := a.newSession(cmd.Context(), cmd.ErrOrStderr())
	if err != nil {
		return nil
	}
	defer s.Close()
	m, err := s.Load(cmd.Context())
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range m.Entries {
		if !e.Hide {
			names = append(names, e.Name)
		}
	}
	return names
}

func (a *app) runOpen(cmd *cobra.Command, name string) error {
	ctx := cmd.Context()
	s, err := a.newSession(ctx, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	defer s.Close()
	m, err := s.Load(ctx)
	if err != nil {
		return err
	}
	e, err := a.entryToOpen(s, m, name)
	if err != nil {
		return err
	}
	res, err := s.Open(ctx, e)
	if err != nil {
		return err
	}
	errOut := cmd.ErrOrStderr()
	if a.noBrowser {
		res.URL = "" // the address was printed in place of the "opened" line
	}
	reportOpen(errOut, res)
	if len(res.Command) > 0 {
		return execx.Foreground(ctx, res.Command, cmd.InOrStdin(), cmd.OutOrStdout(), errOut)
	}
	if res.Held {
		return holdForward(ctx, cmd, s, e)
	}
	return nil
}

// entryToOpen is the entry the command opens: the one named, or with --favorite the favorite of the page.
func (a *app) entryToOpen(s *session.Session, m *session.Menu, name string) (entry.Entry, error) {
	if a.favorite {
		return favoriteEntry(s, m, a.page)
	}
	entries, err := onPage(s, m, a.page)
	if err != nil {
		return entry.Entry{}, err
	}
	return find(entries, name, *a.flags.Namespace)
}

func reportOpen(w interface{ Write([]byte) (int, error) }, res session.Opened) {
	if res.URL != "" {
		_, _ = fmt.Fprintf(w, "opened %s\n", res.URL)
	}
	if res.PortNote != "" {
		_, _ = fmt.Fprintln(w, res.PortNote)
	}
	if res.PageNote != "" {
		_, _ = fmt.Fprintln(w, res.PageNote)
	}
	if res.Reused {
		_, _ = fmt.Fprintln(w, "using the forward another terminal already runs")
	}
	if res.Hint != "" {
		_, _ = fmt.Fprintln(w, res.Hint)
	}
	if res.Warning != "" {
		_, _ = fmt.Fprintln(w, "warning: "+res.Warning)
	}
}

// holdForward keeps the forward up until Ctrl-C, saying when its state changes.
func holdForward(ctx context.Context, cmd *cobra.Command, s *session.Session, e entry.Entry) error {
	w := cmd.ErrOrStderr()
	// The state is read before the line is printed: anything that reacts to the line (a test, a script reading
	// standard error) may change the state at once, and that change must not be taken as the starting state.
	last := s.Status(e)
	_, _ = fmt.Fprintln(w, "forwarding; press Ctrl-C to stop")
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-s.Changes():
			if st := s.Status(e); st != last {
				last = st
				_, _ = fmt.Fprintln(w, statusLine(st))
			}
		}
	}
}

func statusLine(st forward.Status) string {
	line := "forward " + string(st.State)
	if st.Reason != "" {
		line += ": " + st.Reason
	}
	return line
}

// find returns the entry called name: an exact match, else the only case-insensitive match, else the only entry whose
// plain name (before a clash added its namespace) matches. A plain name shared by several entries is ambiguous: the
// error lists the qualified names, and namespace (the -n flag) picks one.
func find(entries []entry.Entry, name, namespace string) (entry.Entry, error) {
	for _, e := range entries {
		if e.Name == name {
			return e, nil
		}
	}
	matches := matching(entries, func(e entry.Entry) bool { return strings.EqualFold(e.Name, name) })
	if len(matches) == 0 {
		matches = matching(entries, func(e entry.Entry) bool { return e.Base != "" && strings.EqualFold(e.Base, name) })
	}
	if namespace != "" && len(matches) > 1 {
		matches = matching(matches, func(e entry.Entry) bool { return e.Namespace == namespace })
	}
	switch len(matches) {
	case 0:
		return entry.Entry{}, fmt.Errorf("no entry called %q; run kubectl deck list", name)
	case 1:
		return matches[0], nil
	}
	names := make([]string, len(matches))
	for i, e := range matches {
		names[i] = fmt.Sprintf("%q", e.Name)
	}
	return entry.Entry{}, fmt.Errorf("%q matches more than one entry: %s; use one of those names, or add -n <namespace>", name, strings.Join(names, ", "))
}

func matching(entries []entry.Entry, keep func(entry.Entry) bool) []entry.Entry {
	var out []entry.Entry
	for _, e := range entries {
		if keep(e) {
			out = append(out, e)
		}
	}
	return out
}
