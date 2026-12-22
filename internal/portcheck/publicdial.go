package portcheck

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"syscall"
)

// metadataIPv6 is the cloud metadata address that sits in the private ULA range, so the range check alone lets it by.
var metadataIPv6 = netip.MustParseAddr("fd00:ec2::254")

// publicResolver is the resolver the look at a public address uses; nil is the system one. Tests set it.
var publicResolver *net.Resolver

var errNotPublic = errors.New(notPublic)

// refusedIP says whether deck never connects to the address a name resolved to, whatever the settings say: loopback,
// link-local (169.254.0.0/16, fe80::/10, which holds the cloud metadata address), unspecified, multicast and the IPv6
// metadata address. Private RFC 1918 and ULA addresses stay allowed, because a route to a service in the person's own
// network is the common case.
func refusedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() ||
		ip.IsMulticast() || ip == metadataIPv6
}

// publicControl runs after a name is resolved and before the socket connects, so a hostname that points at a refused
// address (a name is the only way a hostile route can reach one) is stopped at the address actually dialed.
func publicControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || refusedIP(ap.Addr()) {
		return errNotPublic
	}
	return nil
}

// publicDial connects to a public address, checking the resolved IP at dial time.
func publicDial(ctx context.Context, address string) (net.Conn, error) {
	d := net.Dialer{Control: publicControl, Resolver: publicResolver}
	return d.DialContext(ctx, "tcp", address)
}
