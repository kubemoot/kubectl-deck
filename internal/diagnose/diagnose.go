// Package diagnose says why the web page of an entry does not load. It judges facts that other packages gathered: the
// pods and endpoints (podstate), the public routes (routes) and what the account may do. It reads nothing and sends no
// request. The checks run in order and stop at the first real cause, each with a one-line fix.
package diagnose

import (
	"fmt"
	"strings"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/podstate"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The checks, in the order they run.
const (
	CheckService     = "service"
	CheckPermissions = "permissions"
	CheckPods        = "pods"
	CheckEndpoints   = "endpoints"
	CheckRoute       = "route"
	CheckCertificate = "certificate"
	CheckLogin       = "login"
	CheckPage        = "page"
)

// The ways deck can reach a page.
const (
	WayForward = "port-forward"
	WayProxy   = "service proxy"
	WayRoute   = "public route"
	WayLink    = "link"
)

// renewSoon is how long before its end a certificate is noted.
const renewSoon = 14 * 24 * time.Hour

const (
	fixPermissions = "ask for the Role in the permissions page"
	fixCertificate = "renew or reissue the certificate of the route"
	fixOwnForward  = "open it with --forward to use a port-forward instead"
	fixSignIn      = "sign in on the page"
)

// Facts is what was found about an entry. A zero field is a fact that does not apply.
type Facts struct {
	Entry, Namespace, Target string
	// Missing says what is not there: the Service or workload, or why the entry is disabled.
	Missing string
	// Refused is the refusal that stopped a read, in the words deck uses for one.
	Refused string
	// Pods is the state of the pods behind the target; nil when the entry has none, as a link.
	Pods *podstate.State
	// Routes are the public routes of the Service.
	Routes []routes.Result
	// Production says the context is production, where only a route opens a page.
	Production bool
	// RouteOnly says the entry is a link a route publishes, so a route is the only way.
	RouteOnly bool
	// ForwardOnly says the entry asks for its port-forward or proxy, so no route takes its place.
	ForwardOnly bool
	// ViaProxy says the entry goes through the service proxy.
	ViaProxy bool
	// ForwardRefused and ProxyRefused are the refusals of the forward and of the proxy, "" when allowed or not known.
	ForwardRefused, ProxyRefused string
	// Link is the look at the address of a plain link; nil when no request was sent.
	Link    *portcheck.Public
	LinkURL string
	// Notes are what else was learned, as a kind of route that could not be read.
	Notes []string
	// Now dates the certificates.
	Now time.Time
}

// Cause is the first real reason a page does not load, and what to do.
type Cause struct {
	Check   string `json:"check"`
	Summary string `json:"summary"`
	Fix     string `json:"fix"`
}

// Report is the answer about one entry.
type Report struct {
	Entry     string `json:"entry"`
	Namespace string `json:"namespace,omitempty"`
	Target    string `json:"target,omitempty"`
	// Loads says the page should load; a login wall does not stop it.
	Loads   bool     `json:"loads"`
	Way     string   `json:"way,omitempty"`
	Address string   `json:"address,omitempty"`
	Cause   *Cause   `json:"cause,omitempty"`
	Notes   []string `json:"notes,omitempty"`
}

// Diagnose judges the facts.
func Diagnose(f Facts) Report {
	r := Report{Entry: f.Entry, Namespace: f.Namespace, Target: f.Target, Notes: append([]string(nil), f.Notes...)}
	way := chooseWay(f)
	r.Way, r.Address = way.name, way.address
	for _, check := range []func(Facts, path) *Cause{missing, pods, endpoints, route, page, certificate} {
		if c := check(f, way); c != nil {
			r.Cause = c
			return r.cleaned()
		}
	}
	r.Notes = append(r.Notes, otherNotes(f, way)...)
	if c := login(way); c != nil {
		r.Cause, r.Loads = c, true
		return r.cleaned()
	}
	if c := permissions(f, &r); c != nil {
		r.Cause = c
		return r.cleaned()
	}
	r.Loads = true
	return r.cleaned()
}

func (r Report) cleaned() Report {
	r.Entry, r.Address = sanitize.Line(r.Entry), sanitize.Line(r.Address)
	if r.Cause != nil {
		r.Cause.Summary, r.Cause.Fix = sanitize.Line(r.Cause.Summary), sanitize.Line(r.Cause.Fix)
	}
	for i := range r.Notes {
		r.Notes[i] = sanitize.Line(r.Notes[i])
	}
	return r
}

// path is how the page would be reached: the way, the address, and the route or look it goes by.
type path struct {
	name, address string
	route         *routes.Result
	link          *portcheck.Public
}

// best is the first route that answers as a web page.
func best(found []routes.Result) *routes.Result {
	for i := range found {
		if found[i].Working {
			return &found[i]
		}
	}
	return nil
}

// unchecked is the first route deck was not allowed to send a request to.
func unchecked(found []routes.Result) *routes.Result {
	for i := range found {
		if found[i].Skipped && found[i].URL != "" {
			return &found[i]
		}
	}
	return nil
}

func chooseWay(f Facts) path {
	if f.Link != nil || f.LinkURL != "" {
		return path{name: WayLink, address: f.LinkURL, link: f.Link}
	}
	routeNeeded := f.Production || f.RouteOnly
	if r := routeFor(f); r != nil && (routeNeeded || !f.ForwardOnly) {
		return path{name: WayRoute, address: r.URL, route: r}
	}
	switch {
	case routeNeeded:
		return path{name: WayRoute}
	case f.ViaProxy:
		return path{name: WayProxy}
	}
	return path{name: WayForward}
}

// routeFor is the route the page goes by: the first that works, else, for a link a route publishes, the first that deck
// was not allowed to look at, since the link opens either way.
func routeFor(f Facts) *routes.Result {
	if r := best(f.Routes); r != nil || !f.RouteOnly {
		return r
	}
	return unchecked(f.Routes)
}

func missing(f Facts, way path) *Cause {
	switch {
	case f.Missing != "":
		return &Cause{CheckService, f.Missing, "create it, or correct the entry or the annotation that names it"}
	case f.Refused != "" && way.route == nil:
		return &Cause{CheckPermissions, f.Refused, fixPermissions}
	}
	return nil
}

func pods(f Facts, _ path) *Cause {
	st := f.Pods
	if st == nil || st.PodsReady > 0 {
		return nil
	}
	fix := fmt.Sprintf("see why: kubectl describe pod -n %s", f.Namespace)
	if st.PodsTotal == 0 {
		fix = fmt.Sprintf("start the workload, and check the selector: kubectl get deploy,sts,ds -n %s", f.Namespace)
	}
	return &Cause{CheckPods, st.Summary(), fix}
}

func endpoints(f Facts, _ path) *Cause {
	st := f.Pods
	if st == nil || !st.Service || st.Endpoints.Ready > 0 {
		return nil
	}
	return &Cause{CheckEndpoints, fmt.Sprintf("the Service has no ready endpoint (%d of %d)", st.Endpoints.Ready, st.Endpoints.Total),
		fmt.Sprintf("check the Service's port and selector: kubectl get endpointslices -n %s", f.Namespace)}
}

// route is the cause when only a route opens the page and none works.
func route(f Facts, way path) *Cause {
	if way.name != WayRoute || way.route != nil {
		return nil
	}
	fix := "publish an HTTPRoute or Ingress for the Service, or fix the one it has"
	if f.Production && !f.RouteOnly {
		fix += "; " + fixOwnForward
	}
	if len(f.Routes) == 0 {
		return &Cause{CheckRoute, "no public route leads to the Service", fix}
	}
	return &Cause{CheckRoute, broken(f.Routes[0]), fix}
}

// broken words a route that does not work: its state, and what is known about why.
func broken(r routes.Result) string {
	text := r.Label() + " is " + r.State()
	if len(r.Notes) > 0 {
		text += ": " + strings.Join(r.Notes, "; ")
	}
	return text
}

// page is the cause when a link's own address does not answer as a web page.
func page(_ Facts, way path) *Cause {
	if way.link == nil || way.link.Page {
		return nil
	}
	return &Cause{CheckPage, way.address + " does not answer as a web page: " + way.link.Line, "check the address and that the application is up"}
}

// certOf is the certificate of the page's address, or nil.
func certOf(way path) *portcheck.Cert {
	switch {
	case way.route != nil:
		return way.route.Cert
	case way.link != nil:
		return way.link.Cert
	}
	return nil
}

func certificate(f Facts, way path) *Cause {
	cert := certOf(way)
	if cert == nil {
		return nil
	}
	var wrong string
	switch {
	case !f.Now.Before(cert.NotAfter):
		wrong = "the certificate ended on " + cert.NotAfter.UTC().Format(time.DateOnly)
	case cert.WrongHost:
		wrong = "the certificate does not name the host of " + way.address
	case cert.Untrusted:
		wrong = "this machine does not trust the certificate's issuer"
	default:
		return nil
	}
	return &Cause{CheckCertificate, wrong, fixCertificate}
}

// otherNotes are facts that do not stop the page: a certificate that ends soon, and routes that do not work when the
// way to the page is another.
func otherNotes(f Facts, way path) []string {
	var out []string
	if f.Refused != "" {
		out = append(out, f.Refused)
	}
	if way.route != nil && way.route.Skipped {
		out = append(out, "no request was sent to "+way.address+": checkLinks does not allow one")
	}
	if cert := certOf(way); cert != nil && cert.NotAfter.Sub(f.Now) < renewSoon {
		out = append(out, "the certificate ends on "+cert.NotAfter.UTC().Format(time.DateOnly))
	}
	for _, r := range f.Routes {
		if way.name != WayRoute && !r.Working && !r.Skipped {
			out = append(out, broken(r))
		}
	}
	return out
}

// login is the note that a login wall answers: the page loads, behind it.
func login(way path) *Cause {
	var wall string
	switch {
	case way.route != nil && way.route.Login != "":
		wall = way.route.Login
	case way.route != nil && way.route.Walled, way.link != nil && way.link.Challenge:
		wall = "a login"
	default:
		return nil
	}
	return &Cause{CheckLogin, wall + " answers in front of " + way.address, fixSignIn}
}

// permissions is the cause when the way to the page is one the account may not take. A refused forward gives way to the
// service proxy when the account may use that.
func permissions(f Facts, r *Report) *Cause {
	switch {
	case r.Way == WayProxy && f.ProxyRefused != "":
		return &Cause{CheckPermissions, f.ProxyRefused, fixPermissions}
	case r.Way != WayForward || f.ForwardRefused == "":
		return nil
	case f.ProxyRefused == "" && !f.ForwardOnly:
		r.Way = WayProxy
		r.Notes = append(r.Notes, "the port-forward is refused, so deck serves the page through the service proxy")
		return nil
	}
	return &Cause{CheckPermissions, f.ForwardRefused, fixPermissions}
}
