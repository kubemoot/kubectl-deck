package entry

// The values of an entry's Via.
const (
	// ViaForward reaches the page by port-forward, and never falls back to the service proxy.
	ViaForward = "forward"
	// ViaProxy reaches the page through the Kubernetes API server's service proxy (the pod proxy for a pod target).
	ViaProxy = "proxy"
)

// Vias are the choices the settings page offers for Via: empty is the port-forward with the proxy as its fallback.
var Vias = []string{"", ViaForward, ViaProxy}

// ValidVia says whether a via setting is one deck knows: empty, ViaForward or ViaProxy.
func ValidVia(v string) bool { return v == "" || v == ViaForward || v == ViaProxy }

// LocalScheme is the scheme of the address deck opens on the loopback port. The service proxy listens in plain HTTP
// whatever the application's own scheme, because deck's listener is the one the browser talks to and the API server
// carries the TLS; a port-forward is a plain tunnel, so the browser speaks the application's scheme.
func (e Entry) LocalScheme() string { return SchemeVia(e.Via, e.RemotePort) }

// SchemeVia is LocalScheme for a forward that runs in the named way, which may differ from what the entry asks (a
// forward that fell back to the proxy, or one another terminal runs).
func SchemeVia(via string, port PortRef) string {
	if via == ViaProxy {
		return "http"
	}
	return port.Scheme()
}
