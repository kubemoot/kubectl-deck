package discovery

// Who may say that a route leads to a Service. Anyone who can create an HTTPRoute can name a Service of another team as
// its backend with a host of their own, so a route counts only when the cluster vouches for it.

import (
	"context"
	"reflect"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Why a route is not used.
const (
	WhyNotAccepted = "not accepted"
	WhyNoGrant     = "no ReferenceGrant"
)

const (
	gatewayGroup     = "gateway.networking.k8s.io"
	kindGateway      = "Gateway"
	kindHTTPRoute    = "HTTPRoute"
	kindService      = "Service"
	condAccepted     = "Accepted"
	condResolved     = "ResolvedRefs"
	keySpec          = "spec"
	keyName          = "name"
	keyNamespace     = "namespace"
	keyObservedAt    = "observedGeneration"
	keyParentRefs    = "parentRefs"
	conditionIsTrue  = "True"
	parentDescriptor = "parentRef"
)

// GrantGVRs are the versions of the ReferenceGrant deck reads, the newest first.
var GrantGVRs = []schema.GroupVersionResource{
	{Group: gatewayGroup, Version: "v1", Resource: "referencegrants"},
	{Group: gatewayGroup, Version: "v1beta1", Resource: "referencegrants"},
}

// AcceptedByAGateway says whether a parent the HTTPRoute names reports the route, as it is now, both accepted and with
// its references resolved.
func AcceptedByAGateway(u *unstructured.Unstructured) bool {
	parents, _, _ := unstructured.NestedSlice(u.Object, "status", "parents")
	for _, raw := range parents {
		p, _ := raw.(map[string]any)
		conds, _ := p["conditions"].([]any)
		if listedParent(u, p[parentDescriptor]) && currentlyTrue(conds, condAccepted, u.GetGeneration()) &&
			currentlyTrue(conds, condResolved, u.GetGeneration()) {
			return true
		}
	}
	return false
}

// listedParent says whether the parent a status speaks of is one spec.parentRefs names.
func listedParent(u *unstructured.Unstructured, parent any) bool {
	refs, _, _ := unstructured.NestedSlice(u.Object, keySpec, keyParentRefs)
	want, ok := parent.(map[string]any)
	return ok && slices.ContainsFunc(refs, func(ref any) bool {
		m, ok := ref.(map[string]any)
		return ok && reflect.DeepEqual(parentIdentity(u, m), parentIdentity(u, want))
	})
}

// parentIdentity is a parent reference with the values the API defaults filled in.
func parentIdentity(u *unstructured.Unstructured, ref map[string]any) [6]any {
	or := func(key, fallback string) any {
		if s, ok := ref[key].(string); ok {
			return s
		}
		return fallback
	}
	return [6]any{or("group", gatewayGroup), or("kind", kindGateway), or(keyNamespace, u.GetNamespace()), or(keyName, ""),
		or("sectionName", ""), ref["port"]}
}

// currentlyTrue says whether the conditions report the type as true for this generation of the object. A condition that
// does not say which generation it saw is stale.
func currentlyTrue(conds []any, kind string, generation int64) bool {
	for _, raw := range conds {
		c, _ := raw.(map[string]any)
		if c["type"] == kind {
			seen, ok := c[keyObservedAt].(int64)
			return ok && seen == generation && c["status"] == conditionIsTrue
		}
	}
	return false
}

// GrantAllows says whether the ReferenceGrant lets an HTTPRoute of the namespace reach the Service.
func GrantAllows(grant *unstructured.Unstructured, routeNamespace, service string) bool {
	from, _, _ := unstructured.NestedSlice(grant.Object, keySpec, "from")
	to, _, _ := unstructured.NestedSlice(grant.Object, keySpec, "to")
	return anyOf(from, func(m map[string]any) bool {
		return m["group"] == gatewayGroup && m["kind"] == kindHTTPRoute && m[keyNamespace] == routeNamespace
	}) && anyOf(to, func(m map[string]any) bool {
		name, _ := m[keyName].(string)
		return (m["group"] == "" || m["group"] == nil) && m["kind"] == kindService && (name == "" || name == service)
	})
}

func anyOf(list []any, match func(map[string]any) bool) bool {
	return slices.ContainsFunc(list, func(v any) bool {
		m, _ := v.(map[string]any)
		return match(m)
	})
}

// grantCache reads the ReferenceGrants of a namespace once in a run.
type grantCache map[string][]unstructured.Unstructured

// grantsOf are the ReferenceGrants of the namespace, from the first version that lists; none when none does, so grants
// that cannot be listed allow nothing.
func (d Discoverer) grantsOf(ctx context.Context, cache grantCache, namespace string) []unstructured.Unstructured {
	if got, ok := cache[namespace]; ok {
		return got
	}
	var found []unstructured.Unstructured
	for _, gvr := range GrantGVRs {
		list, err := d.Dynamic.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
		if err == nil {
			found = list.Items
			break
		}
	}
	cache[namespace] = found
	return found
}

// judgeRoute says why the HTTPRoute does not count, or "".
func (d Discoverer) judgeRoute(ctx context.Context, u *unstructured.Unstructured, cache grantCache) string {
	if !AcceptedByAGateway(u) {
		return WhyNotAccepted
	}
	for _, key := range routeBackends(u) {
		namespace, service, _ := strings.Cut(key, "/")
		if namespace == u.GetNamespace() {
			continue
		}
		grants := d.grantsOf(ctx, cache, namespace)
		if !slices.ContainsFunc(grants, func(g unstructured.Unstructured) bool {
			return GrantAllows(&g, u.GetNamespace(), service)
		}) {
			return WhyNoGrant
		}
	}
	return ""
}
