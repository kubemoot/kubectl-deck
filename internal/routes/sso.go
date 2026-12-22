package routes

import (
	"net/url"
	"strings"
)

// signal is one sign of a login wall in the address a redirect points to. Every part it names must hold: the host contains
// host, the path contains path, the path ends with suffix, and every query key is present.
type signal struct {
	host   string
	path   string
	suffix string
	query  []string
}

func (s signal) matches(u *url.URL) bool {
	host, path := strings.ToLower(u.Hostname()), strings.ToLower(u.Path)
	if s.host != "" && !strings.Contains(host, s.host) {
		return false
	}
	if s.path != "" && !strings.Contains(path, s.path) {
		return false
	}
	if s.suffix != "" && !strings.HasSuffix(path, s.suffix) {
		return false
	}
	q := u.Query()
	for _, key := range s.query {
		if !q.Has(key) {
			return false
		}
	}
	return true
}

// wall is a sign-in product and the signs a redirect to it shows.
type wall struct {
	name    string
	signals []signal
}

// walls are the sign-in products deck names, in the order they are tried.
var walls = []wall{
	{"oauth2-proxy", []signal{{path: "/oauth2/"}}},
	{"Dex", []signal{{path: "/dex/"}, {suffix: "/auth", query: []string{"client_id"}}}},
	{"Keycloak", []signal{{path: "/realms/"}}},
	{"Authelia", []signal{{host: "authelia"}, {path: "/authelia"}, {query: []string{"rd", "rm"}}}},
	{"Cloudflare Access", []signal{{host: "cloudflareaccess.com"}, {path: "/cdn-cgi/access/"}}},
}

// LoginWall names the sign-in product a redirect points to, or "" when the address is none deck knows. Only the host, the
// path and the names of the query keys are read; no value of the query is.
func LoginWall(location *url.URL) string {
	if location == nil {
		return ""
	}
	for _, w := range walls {
		for _, s := range w.signals {
			if s.matches(location) {
				return w.name
			}
		}
	}
	return ""
}
