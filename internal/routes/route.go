// Package routes finds the public ways in to a Service: the HTTPRoutes and Ingresses that send traffic to it (annotated or
// not), its LoadBalancer address, and the Istio VirtualServices that route to it. It checks that each answers as a web page
// and says what an admin needs to know when one does not: a Service with no ready pods, a route its gateway did not accept, a
// certificate that ends soon, a login wall in front. Everything is read through the person's own access, and a resource the
// cluster does not have or the person may not list is skipped without a word. Nothing here writes to the cluster.
package routes

import (
	"fmt"
	"strings"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// Kind is the kind of object a public route is.
type Kind string

// The kinds of public route, in the order deck prefers them.
const (
	KindHTTPRoute      Kind = "HTTPRoute"
	KindIngress        Kind = "Ingress"
	KindVirtualService Kind = "VirtualService"
	KindLoadBalancer   Kind = "LoadBalancer"
)

// The states of a route in a row, as words.
const (
	StateChecking = "checking"
	StateWorking  = "working"
	StateWalled   = "behind a login"
	StateNoAnswer = "no answer"
	StateNoPage   = "answers, not as a web page"
	StateNoURL    = "no address yet"
	// StateSkipped is a route found and not looked at, because the link-check settings do not allow a request to it.
	StateSkipped = "not checked (checkLinks)"
)

// Why a route the cluster declares is not used to open a page, in a word or two.
const (
	RejectNotAccepted = discovery.WhyNotAccepted
	RejectNoGrant     = discovery.WhyNoGrant
	RejectElsewhere   = "another namespace"
)

// maxHosts is the most other hostnames a route lists.
const maxHosts = 8

// Query says which Service to find the routes of, and what the entry opens on it.
type Query struct {
	Namespace string
	Service   string
	// Port is the entry's port on the Service: a number or a name; empty takes the first port.
	Port entry.PortRef
	// Path is the path the entry opens; it is added after the path of the route.
	Path string
}

// Route is one public way in to a Service.
type Route struct {
	Kind Kind
	// Object is namespace/name of the object that publishes the route; for a LoadBalancer it is the Service.
	Object    string
	Namespace string
	// URL is the address to open; empty when the route has none yet (a LoadBalancer still pending).
	URL string
	// Hosts are the other hostnames of the route; URL names the first.
	Hosts []string
	// Facts are problems the object's own status shows, in words.
	Facts []string
	// Rejected is why deck does not use the route to open a page, or "" when it does: the Gateway did not accept it, or it
	// reaches into another namespace with nothing that allows it.
	Rejected string
	// secrets are the Secrets that hold the route's certificate, for the cert-manager lookup.
	secrets []secretRef
	// parents are the Gateways an HTTPRoute attaches to, for the same lookup.
	parents []parent
}

type parent struct{ namespace, name, section string }

// Label is how the route is named in a line: "HTTPRoute monitoring/grafana".
func (r Route) Label() string { return string(r.Kind) + " " + r.Object }

// Clean is the result with every string that came from the cluster or from the route's own answer made safe to print: the
// object, the address, the hostnames, the login and the notes. The Book does it once for everything it hands out, so no
// caller prints a raw one.
func (r Result) Clean() Result {
	r.Object, r.URL, r.Login = sanitize.Line(r.Object), sanitize.Line(r.URL), sanitize.Line(r.Login)
	r.Hosts, r.Facts, r.Notes = cleanAll(r.Hosts), cleanAll(r.Facts), cleanAll(r.Notes)
	return r
}

func cleanAll(in []string) []string {
	if in == nil {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = sanitize.Line(s)
	}
	return out
}

// Result is a route with what the check found. The zero Checked value means no answer is in yet.
type Result struct {
	Route
	Checked bool
	// Skipped says the route was not looked at because the link-check settings do not allow a request to it. Its facts
	// from object status are still given.
	Skipped bool
	// Working says the route answers as a web page; a login wall in front still counts, as it is the way in for a person.
	Working bool
	// Login names the single sign-on in front of the page, or "".
	Login string
	// Walled says the page asked for a login with a status and no sign-in product to name.
	Walled bool
	// Cert is the certificate the address presented; nil for plain HTTP or a route not looked at.
	Cert *portcheck.Cert
	// Line is what the look said, such as "HTTP 200 text/html in 41 ms".
	Line string
	// Notes are the facts an admin needs: the route's own, the Service's, the certificate's.
	Notes []string
}

// State is the route's state in a word or two.
func (r Result) State() string {
	switch {
	case r.Rejected != "":
		return "not used (" + r.Rejected + ")"
	case r.URL == "":
		return StateNoURL
	case r.Skipped:
		return StateSkipped
	case !r.Checked:
		return StateChecking
	case r.Working:
		return r.workingState()
	case strings.HasPrefix(r.Line, "HTTP "):
		return StateNoPage
	}
	return StateNoAnswer
}

// workingState words a route that works, and what stands in front of it.
func (r Result) workingState() string {
	switch {
	case r.Login != "":
		return "behind SSO (" + r.Login + ")"
	case r.Walled:
		return StateWalled
	}
	return StateWorking
}

// Found is the routes of one entry with their results.
type Found struct {
	Results []Result
	// Done says every route has been checked.
	Done bool
}

// Best is the first working route, in the order the routes are kept.
func (f Found) Best() (Result, bool) {
	for _, r := range f.Results {
		if r.Working {
			return r, true
		}
	}
	return Result{}, false
}

// joinPath puts the entry's path after the route's. Either may be empty or just a slash.
func joinPath(routePath, entryPath string) string {
	base := strings.TrimRight(routePath, "/")
	if entryPath == "" || entryPath == "/" {
		return base
	}
	if !strings.HasPrefix(entryPath, "/") {
		entryPath = "/" + entryPath
	}
	return base + entryPath
}

// order sorts the kinds: the route a person set up by hand comes before an address a cloud gave.
func order(k Kind) int {
	switch k {
	case KindHTTPRoute:
		return 0
	case KindIngress:
		return 1
	case KindVirtualService:
		return 2
	}
	return 3
}

func objectName(namespace, name string) string { return fmt.Sprintf("%s/%s", namespace, name) }
