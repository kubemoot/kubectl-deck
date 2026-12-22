package discovery

import (
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// ServiceKey names a Service the way the backends set does; the route finder uses it too.
func ServiceKey(namespace, name string) string { return namespace + "/" + name }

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
	return ServiceKey(ns, name)
}

func ingressBackends(u *unstructured.Unstructured) []string {
	var out []string
	if def, found, _ := unstructured.NestedMap(u.Object, "spec", "defaultBackend"); found {
		if name := IngressBackendService(def); name != "" {
			out = append(out, ServiceKey(u.GetNamespace(), name))
		}
	}
	for _, rule := range IngressRules(u) {
		for _, p := range IngressRulePaths(rule) {
			if p.Service != "" {
				out = append(out, ServiceKey(u.GetNamespace(), p.Service))
			}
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
	return ServiceKey(e.Namespace, name)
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
