package routes

import (
	"context"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/weburl"
)

const (
	defaultHTTPPort  = 80
	defaultHTTPSPort = 443
)

// A source of routes: the resource to list, and how one object of it makes a route to a Service.
type source struct {
	kind  Kind
	gvr   schema.GroupVersionResource
	build func(*unstructured.Unstructured, Query) (Route, bool)
}

var sources = []source{
	{KindHTTPRoute, schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}, httpRouteFor},
	{KindIngress, schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}, ingressFor},
	{KindVirtualService, schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1", Resource: "virtualservices"}, virtualServiceFor},
	{KindVirtualService, schema.GroupVersionResource{Group: "networking.istio.io", Version: "v1beta1", Resource: "virtualservices"}, virtualServiceFor},
}

// listing is one list call, made once for the run.
type listing struct {
	once  sync.Once
	items []unstructured.Unstructured
	// err is why the list failed; nil when it was read.
	err    error
	failed bool
}

type listKey struct {
	gvr       schema.GroupVersionResource
	namespace string
}

// Finder reads the cluster for the routes of a Service. It keeps every list it makes for the run, so the entries of a menu
// share one list of HTTPRoutes and not one each. Make it with NewFinder; drop it to read again.
type Finder struct {
	Dynamic dynamic.Interface
	Client  kube.Client

	mu    sync.Mutex
	lists map[listKey]*listing
	// serviceErr is why a Service could not be read, by namespace/name.
	serviceErr map[string]error
}

// NewFinder returns a Finder that reads through the clients; either may be nil, and what needs it is then skipped.
func NewFinder(dyn dynamic.Interface, client kube.Client) *Finder {
	return &Finder{Dynamic: dyn, Client: client, lists: map[listKey]*listing{}}
}

// list makes the list call once. A resource the cluster does not have, or that the person may not list, is a failed list and
// no error: the caller falls back, or goes on without it.
func (f *Finder) list(ctx context.Context, gvr schema.GroupVersionResource, namespace string) *listing {
	key := listKey{gvr, namespace}
	f.mu.Lock()
	l := f.lists[key]
	if l == nil {
		l = &listing{}
		f.lists[key] = l
	}
	f.mu.Unlock()
	l.once.Do(func() {
		if f.Dynamic == nil {
			l.failed, l.err = true, errNoClient
			return
		}
		res, err := f.Dynamic.Resource(gvr).Namespace(namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			l.failed, l.err = true, err
			return
		}
		l.items = res.Items
	})
	return l
}

// items are the objects of the resource: every namespace's when the person may list them, else the Service's own namespace.
func (f *Finder) items(ctx context.Context, gvr schema.GroupVersionResource, namespace string) []unstructured.Unstructured {
	if all := f.list(ctx, gvr, metav1.NamespaceAll); !all.failed {
		return all.items
	}
	return f.list(ctx, gvr, namespace).items
}

// Find lists the public routes to the Service in the order deck prefers them: HTTPRoutes, Ingresses, VirtualServices, then
// the LoadBalancer address. Each carries the facts that say why it may not load. It makes no request to any route.
func (f *Finder) Find(ctx context.Context, q Query) []Result {
	var out []Route
	for _, s := range sources {
		items := f.items(ctx, s.gvr, q.Namespace)
		for i := range items {
			if r, ok := s.build(&items[i], q); ok {
				f.judgeGrant(ctx, &r, q)
				out = append(out, r)
			}
		}
	}
	if r, ok := f.loadBalancer(ctx, q); ok {
		out = append(out, r)
	}
	return f.finish(ctx, out, q)
}

