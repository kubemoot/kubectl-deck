package forward

import "github.com/kubemoot/kubectl-deck/internal/loopback"

func start() {
	fw, err := portforward.NewOnAddressesForStreamingWithContext(ctx, dialer, loopback.Hosts, ports, readyCh, io.Discard, io.Discard)
	_, _ = fw, err
}
