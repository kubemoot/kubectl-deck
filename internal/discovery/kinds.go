package discovery

import (
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

func objectOf(u *unstructured.Unstructured) object {
	return object{namespace: u.GetNamespace(), name: u.GetName(), annotations: u.GetAnnotations(), labels: u.GetLabels()}
}

// fromService follows Homepage: a Service with an href opens that href; it is port-forwarded
// when it has no href or deck.kubemoot.org/forward is "true".
func fromService(u *unstructured.Unstructured, a *app) entry.Entry {
	o := objectOf(u)
	e := common(o, entry.SourceService, a)
	href := o.ann(annHref)
	if href != "" && o.ann(annForward) != trueValue {
		return linkEntry(e, href, forwardOfService(u, a))
	}
	e.Kind = entry.KindForward
	e.Target = "svc/" + o.name
	e.RemotePort = servicePort(u, o.ann(annTargetPort), a)
	if e.RemotePort == "" {
		refuse(&e, "the Service has no ports and no target-port annotation")
		e.Disabled = "no port to forward"
	}
	localPort(o, &e)
	pathFrom(o, &e)
	if a != nil {
		e.Host = a.host
	}
	hostFrom(o, &e)
	if e.Path == "" && a != nil {
		e.Path = a.path
	}
	return e
}

// forwardOfService is the forward behind the link of a Service with an href, on the port and path a forward of it takes.
func forwardOfService(u *unstructured.Unstructured, a *app) entry.Behind {
	o := objectOf(u)
	to := routeForward(o, o.name, servicePort(u, o.ann(annTargetPort), a))
	if a != nil && to.Path == "" {
		to.Path = a.path
	}
	if a != nil && to.Host == "" {
		to.Host = a.host
	}
	return to
}

// servicePort returns the annotated port, or the first port of the Service (its name when it has
// one, so a named target port resolves per pod).
func servicePort(u *unstructured.Unstructured, annotated string, a *app) entry.PortRef {
	if p := strings.TrimSpace(annotated); p != "" {
		return entry.PortRef(strings.ToLower(p))
	}
	if a != nil {
		if p := a.port(u); p != "" {
			return p
		}
	}
	ports, found, _ := unstructured.NestedSlice(u.Object, "spec", "ports")
	if !found || len(ports) == 0 {
		return ""
	}
	first, _ := ports[0].(map[string]any)
	if name, ok := first["name"].(string); ok && name != "" {
		return entry.PortRef(name)
	}
	return entry.PortRef(portNumber(first["port"]))
}

// portNumber returns a port the API gave as a number in the form deck compares and forwards, or "".
func portNumber(v any) string {
	switch n := v.(type) {
	case int64:
		return fmt.Sprint(n)
	case float64:
		return fmt.Sprint(int64(n))
	default:
		return ""
	}
}

// fromHTTPRoute opens the href, or https://<first hostname>.
func fromHTTPRoute(u *unstructured.Unstructured, _ *app) entry.Entry {
	o := objectOf(u)
	e := common(o, entry.SourceHTTPRoute, nil)
	href := o.ann(annHref)
	if href == "" {
		if hosts := RouteHostnames(u); len(hosts) > 0 {
			href = "https://" + hosts[0] + joinedPath(o, &e)
		}
	}
	fromRoute(&e, "HTTPRoute", routeBackends(u))
	return linkEntry(e, href, routeForward(o, e.Backend, routePort(u, e.Backend)))
}

// fromIngress opens the href, or the first rule's host (https when a TLS block names it).
func fromIngress(u *unstructured.Unstructured, _ *app) entry.Entry {
	o := objectOf(u)
	e := common(o, entry.SourceIngress, nil)
	href := o.ann(annHref)
	if href == "" {
		href = ingressHost(u, joinedPath(o, &e))
	}
	fromRoute(&e, "Ingress", ingressBackends(u))
	return linkEntry(e, href, routeForward(o, e.Backend, ingressPort(u, e.Backend)))
}

// joinedPath returns the path annotation to add after a host, checked by the rule the browser applies. A path that
// would change the host (such as "@evil.example") is refused and left out, so the entry opens the host alone.
func joinedPath(o object, e *entry.Entry) string {
	p := o.ann(annPath)
	if p == "" {
		return ""
	}
	if err := weburl.ValidPath(p); err != nil {
		refuse(e, "path ignored: "+err.Error())
		return ""
	}
	return p
}

func ingressHost(u *unstructured.Unstructured, path string) string {
	rules := IngressRules(u)
	if len(rules) == 0 {
		return ""
	}
	host := IngressRuleHost(rules[0])
	if host == "" {
		return ""
	}
	scheme := "http"
	if IngressTLSCovers(u, host) {
		scheme = "https"
	}
	return scheme + "://" + host + path
}

// IngressTLSCovers says whether a tls block of the Ingress names the host.
func IngressTLSCovers(u *unstructured.Unstructured, host string) bool {
	tls, _, _ := unstructured.NestedSlice(u.Object, "spec", "tls")
	for _, t := range tls {
		m, _ := t.(map[string]any)
		hosts, _ := m["hosts"].([]any)
		for _, h := range hosts {
			if s, _ := h.(string); s == host {
				return true
			}
		}
	}
	return false
}
