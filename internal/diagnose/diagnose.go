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
	// Routes are the public routes of the Service, and Taken the one open goes by in place of the forward, nil when it
	// forwards.
	Routes []routes.Result
	Taken  *routes.Result
	// Production says the context is production, where only a route opens a page, and ProductionWhy why none does.
	Production    bool
	ProductionWhy string
	// ViaProxy says the entry goes through the service proxy, and NoFallback that the entry names its way, so a refused
	// forward does not give way to the proxy.
	ViaProxy, NoFallback bool
	// PodsUnread says why the pods could not be read when the forward does not need them.
	PodsUnread string
	// ForwardRefused and ProxyRefused are the refusals of the forward and of the proxy, "" when allowed or not known.
	ForwardRefused, ProxyRefused string
	// ProxyServes says the service proxy can serve the page, so a read only the port-forward needs does not stop it.
	ProxyServes bool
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
	for _, check := range []func(Facts, path) *Cause{missing, unlessAnswered(pods), unlessAnswered(endpoints), route, page, certificate} {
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

func chooseWay(f Facts) path {
	switch {
	case f.LinkURL != "":
		return path{name: WayLink, address: f.LinkURL, link: f.Link}
	case f.Taken != nil && (!f.Production || f.ProductionWhy == ""):
		return path{name: WayRoute, address: f.Taken.URL, route: f.Taken}
	case f.Production && f.ProductionWhy != "":
		return path{name: WayRoute}
	case f.ViaProxy || proxied(f):
		return path{name: WayProxy}
	}
	return path{name: WayForward}
}

// forwards says the way is one that reads the object: deck's own forward or the service proxy.
func (p path) forwards() bool { return p.name == WayForward || p.name == WayProxy }

// proxied says a read the port-forward was refused does not stop the page: the service proxy serves it.
func proxied(f Facts) bool {
	return f.Refused != "" && f.ProxyServes && (f.ViaProxy || !f.NoFallback)
}

// answered says the route or link open goes by answered as a web page, whatever the cluster says of the pods behind it:
// they may be outside the cluster.
func (p path) answered() bool {
	return p.route != nil && p.route.Working || p.link != nil && p.link.Page
}

// unlessAnswered is the check, which has no cause when the page was seen to answer.
func unlessAnswered(check func(Facts, path) *Cause) func(Facts, path) *Cause {
	return func(f Facts, way path) *Cause {
		if way.answered() {
			return nil
		}
		return check(f, way)
	}
}

// missing is the cause when the object is not there, or the forward may not read it. A route or a link opens without that
// read.
func missing(f Facts, way path) *Cause {
	switch {
	case f.Missing != "":
		return &Cause{CheckService, f.Missing, "create it, or correct the entry or the annotation that names it"}
	case f.Refused != "" && way.forwards() && !proxied(f):
		return &Cause{CheckPermissions, f.Refused, fixPermissions}
	}
	return nil
}

func pods(f Facts, _ path) *Cause {
	st := f.Pods
	if st == nil || f.PodsUnread != "" || st.PodsReady > 0 {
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

// route is the cause when only a route opens the page and none does.
func route(f Facts, way path) *Cause {
	if way.name != WayRoute || way.route != nil {
		return nil
	}
	summary := "no public route opens it: " + f.ProductionWhy
	if len(f.Routes) > 0 {
		summary += "; " + broken(f.Routes[0])
	}
	return &Cause{CheckRoute, summary, "publish an HTTPRoute or Ingress for the Service, or fix the one it has; " + fixOwnForward}
}

// broken words a route that does not work: its state, and what is known about why.
func broken(r routes.Result) string {
	text := r.Label() + " is " + r.State()
	if len(r.Notes) > 0 {
		text += ": " + strings.Join(r.Notes, "; ")
	}
	return text
}

// page is the cause when a link's own address does not answer as a web page; the route that publishes it says more.
func page(f Facts, way path) *Cause {
	if way.name != WayLink {
		return nil
	}
	if way.link == nil {
		// nothing was sent: a route the cluster rejected is still known not to work
		if len(f.Routes) > 0 && f.Routes[0].Rejected != "" {
			return &Cause{CheckRoute, broken(f.Routes[0]), "fix the route"}
		}
		return nil
	}
	if way.link.Page {
		return nil
	}
	summary := way.address + " does not answer as a web page: " + way.link.Line
	if len(f.Routes) > 0 {
		summary += "; " + broken(f.Routes[0])
	}
	return &Cause{CheckPage, summary, "check the address and that the application is up"}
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
	out := append(readNotes(f, way), unheeded(f, way)...)
	if way.route != nil && way.route.Skipped {
		out = append(out, "no request was sent to "+way.address+": checkLinks does not allow one")
	}
	if cert := certOf(way); cert != nil && cert.NotAfter.Sub(f.Now) < renewSoon {
		out = append(out, "the certificate ends on "+cert.NotAfter.UTC().Format(time.DateOnly))
	}
	return append(out, unusedBroken(f.Routes, way)...)
}

// readNotes words the reads that were refused and do not stop the page.
func readNotes(f Facts, way path) []string {
	var out []string
	if f.Refused != "" && (!way.forwards() || proxied(f)) {
		out = append(out, f.Refused)
	}
	if proxied(f) && !f.ViaProxy {
		out = append(out, "the port-forward cannot be started, so deck serves the page through the service proxy")
	}
	if f.PodsUnread != "" {
		out = append(out, f.PodsUnread)
	}
	return out
}

// unheeded words what the cluster says of the pods behind a page that answers.
func unheeded(f Facts, way path) []string {
	if !way.answered() {
		return nil
	}
	var out []string
	for _, check := range []func(Facts, path) *Cause{pods, endpoints} {
		if c := check(f, way); c != nil {
			out = append(out, c.Summary)
		}
	}
	return out
}

// unusedBroken words the routes that do not work when the page is reached another way.
func unusedBroken(found []routes.Result, way path) []string {
	if way.name == WayRoute || way.name == WayLink {
		return nil
	}
	var out []string
	for _, r := range found {
		if !r.Working && !r.Skipped {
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
	case f.ProxyRefused == "" && !f.NoFallback:
		r.Way = WayProxy
		r.Notes = append(r.Notes, "the port-forward is refused, so deck serves the page through the service proxy")
		return nil
	}
	return &Cause{CheckPermissions, f.ForwardRefused, fixPermissions}
}
