package cmd

import (
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	outputText = "text"
	outputWide = "wide"
	outputName = "name"
	outputJSON = "json"
)

func (a *app) listCmd() *cobra.Command {
	var output string
	var all, noHeaders, allContexts, forwards, services bool
	var tags []string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the entries of the menu",
		Long: `Print the menu without the text UI, as an aligned table like kubectl get: NAME, GROUP, KIND and TARGET.
-o wide adds PAGE, STATE, LOCAL, SOURCE, LOGIN (who logs in, never the credential) and SHOW IN
(the contexts that list the entry, All when none is named), and TAGS when a listed entry has tags. -o name prints the names one to a line,
-o json prints every field.
--tag lists only the entries that have every given tag, like a label selector. -o wide and -o json also look for the public routes of each forwarded Service (an HTTPRoute,
Ingress, LoadBalancer address or VirtualService), check that each answers as a web page, and show them with what an admin
needs to know when one does not (ROUTES in the table, routes in JSON). The context and the reasons the menu may be short (a namespace you
cannot list) go to standard error, so a pipe gets only the table. Hidden entries are left out unless
you pass --all.

--all-services lists instead the Services of the namespace (-n, else the context's) whose ports look like HTTP: a
port named or declared http, https, web, ui, http2 or h2c, or numbered 80, 443, 8080, 8443, 3000 or 9090. open
svc/<name> opens one. They are not saved anywhere, and discovery does not run.

--forwards lists only the forwards that are up, in every terminal (read from deck's own records, with no
call to the cluster): the entry, namespace/target, local port, who holds it (this terminal, or another deck
with its pid) and when it started. -o wide adds the context, remote port, pid and terminal, and -o json prints
a stable array. A record whose deck ended is counted on standard error and never listed as up.`,
		Example: `  kubectl deck list
  kubectl deck list -o wide
  kubectl deck list -o name
  kubectl deck list --no-headers
  kubectl deck list --all
  kubectl deck list --page Homelab
  kubectl deck list --tag ai --tag lab
  kubectl deck list --forwards
  kubectl deck list --all-services -n monitoring
  kubectl deck list --forwards -o json
  kubectl deck list -o json | jq -r '.[].name'
  kubectl deck list --context staging -n monitoring`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !validOutput(output) {
				return fmt.Errorf("--output must be %s, %s, %s or %s", outputText, outputWide, outputName, outputJSON)
			}
			want, err := tagFlag(tags)
			if err != nil {
				return err
			}
			if forwards || services {
				other := listFlagsOtherThanForwards(all, allContexts, a.page, tags)
				return a.listInstead(cmd, services, forwards, other, output, !noHeaders)
			}
			s, err := a.newSession(cmd.Context(), cmd.ErrOrStderr())
			if err != nil {
				return err
			}
			defer s.Close()
			m, err := s.Load(cmd.Context())
			if err != nil {
				return err
			}
			if allContexts {
				// every entry the file and the cluster give, whichever contexts it names
				m.Entries = m.File.Merge(m.Discovered, s.Current().Context)
			}
			entries, err := onPage(s, m, a.page)
			if err != nil {
				return err
			}
			entries = withTags(entries, want)
			printHeader(cmd.ErrOrStderr(), s, m)
			menuRows := menu.Rows(entries, s.Status)
			overlayElsewhere(menuRows, entries, s.HeldElsewhere(cmd.Context()))
			overlayHeldPorts(menuRows, entries, s.Holder)
			overlayMoved(menuRows, entries, s.MovedElsewhere(entries))
			a.listRoutes(cmd.Context(), s, m, entries, menuRows, output)
			rows := listRows(menuRows, pageNames(m, s.Current().Context), all)
			return a.printRows(cmd.OutOrStdout(), rows, output, !noHeaders)
		},
	}
	cmd.Flags().StringVarP(&output, "output", "o", outputText, "output format: text, wide, name or json")
	cmd.Flags().BoolVar(&noHeaders, "no-headers", false, "do not print the column headers of the table")
	cmd.Flags().BoolVar(&forwards, "forwards", false, "list only the forwards that are up, in every terminal (the entry, the target, the local port and who holds it)")
	cmd.Flags().BoolVar(&services, allServicesFlag, false, "list the Services of the namespace whose ports look like HTTP, not the menu")
	cmd.Flags().BoolVar(&all, "all", false, "include hidden entries")
	cmd.Flags().BoolVar(&allContexts, "all-contexts", false, "include entries that show only in other contexts (see SHOW IN with -o wide)")
	addTagFlag(cmd, &tags, "list only the entries that have every given tag (repeat the flag, or separate with commas)")
	cmd.Flags().StringVar(&a.page, "page", "", "list only the entries on this page of the settings file")
	return cmd
}

func printHeader(w io.Writer, s *session.Session, m *session.Menu) {
	_, _ = fmt.Fprintf(w, "context %s, cluster %s\n", s.Current().Context, s.Current().ClusterLabel())
	printNotes(w, m)
}

func validOutput(format string) bool {
	switch format {
	case outputText, outputWide, outputName, outputJSON:
		return true
	}
	return false
}

// listRows pairs each row to show with the pages it is on; hidden ones are dropped unless all is set.
func listRows(rows []menu.Row, pages func(menu.Row) []string, all bool) []listRow {
	shown := make([]listRow, 0, len(rows))
	for _, r := range rows {
		if all || !r.Hidden {
			shown = append(shown, listRow{Row: r, Pages: pages(r)})
		}
	}
	return shown
}

// printRows writes the rows in the format asked for.
func (a *app) printRows(w io.Writer, rows []listRow, format string, headers bool) error {
	switch format {
	case outputJSON:
		plain := make([]menu.Row, len(rows))
		for i, r := range rows {
			plain[i] = r.Row
		}
		return writeJSON(w, plain)
	case outputName:
		return printNames(w, rows)
	default:
		return printTable(w, rows, format == outputWide, headers, a.listGlyphs(w))
	}
}

// listGlyphs reports whether the state column gets a dot: only on a terminal that takes color, so a pipe, NO_COLOR,
// TERM=dumb and --no-color get the words alone.
func (a *app) listGlyphs(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isTerminal(f) && !a.noColor && a.getenv("NO_COLOR") == "" && a.getenv("TERM") != "dumb"
}

// listForwardsOnly is list --forwards; other names a flag given with it that it cannot be combined with.
func (a *app) listForwardsOnly(cmd *cobra.Command, other, output string, headers bool) error {
	if other != "" {
		return fmt.Errorf("--forwards lists live forwards and cannot be combined with %s", other)
	}
	return a.runListForwards(cmd, output, headers)
}
