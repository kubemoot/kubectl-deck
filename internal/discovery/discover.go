package discovery

import (
	"context"
	"fmt"
	"sort"
	"strings"

	authzv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/metadata"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

type kind struct {
	label    string
	gvr      schema.GroupVersionResource
	build    func(*unstructured.Unstructured, *app) entry.Entry
	catalog  bool // Services only: the catalog may find these without an annotation
	optional bool
	gateway  bool // an HTTPRoute, which counts only when the cluster vouches for it
}

var kinds = []kind{
	{label: "Services", gvr: schema.GroupVersionResource{Version: "v1", Resource: "services"}, build: fromService, catalog: true},
	{label: "Ingresses", gvr: schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}, build: fromIngress},
	// The Gateway API may not be installed: its absence is not an error.
	{label: "HTTPRoutes", gvr: schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}, build: fromHTTPRoute, optional: true, gateway: true},
}

// Request is what one discovery run is asked for: the namespaces to read when listing all of them is not allowed,
// and whether the catalog of well-known dashboards is searched.
type Request struct {
	Namespaces []string
	Catalog    bool
}

// Result is what a discovery run found and what it could not read.
type Result struct {
	Entries []entry.Entry
	// Notes say why the menu may be shorter than expected: a namespace the person cannot list, a
	// resource they cannot read.
	Notes []string
	// Incomplete says something could not be read, or only some namespaces were: an entry may be missing.
	Incomplete bool
	// backends are the Services the listed routes and ingresses send traffic to, as namespace/name.
	backends map[string]bool
	// failures are the calls the cluster refused or could not make, by cause: each cause is told once, not once per
	// resource. A failure deck cannot name (kubeerr.Other) is told as it happened.
	failures map[kubeerr.Kind]*failure
}

// failure is the calls of one cause: how many, and the first, which the one note is worded from.
type failure struct {
	n     int
	first error
	what  string // what the first call was doing, such as "list Services in all namespaces"
}

// Discoverer lists the cluster with the person's own access: metadata only, then a full read of
// the objects that carry the enabling annotation.
type Discoverer struct {
	Meta    metadata.Interface
	Dynamic dynamic.Interface
	Client  kube.Client
	// Cluster is stamped on every entry, so a credential is never read from a different cluster.
	Cluster string
	// Context is the kubeconfig context the entries are read from; a login hint's commands name it with --context.
	Context string
	// Catalog turns on discovery of well-known dashboards by their standard labels, without an annotation.
	Catalog bool
}

// Discover finds the entries. namespaces are the namespaces to list when listing across all of them
// is not allowed (--namespace, the kubeconfig's namespace, the namespaces the settings file names).
func (d Discoverer) Discover(ctx context.Context, namespaces []string) Result {
	var res Result
	scope := uniqueSorted(namespaces)
	grants := grantCache{}
	for _, k := range kinds {
		nss, note := d.scopeFor(ctx, k, scope)
		if note != "" {
			res.Notes, res.Incomplete = append(res.Notes, note), true
		}
		for _, ns := range nss {
			d.collect(ctx, k, ns, grants, &res)
		}
	}
	res.noteFailures()
	res.Incomplete = res.Incomplete || ctx.Err() != nil
	res.Entries = qualifyDuplicates(dropCovered(res.Entries, res.backends))
	for i := range res.Entries {
		res.Entries[i].Cluster = d.Cluster
		res.Entries[i].LoginHint = fillContext(res.Entries[i].LoginHint, d.Context)
	}
	if len(res.Entries) == 0 && len(res.Notes) == 0 {
		res.Notes = append(res.Notes, d.emptyNote())
	}
	return res
}

// scopeFor decides whether the kind can be listed across all namespaces; when it cannot, it returns
// the namespaces to list instead and a note that says so.
func (d Discoverer) scopeFor(ctx context.Context, k kind, fallback []string) ([]string, string) {
	if d.canListAll(ctx, k.gvr) {
		return []string{metav1.NamespaceAll}, ""
	}
	if len(fallback) == 0 {
		fallback = []string{"default"}
	}
	return fallback, fmt.Sprintf("you cannot list %s across all namespaces, so only these namespaces were read: %s",
		k.label, strings.Join(fallback, ", "))
}

// canListAll asks the API server whether the person may list the resource in every namespace. An
// answer it cannot get counts as allowed: the list itself then reports a refusal.
func (d Discoverer) canListAll(ctx context.Context, gvr schema.GroupVersionResource) bool {
	if d.Client == nil {
		return true
	}
	review := &authzv1.SelfSubjectAccessReview{Spec: authzv1.SelfSubjectAccessReviewSpec{
		ResourceAttributes: &authzv1.ResourceAttributes{Verb: "list", Group: gvr.Group, Resource: gvr.Resource},
	}}
	got, err := d.Client.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
	if err != nil {
		return true
	}
	return got.Status.Allowed
}

// noteListFailure records why a list failed.
func (r *Result) noteListFailure(k kind, ns string, err error) {
	if k.optional && (apierrors.IsNotFound(err) || meta.IsNoMatchError(err)) {
		return // a missing API of an optional kind is silent
	}
	where := "all namespaces"
	if ns != metav1.NamespaceAll {
		where = "namespace " + ns
	}
	r.noteFailure("list "+k.label+" in "+where, err)
}

// noteFailure records a failed call. A cause kubeerr names is counted and told once at the end, however many calls
// failed for it; anything else is told as it happened.
func (r *Result) noteFailure(what string, err error) {
	r.Incomplete = true
	kind, words := kubeerr.Explain(err)
	if kind == kubeerr.Other {
		if apierrors.IsNotFound(err) {
			words = "not found"
		}
		r.Notes = append(r.Notes, "could not "+what+": "+words)
		return
	}
	if r.failures == nil {
		r.failures = map[kubeerr.Kind]*failure{}
	}
	f := r.failures[kind]
	if f == nil {
		f = &failure{first: err, what: what}
		r.failures[kind] = f
	}
	f.n++
}

