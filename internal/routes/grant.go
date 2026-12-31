package routes

import (
	"context"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const (
	gatewayGroup = "gateway.networking.k8s.io"
	kindService  = "Service"
	condAccepted = "Accepted"
	condResolved = "ResolvedRefs"
)

// gvrGrants are the versions of the ReferenceGrant deck reads, the newest first.
var gvrGrants = []schema.GroupVersionResource{
	{Group: gatewayGroup, Version: "v1", Resource: "referencegrants"},
	{Group: gatewayGroup, Version: "v1beta1", Resource: "referencegrants"},
}

// reject says why the route is not used to open a page: a word or two for its state, and a sentence for its notes. The
// first reason stays.
func (r *Route) reject(why, note string) {
	if r.Rejected == "" {
		r.Rejected = why
		r.Facts = append(r.Facts, note)
	}
}

// acceptedByAGateway says whether a parent of the HTTPRoute reports it both accepted and with its references resolved.
func acceptedByAGateway(u *unstructured.Unstructured) bool {
	parents, _, _ := unstructured.NestedSlice(u.Object, "status", "parents")
	for _, p := range parents {
		conds := asList(asMap(p)["conditions"])
		if holds(conds, condAccepted) && holds(conds, condResolved) {
			return true
		}
	}
	return false
}

// holds says whether the conditions report the type as true.
func holds(conds []any, kind string) bool {
	for _, raw := range conds {
		c := asMap(raw)
		if asString(c["type"]) == kind {
			return asString(c["status"]) == condTrue
		}
	}
	return false
}

// judgeGrant rejects an HTTPRoute of another namespace that no ReferenceGrant of the Service's namespace allows. Grants
// that cannot be listed (no right to, or no such resource) allow nothing.
func (f *Finder) judgeGrant(ctx context.Context, r *Route, q Query) {
	if r.Kind != KindHTTPRoute || r.Namespace == q.Namespace || r.Rejected != "" {
		return
	}
	grants, err := f.grants(ctx, q.Namespace)
	for i := range grants {
		if allows(&grants[i], r.Namespace, q.Service) {
			return
		}
	}
	note := "the HTTPRoute is in namespace " + cut(r.Namespace) + " and no ReferenceGrant in namespace " + cut(q.Namespace) +
		" allows it to reach the Service, so deck does not open it"
	if err != nil {
		note = "the HTTPRoute is in namespace " + cut(r.Namespace) + " and deck cannot list the ReferenceGrants of namespace " +
			cut(q.Namespace) + " (" + words(err) + "), so deck does not open it"
	}
	r.reject(RejectNoGrant, note)
}

// grants are the ReferenceGrants of the namespace, from the first version that lists, else why none did.
func (f *Finder) grants(ctx context.Context, namespace string) ([]unstructured.Unstructured, error) {
	var failed error
	for _, gvr := range gvrGrants {
		l := f.list(ctx, gvr, namespace)
		if !l.failed {
			return l.items, nil
		}
		if failed == nil || !absent(l.err) {
			failed = l.err
		}
	}
	return nil, failed
}

// allows says whether the grant lets an HTTPRoute of the namespace reach the Service.
func allows(grant *unstructured.Unstructured, routeNamespace, service string) bool {
	from, _, _ := unstructured.NestedSlice(grant.Object, keySpec, "from")
	to, _, _ := unstructured.NestedSlice(grant.Object, keySpec, "to")
	return anyOf(from, func(m map[string]any) bool {
		return asString(m["group"]) == gatewayGroup && asString(m["kind"]) == string(KindHTTPRoute) && asString(m[keyNamespace]) == routeNamespace
	}) && anyOf(to, func(m map[string]any) bool {
		name := asString(m[keyName])
		return asString(m["group"]) == "" && asString(m["kind"]) == kindService && (name == "" || name == service)
	})
}

func anyOf(list []any, match func(map[string]any) bool) bool {
	for _, v := range list {
		if match(asMap(v)) {
			return true
		}
	}
	return false
}
