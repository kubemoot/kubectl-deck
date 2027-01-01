package cmd

import (
	"context"
	"errors"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/menu"
	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/session"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// errNotAForward is the answer for a row that goes to no Service or workload; the pane shows nothing for it.
var errNotAForward = errors.New("the entry is not a forward")

// Probes reads why the pods behind the forward of the row are or are not ready, for the detail pane. It reads the cluster's
// record only; it never calls a probe endpoint.
//
// The row at the index must still be the one the text UI meant: a reorder between its debounce and this read answers
// tui.ErrRowMoved, so the pane never shows another entry's pods.
func (c *controller) Probes(ctx context.Context, i int, want menu.Row) (tui.PodReport, error) {
	e, err := c.at(i)
	if err != nil {
		return tui.PodReport{}, err
	}
	if rows := c.Rows(); i >= len(rows) || tui.ProbeKey(rows[i]) != tui.ProbeKey(want) {
		return tui.PodReport{}, tui.ErrRowMoved
	}
	if e.Kind != entry.KindForward {
		return tui.PodReport{}, errNotAForward
	}
	st, err := podstate.Read(ctx, c.s.Current().Client, session.PodSource(e), time.Now())
	if err != nil {
		asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Pods, Namespace: e.Namespace}
		if words, ok := kubeerr.Refused(err, asked, "read why the pods are not ready"); ok {
			return tui.PodReport{}, errors.New(words)
		}
		_, words := kubeerr.Explain(err)
		return tui.PodReport{}, errors.New(words)
	}
	return tui.PodReport{Headline: st.Headline(), Lines: st.Lines()}, nil
}
