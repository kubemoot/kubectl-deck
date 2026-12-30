package forward

import (
	"context"

	"github.com/kubemoot/kubectl-deck/internal/kube"
)

// ResolvePod finds the pod and the port on it that the spec's target stands for, as a port-forward would: the pod the
// person chose, else a Ready pod of the target, keeping prefer while it stays Ready. The service proxy of a workload
// goes through the pod this returns. A target with no Ready pod, a missing object and a refusal come back as errors
// whose text says which.
func ResolvePod(ctx context.Context, c kube.Client, spec Spec, prefer string) (pod string, port int, err error) {
	r := resolver{client: c}
	var pk pick
	if spec.Pod != "" {
		pk, _, err = r.pinned(ctx, spec)
	} else {
		pk, err = r.resolve(ctx, spec, prefer)
	}
	return pk.Pod, pk.Port, err
}
