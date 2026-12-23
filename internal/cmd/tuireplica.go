package cmd

import (
	"context"
	"fmt"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
	"github.com/kubemoot/kubectl-deck/internal/tui"
)

// Replicas lists the pods behind the forward of the row, for the R chooser. A forward another terminal holds, or one that
// is not up, is told in words: deck changes only the forwards it runs.
func (c *controller) Replicas(ctx context.Context, i int) ([]tui.ReplicaChoice, error) {
	e, err := c.at(i)
	if err != nil {
		return nil, err
	}
	if err := c.s.CanUsePod(ctx, e); err != nil {
		return nil, err
	}
	reps, err := forward.Replicas(ctx, c.s.Current().Client, e.Namespace, e.Target, e.RemotePort)
	if err != nil {
		return nil, err
	}
	now, here := time.Now(), c.s.ForwardPod(e)
	out := make([]tui.ReplicaChoice, len(reps))
	for k, r := range reps {
		out[k] = tui.ReplicaChoice{
			Name: sanitize.Line(r.Name), Node: sanitize.Line(r.Node), IP: sanitize.Line(r.IP), Age: ageText(now.Sub(r.Created)),
			Ready: r.Ready, Restarts: r.Restarts, Note: replicaNote(r), Current: r.Name == here,
		}
	}
	return out, nil
}

// UsePod points the forward of the row at the pod: it checks that the pod is one of the object's and can be forwarded to,
// then restarts the forward on the same local port.
func (c *controller) UsePod(ctx context.Context, i int, pod string) (string, error) {
	e, err := c.at(i)
	if err != nil {
		return "", err
	}
	warn, err := resource.CheckPod(ctx, c.s.Current().Client, e, pod)
	if err != nil {
		return "", err
	}
	if err := c.s.UsePod(ctx, e, pod); err != nil {
		return "", err
	}
	text := fmt.Sprintf("%s now goes to pod %s", sanitize.Line(e.Name), sanitize.Line(pod))
	if warn != "" {
		text += ". " + warn
	}
	return text, nil
}
