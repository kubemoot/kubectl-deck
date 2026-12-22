package cmd

import (
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/platform"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	holderThisTerminal = "this terminal"
	holderAnotherDeck  = "another deck"
	startedLayout      = "2006-01-02 15:04"
	colTarget          = "TARGET"
	colLocal           = "LOCAL"
)

// The columns of `kubectl deck list --forwards`.
var (
	forwardColumns     = []string{"ENTRY", colTarget, colLocal, "HOLDER", "STARTED"}
	forwardWideColumns = []string{"ENTRY", colTarget, colLocal, "HOLDER", "STARTED", "CONTEXT", "REMOTE", "PID", "TERMINAL"}
)

// forwardJSON is the stable shape of one forward in `list --forwards -o json`: every key is always present, and an
// unknown value is the empty string or zero. Adding a key is allowed; renaming or dropping one is a breaking change.
type forwardJSON struct {
	Entry      string `json:"entry"`
	Context    string `json:"context"`
	Namespace  string `json:"namespace"`
	Target     string `json:"target"`
	RemotePort string `json:"remotePort"`
	LocalPort  int    `json:"localPort"`
	Holder     string `json:"holder"`
	PID        int    `json:"pid"`
	Terminal   string `json:"terminal"`
	Started    string `json:"started"`
}

// forwardRow is one live forward made safe to print.
func forwardRow(f session.LiveForward) forwardJSON {
	holder := holderAnotherDeck
	if f.ThisTerminal {
		holder = holderThisTerminal
	}
	return forwardJSON{
		Entry: sanitize.Line(f.Entry), Context: sanitize.Line(f.Context), Namespace: sanitize.Line(f.Namespace),
		Target: sanitize.Line(f.Target), RemotePort: sanitize.Line(f.RemotePort), LocalPort: f.LocalPort, Holder: holder,
		PID: f.PID, Terminal: sanitize.Line(f.Terminal), Started: f.Started.UTC().Format(time.RFC3339),
	}
}

// listFlags are the flags of list that mean something else than the forwards.
func listFlagsOtherThanForwards(all, allContexts bool, page string) string {
	switch {
	case all:
		return "--all"
	case allContexts:
		return "--all-contexts"
	case page != "":
		return "--page"
	}
	return ""
}

// runListForwards prints the forwards that are up in every terminal. It reads deck's own lock records only, so it does
// not contact the cluster.
func (a *app) runListForwards(cmd *cobra.Command, output string, headers bool) error {
	s := a.forwardSession()
	list := s.LiveForwards(cmd.Context())
	errOut := cmd.ErrOrStderr()
	if len(list.Up) == 0 && output != outputJSON {
		_, _ = fmt.Fprintln(errOut, "no forward is up")
	}
	if list.Stale > 0 {
		_, _ = fmt.Fprintf(errOut, "%d stale %s ignored: the deck that held %s ended\n", list.Stale, plural(list.Stale, "record", "records"), plural(list.Stale, "it", "them"))
	}
	if list.Starting > 0 {
		_, _ = fmt.Fprintf(errOut, "%d %s held but not answering yet, so not listed as up\n", list.Starting, plural(list.Starting, "forward is", "forwards are"))
	}
	rows := make([]forwardJSON, len(list.Up))
	for i, f := range list.Up {
		rows[i] = forwardRow(f)
	}
	return printForwards(cmd.OutOrStdout(), rows, list.Up, output, headers)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// forwardSession is the session whose only job is to read the lock records: it needs no cluster.
func (a *app) forwardSession() *session.Session {
	if a.liveSession != nil {
		return a.liveSession()
	}
	return &session.Session{Locks: lock.Store{Dir: lock.DefaultDir(a.getenv)}, Terminal: platform.CurrentTerminal()}
}

func printForwards(w io.Writer, rows []forwardJSON, live []session.LiveForward, format string, headers bool) error {
	switch format {
	case outputJSON:
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	case outputName:
		for _, r := range rows {
			if _, err := fmt.Fprintln(w, forwardName(r)); err != nil {
				return err
			}
		}
		return nil
	}
	if len(rows) == 0 {
		return nil // like kubectl get: the words go to standard error and the table has no header to show
	}
	wide := format == outputWide
	table := [][]string{}
	if headers {
		table = append(table, forwardColumns)
		if wide {
			table[0] = forwardWideColumns
		}
	}
	for i, r := range rows {
		table = append(table, forwardCells(r, live[i], wide))
	}
	return alignTable(w, table)
}

// forwardName is the entry's name, or the target of a forward that has no name in its record.
func forwardName(r forwardJSON) string {
	if r.Entry != "" {
		return r.Entry
	}
	return r.Namespace + "/" + r.Target
}

func forwardCells(r forwardJSON, f session.LiveForward, wide bool) []string {
	cells := []string{cell(forwardName(r)), cell(r.Namespace + "/" + r.Target), strconv.Itoa(r.LocalPort), holderCell(r, f), f.Started.Local().Format(startedLayout)}
	if !wide {
		return cells
	}
	return append(cells, cell(r.Context), cell(r.RemotePort), strconv.Itoa(r.PID), cell(r.Terminal))
}

// holderCell says who holds the forward: this terminal, or another deck with its pid.
func holderCell(r forwardJSON, f session.LiveForward) string {
	if f.ThisTerminal {
		return holderThisTerminal
	}
	return holderAnotherDeck + " (pid " + strconv.Itoa(r.PID) + ")"
}
