package discovery

import "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

// The readers here are the one place that knows where an HTTPRoute or an Ingress keeps its hosts and its backends. Discovery
// lists the entries those objects publish, and the route finder (internal/routes) finds the routes to one Service, so both
// read the objects through these and cannot drift apart.

// RouteHostnames are the hostnames of an HTTPRoute.
func RouteHostnames(u *unstructured.Unstructured) []string {
	hosts, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "hostnames")
	return hosts
}

// IngressRules are the rules of an Ingress.
func IngressRules(u *unstructured.Unstructured) []map[string]any {
	raw, _, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	out := make([]map[string]any, 0, len(raw))
	for _, r := range raw {
		rule, _ := r.(map[string]any)
		out = append(out, rule)
	}
	return out
}

// IngressRuleHost is the host of one Ingress rule, or "".
func IngressRuleHost(rule map[string]any) string {
	host, _ := rule["host"].(string)
	return host
}

// IngressPath is one path of an Ingress rule and the Service its backend names.
type IngressPath struct {
	Service string
	// Type is the pathType and Path the path, as the object wrote them.
	Type, Path string
}

// IngressRulePaths are the paths of one Ingress rule, in order.
func IngressRulePaths(rule map[string]any) []IngressPath {
	http, _ := rule["http"].(map[string]any)
	paths, _ := http["paths"].([]any)
	out := make([]IngressPath, 0, len(paths))
	for _, p := range paths {
		path, _ := p.(map[string]any)
		ip := IngressPath{Service: IngressBackendService(path["backend"])}
		ip.Type, _ = path["pathType"].(string)
		ip.Path, _ = path["path"].(string)
		out = append(out, ip)
	}
	return out
}

// IngressBackendService is the Service name of an Ingress backend, or "".
func IngressBackendService(backend any) string {
	m, _ := backend.(map[string]any)
	svc, _ := m["service"].(map[string]any)
	name, _ := svc["name"].(string)
	return name
}
