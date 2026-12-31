package routes

import (
	"net/url"
	"strings"
)

// signal is one sign of a login wall in the address a redirect points to. Every part it names must hold: the host contains
// host, the host is domain or under it, the path contains path, the path ends with suffix, and every query key is present.
type signal struct {
	host   string
	domain string
	path   string
	suffix string
	query  []string
}

func (s signal) matches(u *url.URL) bool {
	return s.matchesHost(strings.ToLower(u.Hostname())) && s.matchesPath(strings.ToLower(u.Path)) && s.matchesQuery(u.Query())
}

func (s signal) matchesHost(host string) bool {
	if s.domain != "" && host != s.domain && !strings.HasSuffix(host, "."+s.domain) {
		return false
	}
	return s.host == "" || strings.Contains(host, s.host)
}

func (s signal) matchesPath(path string) bool {
	return (s.path == "" || strings.Contains(path, s.path)) && (s.suffix == "" || strings.HasSuffix(path, s.suffix))
}

func (s signal) matchesQuery(q url.Values) bool {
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
	// The hosted and specific products come first: their paths hold "/oauth2/", which oauth2-proxy also uses.
	{"Okta", []signal{{domain: "okta.com"}, {domain: "oktapreview.com"}, {path: "/oauth2/v1/authorize"}}},
	{"Microsoft Entra ID", []signal{{domain: "login.microsoftonline.com"}}},
	{"Google", []signal{{domain: "accounts.google.com"}}},
	{"Auth0", []signal{{domain: "auth0.com"}}},
	{"Authentik", []signal{{path: "/application/o/authorize"}, {path: "/if/flow/"}}},
	{"Pomerium", []signal{{path: "/.pomerium/"}}},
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
