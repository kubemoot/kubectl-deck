package routes

import (
	"context"
	"fmt"
	"strings"

	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

const (
	condTrue        = "True"
	condFalse       = "False"
	maxReason       = 120
	labelServiceFor = "kubernetes.io/service-name"
)

var (
	gvrGateway     = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}
	gvrCertificate = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
)

// secretRef names a Secret that holds a certificate.
type secretRef struct{ namespace, name string }

// cut shortens text taken from the cluster and cleans it for the screen.
func cut(s string) string {
	s = sanitize.Line(s)
	if r := []rune(s); len(r) > maxReason {
		return string(r[:maxReason]) + "..."
	}
	return s
}

// httpRouteFacts are the conditions an HTTPRoute's parents report as false: not accepted, references that do not resolve.
func httpRouteFacts(u *unstructured.Unstructured) []string {
	parents, _, _ := unstructured.NestedSlice(u.Object, "status", "parents")
	var out []string
	for _, p := range parents {
		pm := asMap(p)
		gateway := cut(asString(asMap(pm["parentRef"])[keyName]))
		for _, c := range asList(pm["conditions"]) {
			if fact := conditionFact(asMap(c), gateway); fact != "" {
				out = append(out, fact)
			}
		}
	}
	return out
}

// conditionFact words a false Accepted or ResolvedRefs condition of a route's parent, with the reason it gives.
func conditionFact(cond map[string]any, gateway string) string {
	if asString(cond["status"]) != condFalse {
		return ""
	}
	reason := cut(asString(cond["reason"]))
	switch asString(cond["type"]) {
	case "Accepted":
		return fmt.Sprintf("the HTTPRoute is not accepted by the Gateway %s (%s)", gateway, reason)
	case "ResolvedRefs":
		return fmt.Sprintf("the HTTPRoute has references the Gateway %s cannot resolve (%s)", gateway, reason)
	}
	return ""
}

// parentsOf are the Gateways an HTTPRoute attaches to.
func parentsOf(u *unstructured.Unstructured) []parent {
	refs, _, _ := unstructured.NestedSlice(u.Object, keySpec, "parentRefs")
	var out []parent
	for _, r := range refs {
		m := asMap(r)
		if kind := asString(m["kind"]); (kind != "" && kind != "Gateway") || asString(m[keyName]) == "" {
			continue
		}
		ns := asString(m[keyNamespace])
		if ns == "" {
			ns = u.GetNamespace()
		}
		out = append(out, parent{namespace: ns, name: asString(m[keyName]), section: asString(m["sectionName"])})
	}
	return out
}

// ingressFacts says when an Ingress has no address: the controller has not picked it up, or has nothing to give it.
func ingressFacts(u *unstructured.Unstructured) []string {
	addrs, _, _ := unstructured.NestedSlice(u.Object, "status", "loadBalancer", "ingress")
	if len(addrs) > 0 {
		return nil
	}
	return []string{"the Ingress has no address yet: no controller has picked it up"}
}

// ingressSecrets are the Secrets of the tls blocks that name the host.
func ingressSecrets(u *unstructured.Unstructured, host string) []secretRef {
	blocks, _, _ := unstructured.NestedSlice(u.Object, keySpec, "tls")
	var out []secretRef
	for _, b := range blocks {
		m := asMap(b)
		hosts := asList(m["hosts"])
		name := asString(m["secretName"])
		if name != "" && (len(hosts) == 0 || containsAny(hosts, host)) {
			out = append(out, secretRef{u.GetNamespace(), name})
		}
	}
	return out
}

func containsAny(list []any, want string) bool {
	for _, v := range list {
		if asString(v) == want {
			return true
		}
	}
	return false
}

