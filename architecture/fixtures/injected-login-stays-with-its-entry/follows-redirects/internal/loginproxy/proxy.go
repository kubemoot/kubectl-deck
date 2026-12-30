package loginproxy

import (
	"context"
	"net"
	"net/http"
	"strconv"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func warm(address string) {
	_, _ = http.Get(address)
}

func transport(port int) http.RoundTripper {
	var d net.Dialer
	return &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, net.JoinHostPort(loopback.HostV4, strconv.Itoa(port)))
		},
	}
}

func (p *Proxy) start(port int) {
	p.rp = newReverseProxy(p, transport(port))
}

func (p *Proxy) URL(path string) string {
	return "http://" + net.JoinHostPort(p.host, strconv.Itoa(p.port)) + path
}
