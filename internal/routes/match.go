package routes

import (
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

const (
	schemeHTTP   = "http"
	schemeHTTPS  = "https"
	keySpec      = "spec"
	keyRules     = "rules"
	keyName      = "name"
	keyNamespace = "namespace"
)

// prefixTypes are the match types of an HTTPRoute, an Ingress and a VirtualService that are a prefix of the path.
var prefixTypes = map[string]bool{"": true, "PathPrefix": true, "Prefix": true, "ImplementationSpecific": true}

// serviceKey is the namespace/name key the Service is found by.
func (q Query) serviceKey() string { return discovery.ServiceKey(q.Namespace, q.Service) }

// asMap reads a value of an unstructured object as a map; anything else is an empty one.
func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

// usableHosts keeps the names a browser can open: no empty name, no wildcard, none twice.
func usableHosts(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, h := range in {
		h = strings.TrimSpace(h)
		if h == "" || strings.Contains(h, "*") || seen[h] {
			continue
		}
		seen[h] = true
		out = append(out, h)
	}
	return out
}

// external says the host can be reached from outside the cluster: a dotted name that is not a cluster-internal one.
func external(host string) bool {
	return strings.Contains(host, ".") && !strings.HasSuffix(host, ".svc") && !strings.HasSuffix(host, ".cluster.local")
}

// newRoute builds a route of a kind from the hostnames it answers to, the path of its match and the path the entry opens. The
// first hostname is the address and the others are listed; a route with no usable hostname, or an address the browser would
// refuse, is no route.
func newRoute(kind Kind, u *unstructured.Unstructured, scheme string, hosts []string, routePath string, q Query) (Route, bool) {
	hosts = usableHosts(hosts)
	if len(hosts) == 0 {
		return Route{}, false
	}
	link, err := weburl.Validate(scheme + "://" + hosts[0] + joinPath(routePath, q.Path))
	if err != nil {
		return Route{}, false
	}
	r := Route{Kind: kind, Object: objectName(u.GetNamespace(), u.GetName()), Namespace: u.GetNamespace(), URL: link}
	if len(hosts) > 1 {
		r.Hosts = hosts[1:min(len(hosts), maxHosts+1)]
	}
	return r, true
}

// prefixOf is the path of a match when its type is a prefix and the path is more than the root, else "".
func prefixOf(matchType, value string) string {
	if prefixTypes[matchType] && value != "/" {
		return value
	}
	return ""
}

// httpRouteFor is the route an HTTPRoute makes to the Service, or false when none of its rules names it.
func httpRouteFor(u *unstructured.Unstructured, q Query) (Route, bool) {
	rules, _, _ := unstructured.NestedSlice(u.Object, keySpec, keyRules)
	for _, raw := range rules {
		rule := asMap(raw)
		if !contains(discovery.RuleBackends(u.GetNamespace(), rule), q.serviceKey()) {
			continue
		}
		r, ok := newRoute(KindHTTPRoute, u, schemeHTTPS, discovery.RouteHostnames(u), httpMatchPath(rule), q)
		if ok {
			r.Facts, r.parents = httpRouteFacts(u), parentsOf(u)
			if !discovery.AcceptedByAGateway(u) {
				r.reject(RejectNotAccepted, "no Gateway has accepted this HTTPRoute with all its references resolved, so deck does not open it")
			}
		}
		return r, ok
	}
	return Route{}, false
}

// httpMatchPath is the prefix of the first match of a rule.
func httpMatchPath(rule map[string]any) string {
	matches := asList(rule["matches"])
	if len(matches) == 0 {
		return ""
	}
	path := asMap(asMap(matches[0])["path"])
	return prefixOf(asString(path["type"]), asString(path["value"]))
}

// ingressFor is the route an Ingress makes to the Service: the host and path of the first rule whose backend is it, and the
// hosts of the other rules whose backend it is.
func ingressFor(u *unstructured.Unstructured, q Query) (Route, bool) {
	// An Ingress backend is a Service of its own namespace, so one elsewhere names a Service of the same name, not this one.
	if u.GetNamespace() != q.Namespace {
		return Route{}, false
	}
	var hosts []string
	path, found := "", false
	for _, rule := range discovery.IngressRules(u) {
		p, ok := ingressPathFor(rule, q.Service)
		if !ok {
			continue
		}
		if !found {
			path, found = p, true
		}
		hosts = append(hosts, discovery.IngressRuleHost(rule))
	}
	usable := usableHosts(hosts)
	if !found || len(usable) == 0 {
		return Route{}, false
	}
	scheme := schemeHTTP
	if discovery.IngressTLSCovers(u, usable[0]) {
		scheme = schemeHTTPS
	}
	r, ok := newRoute(KindIngress, u, scheme, usable, path, q)
	if ok {
		r.Facts, r.secrets = ingressFacts(u), ingressSecrets(u, usable[0])
	}
	return r, ok
}

// ingressPathFor is the prefix of the first path of the rule whose backend is the Service, and whether one is.
func ingressPathFor(rule map[string]any, service string) (string, bool) {
	for _, p := range discovery.IngressRulePaths(rule) {
		if p.Service == service {
			return prefixOf(p.Type, p.Path), true
		}
	}
	return "", false
}

// virtualServiceFor is the route an Istio VirtualService makes to the Service: its external hosts, and the prefix of the
// first match of the first http route whose destination is the Service. Its scheme is https; the Gateway it binds to decides
// that, and deck does not read it.
func virtualServiceFor(u *unstructured.Unstructured, q Query) (Route, bool) {
	routes, _, _ := unstructured.NestedSlice(u.Object, keySpec, "http")
	for _, raw := range routes {
		rt := asMap(raw)
		if !routesTo(rt, u.GetNamespace(), q) {
			continue
		}
		hosts, _, _ := unstructured.NestedStringSlice(u.Object, keySpec, "hosts")
		var outside []string
		for _, h := range hosts {
			if external(h) {
				outside = append(outside, h)
			}
		}
		r, ok := newRoute(KindVirtualService, u, schemeHTTPS, outside, virtualMatchPath(rt), q)
		if ok && u.GetNamespace() != q.Namespace {
			r.reject(RejectElsewhere, "the VirtualService is in namespace "+cut(u.GetNamespace())+
				", and one counts only in the namespace of its Service, so deck does not open it")
		}
		return r, ok
	}
	return Route{}, false
}

// routesTo says whether a destination of the http route is the Service, by its short name, name.namespace or full name.
func routesTo(rt map[string]any, vsNamespace string, q Query) bool {
	for _, d := range asList(rt["route"]) {
		host := asString(asMap(asMap(d)["destination"])["host"])
		if hostIsService(host, vsNamespace, q) {
			return true
		}
	}
	return false
}

// hostIsService says whether a destination host names the Service: svc, svc.ns, svc.ns.svc or svc.ns.svc.cluster.local. A
// short name is in the namespace of the VirtualService.
func hostIsService(host, vsNamespace string, q Query) bool {
	name, rest, dotted := strings.Cut(host, ".")
	if name != q.Service {
		return false
	}
	if !dotted {
		return vsNamespace == q.Namespace
	}
	ns, tail, _ := strings.Cut(rest, ".")
	return ns == q.Namespace && (tail == "" || tail == "svc" || tail == "svc.cluster.local")
}

func virtualMatchPath(rt map[string]any) string {
	matches := asList(rt["match"])
	if len(matches) == 0 {
		return ""
	}
	return prefixOf("", asString(asMap(asMap(matches[0])["uri"])["prefix"]))
}
