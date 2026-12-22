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