// failureOrder is the order the notes of the causes are told in.
var failureOrder = []kubeerr.Kind{kubeerr.Credentials, kubeerr.Forbidden, kubeerr.Unreachable, kubeerr.Certificate, kubeerr.Plugin}

// noteFailures adds one note for each cause that failed calls.
func (r *Result) noteFailures() {
	for _, kind := range failureOrder {
		f := r.failures[kind]
		if f == nil {
			continue
		}
		_, words := kubeerr.Explain(f.first)
		at := f.what
		if f.n > 1 {
			at += fmt.Sprintf(" and %d more calls", f.n-1)
		}
		asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Services}
		if refusal, ok := kubeerr.Refused(f.first, asked, "finish discovery, which is incomplete (at "+at+")"); ok {
			r.Notes = append(r.Notes, refusal)
			continue
		}
		r.Notes = append(r.Notes, words+", so discovery is incomplete (at "+at+"). "+kubeerr.Advice(kind))
	}
}

func (d Discoverer) collect(ctx context.Context, k kind, ns string, grants grantCache, res *Result) {
	list, err := d.Meta.Resource(k.gvr).Namespace(ns).List(ctx, metav1.ListOptions{})
	if err != nil {
		res.noteListFailure(k, ns, err)
		return
	}
	for _, item := range list.Items {
		annotated := item.GetAnnotations()[annEnabled] == trueValue
		var a *app
		if k.catalog && d.Catalog {
			a = appFor(item.GetName(), item.GetLabels())
		}
		if !annotated && a == nil {
			continue
		}
		u, err := d.Dynamic.Resource(k.gvr).Namespace(item.GetNamespace()).Get(ctx, item.GetName(), metav1.GetOptions{})
		if err != nil {
			res.noteFailure(fmt.Sprintf("read %s %s/%s", k.label, item.GetNamespace(), item.GetName()), err)
			continue
		}
		if e, ok := d.build(k, u, a, annotated); ok {
			d.publish(ctx, k, u, e, grants, res)
		}
	}
}

// publish lists the entry of an object and records the Services it hides catalog entries of. An HTTPRoute that does not
// count is listed as not used and records none.
func (d Discoverer) publish(ctx context.Context, k kind, u *unstructured.Unstructured, e entry.Entry, grants grantCache, res *Result) {
	if k.gateway {
		if why := d.judgeRoute(ctx, u, grants); why != "" {
			res.Entries = append(res.Entries, notUsed(e, why))
			return
		}
	}
	res.Entries = append(res.Entries, e)
	res.noteBackends(k, u)
}

// notUsed is the row of a route that does not count: it says why and opens nothing.
func notUsed(e entry.Entry, why string) entry.Entry {
	e.URL, e.RouteRejected, e.AnnotatedURL, e.Behind = "", true, "", nil
	e.Disabled = "route not used: " + why
	return e
}

// build makes the entry for one object. An object only the catalog found is skipped when it is headless or has none
// of the app's ports: the label matched, but this Service is not the dashboard's front door. An annotated object
// is always built, and takes what the annotations do not say from the catalog.
func (d Discoverer) build(k kind, u *unstructured.Unstructured, a *app, annotated bool) (entry.Entry, bool) {
	if annotated {
		return k.build(u, a), true
	}
	if headless(u) || a.port(u) == "" {
		return entry.Entry{}, false
	}
	e := k.build(u, a)
	e.Source = entry.SourceCatalog
	return e, true
}

func uniqueSorted(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// qualifyDuplicates makes names unique, and always qualifies the name of a route that does not count. When names collide, no entry keeps the plain name: every colliding entry
// shows "name (namespace)", so the person sees each one and opening by the plain name is refused as ambiguous.
func qualifyDuplicates(es []entry.Entry) []entry.Entry {
	sort.SliceStable(es, func(i, j int) bool {
		if es[i].Namespace != es[j].Namespace {
			return es[i].Namespace < es[j].Namespace
		}
		return es[i].Name < es[j].Name
	})
	count := map[string]int{}
	for _, e := range es {
		if !e.RouteRejected {
			count[e.Name]++
		}
	}
	taken := map[string]bool{}
	for i := range es {
		base := es[i].Name
		if es[i].RouteRejected { // it never takes a plain name, so it cannot stand in the way of one
			es[i].Name = fmt.Sprintf("%s (%s, not used)", base, es[i].Namespace)
		} else if count[base] > 1 {
			es[i].Base = base
			es[i].Name = fmt.Sprintf("%s (%s)", base, es[i].Namespace)
		}
		name := es[i].Name
		for n := 2; taken[name]; n++ {
			name = fmt.Sprintf("%s (%s %d)", base, es[i].Namespace, n)
			es[i].Base = base
		}
		taken[name] = true
		es[i].Name = name
	}
	return es
}

// emptyNote says why nothing was found, naming the catalog only when it was on.
func (d Discoverer) emptyNote() string {
	if d.Catalog {
		return `no object carries the annotation gethomepage.dev/enabled: "true", and no Service matched the catalog of well-known dashboards`
	}
	return `no object carries the annotation gethomepage.dev/enabled: "true"`
}

// noteBackends records the Services a listed route or ingress sends traffic to.
func (r *Result) noteBackends(k kind, u *unstructured.Unstructured) {
	for _, key := range backendsOf(k, u) {
		if r.backends == nil {
			r.backends = map[string]bool{}
		}
		r.backends[key] = true
	}
}
