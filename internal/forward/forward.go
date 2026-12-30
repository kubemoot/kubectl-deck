// Package forward keeps a port-forward to a dashboard alive. The forwarding layer sits behind the
// Forwarder interface, so a later release can put another implementation (or a proxy that adds a
// header) behind the same seam. The implementation resolves a Service to a Ready pod through its
// EndpointSlices, resolves named ports, and follows the target by watching it: when the pod is
// deleted or stops being Ready, it resolves again and forwards to the new pod on the same local
// port. Nothing polls; every change of state comes from a watch event or from the forward ending.
package forward

import (
	"context"
	"errors"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// State is the state of one forward.
type State string

// The states a forward reports.
const (
	// Starting: resolving the target, not forwarding yet.
	Starting State = "starting"
	// Up: traffic to the local port reaches a Ready pod.
	Up State = "up"
	// Reconnecting: the target exists, the forward is waiting for or moving to a Ready pod.
	Reconnecting State = "reconnecting"
	// Lost: the forward cannot work until something changes (the target is gone, the port is not
	// there, access is denied); the reason says what. The forward keeps watching and recovers.
	Lost State = "lost"
	// Waiting: the local port is bound and the forward starts on the first connection to it.
	Waiting State = "waiting for first use"
	// Stopped: deck ended it.
	Stopped State = "stopped"
)

// Status is the state of a forward with the reason a person needs.
type Status struct {
	State     State
	Reason    string
	LocalPort int
	Pod       string
	// Note is set by the session, not the forwarder: why the forward is on a port other than the usual one.
	Note string
	// Via is "proxy" for a page served through the Kubernetes API's service proxy, and empty for a port-forward.
	Via string
	// Denied says the cluster refused this account the access the forward needs (Forbidden): it cannot come up until the
	// account's rights change, which the session reads as the moment to try another way in.
	Denied bool
	// Unreachable says the forward is Lost because its connection ended and the cluster did not answer; it checks again
	// after a wake, a change of the network or a change the pod watch delivers.
	Unreachable bool
}

// Fallback gives the forwarder to use in place of a refused port-forward and the note saying why; false when there is
// none.
type Fallback func(ctx context.Context) (fw Forwarder, note string, ok bool)

// Spec says what to forward.
type Spec struct {
	Namespace  string
	Target     string
	RemotePort entry.PortRef
	// LocalPort is the loopback port to listen on; 0 chooses a free one.
	LocalPort int
	// Label is the label of the host the page opens on (<label>.localhost); the service proxy answers only to the names
	// of this forward. Empty when the page opens on plain localhost.
	Label string
	// Pod pins the forward to this pod of the target for the run: the forward goes to it whether or not it is Ready, and
	// is never moved to another pod. Empty follows the target to a Ready pod.
	Pod string
	// Of names the workload (deploy/web) the target selector was built from, so the pinned pod must belong to it by its
	// owners and not by labels alone. Empty when the target is the Service, or a selector that stands for itself.
	Of string
	// OnFirstUse binds the local port at once and starts the forward when the first connection arrives.
	OnFirstUse bool
	// Fallback is asked, by a forward that starts on its first use, what to turn to when the cluster refuses it.
	Fallback Fallback
	// FrontPort is the local port a browser uses when another listener stands in front of this forward; 0 for none.
	FrontPort int
}

// Handle is a running forward.
type Handle interface {
	// Status returns the current state.
	Status() Status
	// Updates delivers each new state; a slow reader sees only the latest.
	Updates() <-chan Status
	// Stop ends the forward and waits for it to finish.
	Stop()
	// Done is closed when the forward has ended.
	Done() <-chan struct{}
}

// Forwarder starts forwards.
type Forwarder interface {
	Start(ctx context.Context, spec Spec) (Handle, error)
}

// ErrPortInUse means the local port is taken by another program.
var ErrPortInUse = errors.New("the local port is in use by another program")