// finish sorts the routes, drops one found twice (the two versions of a VirtualService), and adds the Service's own facts.
func (f *Finder) finish(ctx context.Context, found []Route, q Query) []Result {
	sort.SliceStable(found, func(i, j int) bool {
		if a, b := order(found[i].Kind), order(found[j].Kind); a != b {
			return a < b
		}
		return found[i].Object < found[j].Object
	})
	var service []string
	if len(found) > 0 {
		service = f.endpointFacts(ctx, q.Namespace, q.Service)
	}
	out := make([]Result, 0, len(found))
	seen := map[string]bool{}
	for _, r := range found {
		key := string(r.Kind) + " " + r.Object
		if seen[key] {
			continue
		}
		seen[key] = true
		r.Facts = append(append([]string(nil), r.Facts...), service...)
		out = append(out, Result{Route: r})
	}
	return out
}

// loadBalancer is the route the Service's own LoadBalancer address makes, or false when it is not one.
func (f *Finder) loadBalancer(ctx context.Context, q Query) (Route, bool) {
	if f.Client == nil {
		return Route{}, false
	}
	svc, err := f.Client.CoreV1().Services(q.Namespace).Get(ctx, q.Service, metav1.GetOptions{})
	if err != nil {
		f.noteService(q, err)
	}
	if err != nil || svc.Spec.Type != corev1.ServiceTypeLoadBalancer {
		return Route{}, false
	}
	return loadBalancerFor(svc, q), true
}

// loadBalancerFor is the route of a LoadBalancer Service: its first address, on the Service port the entry names.
func loadBalancerFor(svc *corev1.Service, q Query) Route {
	r := Route{Kind: KindLoadBalancer, Object: objectName(svc.Namespace, svc.Name), Namespace: svc.Namespace}
	addrs := svc.Status.LoadBalancer.Ingress
	if len(addrs) == 0 {
		r.Facts = []string{"the LoadBalancer has no address yet"}
		return r
	}
	host := addrs[0].Hostname
	if addrs[0].IP != "" {
		host = addrs[0].IP
	}
	port, scheme := lbPort(svc, q.Port)
	link := scheme + "://" + hostPort(host, port, scheme) + joinPath("", q.Path)
	if addressOK(link) {
		r.URL = link
	}
	return r
}

// lbPort is the Service port the entry names (by number, or by name), else the first TCP one, with its scheme by deck's
// rule: https for 443, 8443 and a name that says https.
func lbPort(svc *corev1.Service, want entry.PortRef) (int, string) {
	pick := pickPort(svc.Spec.Ports, want)
	if pick == nil {
		return 0, schemeHTTP
	}
	scheme := entry.PortRef(strconv.Itoa(int(pick.Port))).Scheme()
	if pick.Name != "" && entry.PortRef(pick.Name).Scheme() == schemeHTTPS {
		scheme = schemeHTTPS
	}
	return int(pick.Port), scheme
}

// pickPort is the TCP port the reference names, by number or by name, else the first TCP port, or nil when there is none.
func pickPort(ports []corev1.ServicePort, want entry.PortRef) *corev1.ServicePort {
	var first *corev1.ServicePort
	for i := range ports {
		p := &ports[i]
		if p.Protocol != "" && p.Protocol != corev1.ProtocolTCP {
			continue
		}
		if first == nil {
			first = p
		}
		if named(p, want) {
			return p
		}
	}
	return first
}

func named(p *corev1.ServicePort, want entry.PortRef) bool {
	if n, ok := want.Number(); ok {
		return int(p.Port) == n
	}
	return want != "" && p.Name == string(want)
}

// hostPort is the host with the port, left out when it is the scheme's usual one or there is none. A host that is an IPv6
// address is put in brackets.
func hostPort(host string, port int, scheme string) string {
	if port == 0 || (scheme == schemeHTTP && port == defaultHTTPPort) || (scheme == schemeHTTPS && port == defaultHTTPSPort) {
		if strings.Contains(host, ":") {
			return "[" + host + "]"
		}
		return host
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// addressOK says whether the browser rule accepts the address.
func addressOK(link string) bool {
	_, err := weburl.Validate(link)
	return err == nil
}
