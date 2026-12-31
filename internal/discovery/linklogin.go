package discovery

import (
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

// routeForward is the forward behind the link of an annotated object: the Service of its own namespace, on the port, with
// the path and host the annotations give; without a Service there is none.
func routeForward(o object, service string, port entry.PortRef) entry.Behind {
	if service == "" {
		return entry.Behind{}
	}
	to := entry.Behind{Target: "svc/" + service, RemotePort: port}
	if p := o.ann(annPath); p != "" && weburl.ValidPath(p) == nil {
		to.Path = p
	}
	if h := strings.TrimSpace(o.ann(annHost)); h != "" && entry.ValidHost(h) {
		to.Host = h
	}
	return to
}

// routePort is the port the HTTPRoute sends traffic to the Service of its namespace on, or "".
func routePort(u *unstructured.Unstructured, service string) entry.PortRef {
	rules, _, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	for _, r := range rules {
		rule, _ := r.(map[string]any)
		refs, _ := rule["backendRefs"].([]any)
		for _, ref := range refs {
			m, _ := ref.(map[string]any)
			if routeRef(u.GetNamespace(), ref) == ServiceKey(u.GetNamespace(), service) {
				return entry.PortRef(portNumber(m["port"]))
			}
		}
	}
	return ""
}

// ingressPort is the port, a number or a name, the Ingress sends traffic to the Service on, or "".
func ingressPort(u *unstructured.Unstructured, service string) entry.PortRef {
	backends := []any{}
	if def, found, _ := unstructured.NestedMap(u.Object, "spec", "defaultBackend"); found {
		backends = append(backends, def)
	}
	for _, rule := range IngressRules(u) {
		http, _ := rule["http"].(map[string]any)
		paths, _ := http["paths"].([]any)
		for _, p := range paths {
			path, _ := p.(map[string]any)
			backends = append(backends, path["backend"])
		}
	}
	for _, b := range backends {
		if IngressBackendService(b) != service {
			continue
		}
		m, _ := b.(map[string]any)
		svc, _ := m["service"].(map[string]any)
		port, _ := svc["port"].(map[string]any)
		if name, ok := port["name"].(string); ok && name != "" {
			return entry.PortRef(name)
		}
		return entry.PortRef(portNumber(port["number"]))
	}
	return ""
}
