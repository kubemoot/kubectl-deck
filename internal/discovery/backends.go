package discovery

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// serviceKey names a Service the way the backends set does.
func serviceKey(namespace, name string) string { return namespace + "/" + name }

// backendsOf returns the Services an HTTPRoute or an Ingress sends traffic to, as namespace/name keys. A route's
// backendRef names a Service unless it says another kind, and lives in the route's namespace unless it says one.
func backendsOf(k kind, u *unstructured.Unstructured) []string {
	switch k.label {
	case "HTTPRoutes":
		return routeBackends(u)
	case "Ingresses":
		return ingressBackends(u)
	default:
		return nil
	}
}

func routeBackends(u *unstructured.Unstructured) []string {
	var out []string
	rules, _, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	for _, r := range rules {
		rule, _ := r.(map[string]any)
		out = append(out, RuleBackends(u.GetNamespace(), rule)...)
	}
	return out
}

// RuleBackends is the Services one rule of an HTTPRoute sends traffic to, as namespace/name keys; routeNamespace is the
// namespace of the route, which a backendRef without one belongs to.
func RuleBackends(routeNamespace string, rule map[string]any) []string {
	var out []string
	refs, _ := rule["backendRefs"].([]any)
	for _, ref := range refs {
		if key := routeRef(routeNamespace, ref); key != "" {
			out = append(out, key)
		}
	}
	return out
}

func routeRef(routeNamespace string, ref any) string {
	m, _ := ref.(map[string]any)
	name, _ := m["name"].(string)
	if kind, _ := m["kind"].(string); name == "" || (kind != "" && kind != "Service") {
		return ""
	}
	ns, _ := m["namespace"].(string)
	if ns == "" {
		ns = routeNamespace
	}
	return serviceKey(ns, name)
}

func ingressBackends(u *unstructured.Unstructured) []string {
	var out []string
	add := func(backend any) {
		m, _ := backend.(map[string]any)
		svc, _ := m["service"].(map[string]any)
		if name, _ := svc["name"].(string); name != "" {
			out = append(out, serviceKey(u.GetNamespace(), name))
		}
	}
	if def, found, _ := unstructured.NestedMap(u.Object, "spec", "defaultBackend"); found {
		add(def)
	}
	rules, _, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	for _, r := range rules {
		rule, _ := r.(map[string]any)
		http, _ := rule["http"].(map[string]any)
		paths, _ := http["paths"].([]any)
		for _, p := range paths {
			path, _ := p.(map[string]any)
			add(path["backend"])
		}
	}
	return out
}

// targetKey is the Service an entry forwards to, or "".
func targetKey(e entry.Entry) string {
	name, ok := entry.ServiceName(e.Target)
	if e.Kind != entry.KindForward || !ok {
		return ""
	}
	return serviceKey(e.Namespace, name)
}

// dropCovered removes the entries only the catalog found whose Service something annotated already publishes: a
// backend of a route or ingress that deck lists, or the target of an annotated entry. The annotated entry wins and
// keeps its plain name.
func dropCovered(es []entry.Entry, backends map[string]bool) []entry.Entry {
	covered := map[string]bool{}
	for k := range backends {
		covered[k] = true
	}
	for _, e := range es {
		if e.Source != entry.SourceCatalog {
			if k := targetKey(e); k != "" {
				covered[k] = true
			}
		}
	}
	out := es[:0:0]
	for _, e := range es {
		if e.Source == entry.SourceCatalog && covered[targetKey(e)] {
			continue
		}
		out = append(out, e)
	}
	return out
}

// RouteBackends is the Services an HTTPRoute sends traffic to, as namespace/name keys.
func RouteBackends(u *unstructured.Unstructured) []string { return routeBackends(u) }

// IngressBackends is the Services an Ingress sends traffic to, as namespace/name keys.
func IngressBackends(u *unstructured.Unstructured) []string { return ingressBackends(u) }

// ServiceKey is the namespace/name key the backend lists use.
func ServiceKey(namespace, name string) string { return serviceKey(namespace, name) }

// IngressTLSCovers says whether a tls block of the Ingress names the host.
func IngressTLSCovers(u *unstructured.Unstructured, host string) bool { return tlsCovers(u, host) }