// endpointFacts says when a Service has no ready pod behind it, from its EndpointSlices.
func (f *Finder) endpointFacts(ctx context.Context, namespace, service string) []string {
	if f.Client == nil {
		return nil
	}
	slices, err := f.Client.DiscoveryV1().EndpointSlices(namespace).List(ctx, metav1.ListOptions{LabelSelector: labelServiceFor + "=" + service})
	if err != nil {
		return nil
	}
	total, ready := countEndpoints(slices.Items)
	switch {
	case total == 0:
		return []string{"the Service has no endpoints: no pod matches it"}
	case ready == 0:
		return []string{fmt.Sprintf("the Service has no ready endpoints (0 of %d pods ready)", total)}
	}
	return nil
}

// countEndpoints counts the endpoints of the slices and the ones that are ready. An endpoint that does not say counts as
// ready, as the API defines it.
func countEndpoints(slices []discoveryv1.EndpointSlice) (total, ready int) {
	for _, s := range slices {
		for _, e := range s.Endpoints {
			total++
			if e.Conditions.Ready == nil || *e.Conditions.Ready {
				ready++
			}
		}
	}
	return total, ready
}

// CertificateFacts says when a cert-manager Certificate that issues the route's Secret is not ready. A cluster without
// cert-manager, or a person who may not list Certificates, gets nothing.
func (f *Finder) CertificateFacts(ctx context.Context, r Route) []string {
	if f.Dynamic == nil {
		return nil
	}
	var out []string
	for ns, names := range f.secretsByNamespace(ctx, r) {
		list, err := f.Dynamic.Resource(gvrCertificate).Namespace(ns).List(ctx, metav1.ListOptions{})
		if err != nil {
			continue
		}
		for i := range list.Items {
			if fact := notReady(&list.Items[i], names); fact != "" {
				out = append(out, fact)
			}
		}
	}
	return out
}

// notReady words a Certificate that issues one of the Secrets and whose Ready condition is not true.
func notReady(c *unstructured.Unstructured, secrets map[string]bool) string {
	secret, _, _ := unstructured.NestedString(c.Object, keySpec, "secretName")
	if !secrets[secret] {
		return ""
	}
	conds, _, _ := unstructured.NestedSlice(c.Object, "status", "conditions")
	for _, raw := range conds {
		cond := asMap(raw)
		if asString(cond["type"]) == "Ready" && asString(cond["status"]) != condTrue {
			return fmt.Sprintf("the cert-manager Certificate %s is not ready (%s)", cut(c.GetName()), cut(strings.TrimSpace(asString(cond["reason"])+" "+asString(cond["message"]))))
		}
	}
	return ""
}

// secretsByNamespace groups the Secrets of the route's certificate by namespace: the route's own, and the ones its Gateways'
// listeners name.
func (f *Finder) secretsByNamespace(ctx context.Context, r Route) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	add := func(s secretRef) {
		if out[s.namespace] == nil {
			out[s.namespace] = map[string]bool{}
		}
		out[s.namespace][s.name] = true
	}
	for _, s := range r.secrets {
		add(s)
	}
	for _, p := range r.parents {
		for _, s := range f.gatewaySecrets(ctx, p) {
			add(s)
		}
	}
	return out
}

// gatewaySecrets are the Secrets the listeners of a Gateway take their certificate from.
func (f *Finder) gatewaySecrets(ctx context.Context, p parent) []secretRef {
	gw, err := f.Dynamic.Resource(gvrGateway).Namespace(p.namespace).Get(ctx, p.name, metav1.GetOptions{})
	if err != nil {
		return nil
	}
	listeners, _, _ := unstructured.NestedSlice(gw.Object, keySpec, "listeners")
	var out []secretRef
	for _, l := range listeners {
		lm := asMap(l)
		if p.section != "" && asString(lm[keyName]) != p.section {
			continue
		}
		for _, ref := range asList(asMap(lm["tls"])["certificateRefs"]) {
			out = append(out, gatewaySecret(gw.GetNamespace(), asMap(ref)))
		}
	}
	return out
}

func gatewaySecret(gatewayNamespace string, ref map[string]any) secretRef {
	ns := asString(ref[keyNamespace])
	if ns == "" {
		ns = gatewayNamespace
	}
	return secretRef{ns, asString(ref[keyName])}
}
