package loopback

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// WebURL is the parsed address when it is an http or https address on localhost or a loopback IP, else nil. The address
// is validated and parsed; a prefix test would accept "http://localhost@evil.example". It sends nothing.
func WebURL(address string) *url.URL {
	clean, err := weburl.Validate(address)
	if err != nil {
		return nil
	}
	return HostURL(clean)
}

// HostURL parses an address already validated by weburl.Validate and returns it when its host is localhost or a loopback
// IP, else nil.
func HostURL(clean string) *url.URL {
	u, err := url.Parse(clean)
	if err != nil {
		return nil
	}
	if host := u.Hostname(); strings.EqualFold(host, Name) {
		return u
	} else if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return u
	}
	return nil
}

// RefusesHead says whether a status means the server does not take HEAD (405 or 501): ask again with GET. It sends
// nothing.
func RefusesHead(code int) bool {
	return code == http.StatusMethodNotAllowed || code == http.StatusNotImplemented
}

// ProbeURL parses an address already validated by weburl.Validate and returns the address deck's own checks request:
// the same address when its host is localhost or a loopback IP, and for <label>.localhost, the address on plain localhost
// with the same port and path. The label names the forward in the browser (a cookie jar of its own); a check dials the
// loopback address and sends the host localhost, as before. It is nil for any other host, so a name that merely ends
// in .localhost.example is not taken for loopback.
func ProbeURL(clean string) *url.URL {
	u, err := url.Parse(clean)
	if err != nil {
		return nil
	}
	if IsSubdomain(u.Hostname()) {
		port := u.Port()
		if port == "" {
			u.Host = Name
		} else {
			u.Host = net.JoinHostPort(Name, port)
		}
		return u
	}
	return HostURL(clean)
}

// IsSubdomain says the host is a name under localhost, such as grafana.localhost.
func IsSubdomain(host string) bool {
	lower := strings.ToLower(host)
	return len(lower) > len(Name)+1 && strings.HasSuffix(lower, "."+Name)
}

// ProbeWebURL is WebURL for a check: the address of a forward as the browser gets it (<label>.localhost) is accepted
// and returned on plain localhost. It sends nothing.
func ProbeWebURL(address string) *url.URL {
	clean, err := weburl.Validate(address)
	if err != nil {
		return nil
	}
	return ProbeURL(clean)
}
