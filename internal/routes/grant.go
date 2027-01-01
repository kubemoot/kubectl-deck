package routes

import (
	"context"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

const (
	gatewayGroup = "gateway.networking.k8s.io"
	kindService  = "Service"
)

// reject says why the route is not used to open a page: a word or two for its state, and a sentence for its notes. The
// first reason stays.
func (r *Route) reject(why, note string) {
	if r.Rejected == "" {
		r.Rejected = why
		r.Facts = append(r.Facts, note)
	}
}

// judgeGrant rejects an HTTPRoute of another namespace that no ReferenceGrant of the Service's namespace allows. Grants
// that cannot be listed (no right to, or no such resource) allow nothing.
func (f *Finder) judgeGrant(ctx context.Context, r *Route, q Query) {
	if r.Kind != KindHTTPRoute || r.Namespace == q.Namespace || r.Rejected != "" {
		return
	}
	grants, err := f.grants(ctx, q.Namespace)
	for i := range grants {
		if discovery.GrantAllows(&grants[i], r.Namespace, q.Service) {
			return
		}
	}
	note := "the HTTPRoute is in namespace " + cut(r.Namespace) + " and no ReferenceGrant in namespace " + cut(q.Namespace) +
		" allows it to reach the Service, so deck does not open it"
	if err != nil {
		note = "the HTTPRoute is in namespace " + cut(r.Namespace) + ": " + grantsUnread(err, cut(q.Namespace))
	}
	r.reject(discovery.GrantRefusal(err), note)
}

// grantsUnread says why the grants of the namespace could not be read and what follows.
func grantsUnread(err error, namespace string) string {
	asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: "referencegrants", Namespace: namespace}
	if said, ok := kubeerr.Refused(err, asked, "list the ReferenceGrants that could allow the route, and does not open it"); ok {
		return said
	}
	return "deck cannot list the ReferenceGrants of namespace " + namespace + " (" + words(err) + "), so deck does not open it"
}

// grants are the ReferenceGrants of the namespace, else why they were not listed.
func (f *Finder) grants(ctx context.Context, namespace string) ([]unstructured.Unstructured, error) {
	return discovery.ListGrants(func(gvr schema.GroupVersionResource) ([]unstructured.Unstructured, error) {
		l := f.list(ctx, gvr, namespace)
		if l.failed {
			return nil, l.err
		}
		return l.items, nil
	})
}
