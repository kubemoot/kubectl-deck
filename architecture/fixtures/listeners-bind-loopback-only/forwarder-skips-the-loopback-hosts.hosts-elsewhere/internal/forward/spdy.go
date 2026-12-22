package forward

import "github.com/kubemoot/kubectl-deck/internal/loopback"

var h = loopback.Hosts

func start() {
	fw, err := portforward.NewOnAddressesForStreamingWithContext(ctx, dialer, []string{"localhost"}, ports, readyCh, io.Discard, io.Discard)
	_, _ = fw, err
}
