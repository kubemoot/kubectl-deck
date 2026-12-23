// Package loopback is the one place deck opens or probes a local network port, and it only ever
// uses the loopback addresses: 127.0.0.1 and, where the machine has it, ::1, as kubectl port-forward does. Binding
// loopback keeps a forwarded dashboard off the network; another local user can still reach it, which
// docs/security.md states. Pages are opened as http://<name>.localhost:<port>, one name per forward, because a browser
// scopes a cookie by host and not by port, so forwards on one host would share a cookie jar and sign each other out.
// Browsers resolve every *.localhost name to the loopback addresses (RFC 6761). An application that pins its origin
// (a sign-in that checks the Origin header) names localhost, and a page opened from 127.0.0.1 is refused, so such an
// entry opens as http://localhost:<port>. Deck's own requests never use these names: they dial the loopback addresses.
// The architecture rule listeners-bind-loopback-only is checked against this package.
package loopback

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"time"
)

// The only addresses deck binds. The architecture rule allows exactly these two.
const (
	HostV4 = "127.0.0.1"
	HostV6 = "::1"
)

// Host is the IPv4 loopback address, the one every machine has.
const Host = HostV4

// Name is the host name deck puts in the address it opens. It resolves to the loopback addresses above.
const Name = "localhost"

// Hosts is what the forwarder is given to listen on: "localhost", the name client-go (and kubectl port-forward)
// reads as exactly 127.0.0.1 and ::1, and which it binds as "all", so a machine with no IPv6 loopback listens on
// 127.0.0.1 alone instead of failing. Naming ::1 as an address would fail there.
var Hosts = []string{Name}

// MaxPort is the highest TCP port.
const MaxPort = 65535

// probeTimeout is a safety net for dialing a local port, which answers at once or refuses.
const probeTimeout = 2 * time.Second

// Addr returns the IPv4 loopback address for a port, the one deck probes and binds in tests.
func Addr(port int) string { return net.JoinHostPort(Host, strconv.Itoa(port)) }

// URLHost returns the host and port deck puts in the address it opens: localhost, not an IP address.
func URLHost(port int) string { return net.JoinHostPort(Name, strconv.Itoa(port)) }

// ForwardHost returns the host and port deck puts in the address of a forward: label.localhost, or plain localhost when
// the label is empty (an application that pins its origin to localhost). Never an IP address.
func ForwardHost(label string, port int) string {
	if label == "" {
		return URLHost(port)
	}
	return net.JoinHostPort(label+"."+Name, strconv.Itoa(port))
}

// SettingsHost returns the host and port of the settings page: 127.0.0.1, never localhost. A browser scopes a cookie by
// host and not by port, so a session cookie set for http://localhost:<settings port> would travel to every forwarded
// application on http://localhost:<its port>, and SameSite does not separate ports. The two use different host names, so
// they never share a cookie jar.
func SettingsHost(port int) string { return net.JoinHostPort(HostV4, strconv.Itoa(port)) }

// Display is how a port is named in a message: both addresses a forward listens on, in one word.
func Display(port int) string { return fmt.Sprintf("%s:%d", Name, port) }

// Listen binds a loopback port; port 0 asks the system for a free one.
func Listen(port int) (net.Listener, error) {
	if port < 0 || port > MaxPort {
		return nil, fmt.Errorf("port %d is out of range", port)
	}
	var lc net.ListenConfig //nolint:forbidigo // the one place a listener is configured, bound to Host below
	return lc.Listen(context.Background(), "tcp4", Addr(port))
}

// FreePort returns a loopback port nothing is listening on at this moment.
func FreePort() (int, error) {
	l, err := Listen(0)
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Available reports whether the port can be bound now on every loopback address this machine has: a port taken on
// ::1 would send localhost to another program, so it counts as taken. A machine with no IPv6 loopback is not
// held against the port.
func Available(port int) bool {
	l, err := Listen(port)
	if err != nil {
		return false
	}
	_ = l.Close()
	return v6Free(port)
}

// v6Free reports whether ::1 can take the port, or the machine has no ::1 at all. When the bind fails it asks the
// machine whether ::1 can be bound on any port: if it can, the port is what failed (taken), and if not, there is no
// IPv6 loopback to hold against it. The error's own code is not compared, because the code for "in use" differs by
// platform (Windows reports its own Winsock value, not syscall.EADDRINUSE).
func v6Free(port int) bool {
	if l, err := bindV6(port); err == nil {
		_ = l.Close()
		return true
	}
	probe, err := bindV6(0)
	if err != nil {
		return true
	}
	_ = probe.Close()
	return false
}

func bindV6(port int) (net.Listener, error) {
	var lc net.ListenConfig //nolint:forbidigo // the one place a listener is configured, bound to HostV6 below
	return lc.Listen(context.Background(), "tcp6", net.JoinHostPort(HostV6, strconv.Itoa(port)))
}

// Answering reports whether something accepts connections on the port on either loopback address.
func Answering(ctx context.Context, port int) bool {
	d := net.Dialer{Timeout: probeTimeout}
	for _, a := range []struct{ network, host string }{{"tcp4", HostV4}, {"tcp6", HostV6}} {
		c, err := d.DialContext(ctx, a.network, net.JoinHostPort(a.host, strconv.Itoa(port)))
		if err == nil {
			_ = c.Close()
			return true
		}
	}
	return false
}

// maxTries bounds the search for a port that is free on both loopback addresses.
const maxTries = 20

// ListenFree listens on 127.0.0.1 on a port chosen by the system, and keeps only a port that ::1 does not hold: a page
// opened as "localhost" may try ::1 first, and a program holding the port there would receive what the page sends.
// A machine with no IPv6 loopback is not held against the port.
func ListenFree() (net.Listener, error) {
	var last error
	for i := 0; i < maxTries; i++ {
		l, err := Listen(0)
		if err != nil {
			return nil, err
		}
		if port := l.Addr().(*net.TCPAddr).Port; v6Free(port) {
			return l, nil
		}
		_ = l.Close()
		last = fmt.Errorf("no loopback port free on both addresses after %d tries", i+1)
	}
	return nil, last
}

// ListenBoth binds a port on 127.0.0.1 and on ::1, as a browser opening localhost may try either: one listener for each
// address the machine has. Port 0 asks the system for a port that both addresses can take. A machine with no IPv6
// loopback gets the IPv4 listener alone. The caller closes every listener it is given.
func ListenBoth(port int) ([]net.Listener, error) {
	var last error
	for i := 0; i < maxTries; i++ {
		v4, err := Listen(port)
		if err != nil {
			return nil, err
		}
		got := v4.Addr().(*net.TCPAddr).Port
		v6, err := bindV6(got)
		if err == nil {
			return []net.Listener{v4, v6}, nil
		}
		if v6Free(got) {
			return []net.Listener{v4}, nil // the machine has no ::1
		}
		_ = v4.Close()
		last = fmt.Errorf("loopback port %d is taken on ::1", got)
		if port != 0 {
			return nil, last
		}
	}
	return nil, last
}
