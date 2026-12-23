package menu

import "github.com/kubemoot/kubectl-deck/internal/sanitize"

// RouteRow is one public route of a Service, safe to print.
type RouteRow struct {
	// Kind is HTTPRoute, Ingress, VirtualService or LoadBalancer.
	Kind string `json:"kind"`
	// Object is namespace/name of the object that publishes the route.
	Object string `json:"object"`
	// URL is the address; empty when the route has none yet.
	URL string `json:"url,omitempty"`
	// Hosts are the other hostnames of the route.
	Hosts []string `json:"hosts,omitempty"`
	// State is the route's state in words: checking, working, behind SSO (name), no answer.
	State string `json:"state"`
	// Working says the route answers as a web page; a login wall in front still counts.
	Working bool `json:"working"`
	// Login names the single sign-on in front of the page, or "".
	Login string `json:"login,omitempty"`
	// Notes are the facts an admin needs: why the page may not load, the certificate, the Service's pods.
	Notes []string `json:"notes,omitempty"`
}

// Clean makes every field safe to print.
func (r RouteRow) Clean() RouteRow {
	r.Kind, r.Object, r.URL = sanitize.Line(r.Kind), sanitize.Line(r.Object), sanitize.Line(r.URL)
	r.State, r.Login = sanitize.Line(r.State), sanitize.Line(r.Login)
	r.Hosts, r.Notes = cleanNames(r.Hosts), cleanNames(r.Notes)
	return r
}

// WithRoutes sets the routes of the row, cleaned, and the address Enter opens: the first that works.
func (r *Row) WithRoutes(routes []RouteRow) {
	r.Routes, r.Public, r.RoutesKnown = nil, "", true
	for _, route := range routes {
		route = route.Clean()
		r.Routes = append(r.Routes, route)
		if r.Public == "" && route.Working {
			r.Public = route.URL
		}
	}
}
