package cmd

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/platform"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	colTarget = "TARGET"
	colPod    = "POD"
	colLocal  = "LOCAL"
	colState  = "STATE"
)

// The columns of `kubectl deck list --forwards`.
var (
	forwardColumns     = []string{"ENTRY", colTarget, colPod, colLocal, "HOLDER", "STARTED"}
	forwardWideColumns = []string{"ENTRY", colTarget, colPod, colLocal, "HOLDER", "STARTED", "CONTEXT", "REMOTE", "PID", "TERMINAL", colState}
)

// forwardJSON is the stable shape of one forward in `list --forwards -o json`: every key is always present, and an
// unknown value is the empty string or zero. Adding a key is allowed; renaming or dropping one is a breaking change.
type forwardJSON struct {
	Entry      string `json:"entry"`
	Context    string `json:"context"`
	Namespace  string `json:"namespace"`
	Target     string `json:"target"`
	Pod        string `json:"pod"`
	RemotePort string `json:"remotePort"`
	LocalPort  int    `json:"localPort"`
	Holder     string `json:"holder"`
	PID        int    `json:"pid"`
	Terminal   string `json:"terminal"`
	Started    string `json:"started"`
	State      string `json:"state"`
	// Address is given when the forward answers on another address than it was first said to.
	Address string `json:"address"`
}

// listFlags are the flags of list that mean something else than the forwards.
func listFlagsOtherThanForwards(all, allContexts bool, page string, tags []string) string {
	switch {
	case len(tags) > 0:
		return "--tag"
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
	list := a.forwardSession().LiveForwards(cmd.Context())
	errOut := cmd.ErrOrStderr()
	if len(list.Up) == 0 && output != outputJSON {
		_, _ = fmt.Fprintln(errOut, "no forward is up")
	}
	for _, n := range list.Notes() {
		_, _ = fmt.Fprintln(errOut, n)
	}
	views := make([]forwardView, len(list.Up))
	for i, f := range list.Up {
		views[i] = newForwardView(f)
	}
	return printForwards(cmd.OutOrStdout(), views, output, headers)
}

// forwardSession is the session whose only job is to read the lock records: it needs no cluster.
func (a *app) forwardSession() *session.Session {
	if a.liveSession != nil {
		return a.liveSession()
	}
	return &session.Session{Locks: lock.Store{Dir: lock.DefaultDir(a.getenv)}, Terminal: platform.CurrentTerminal()}
}

func printForwards(w io.Writer, views []forwardView, format string, headers bool) error {
	switch format {
	case outputJSON:
		rows := make([]forwardJSON, len(views))
		for i, v := range views {
			rows[i] = v.json()
		}
		return writeJSON(w, rows)
	case outputName:
		for _, v := range views {
			if _, err := fmt.Fprintln(w, v.name()); err != nil {
				return err
			}
		}
		return nil
	}
	if len(views) == 0 {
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
	for _, v := range views {
		table = append(table, v.cells(wide))
	}
	return alignTable(w, table)
}
