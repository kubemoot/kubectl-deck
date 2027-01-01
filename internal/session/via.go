package session

import (
	"context"
	"errors"
	"fmt"

	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/lock"
)

// deniedError is a forward that could not come up. Its text is the forward's own reason, as ever; denied says the
// cluster refused the account, which is the one failure that makes the service proxy worth trying.
type deniedError struct {
	reason string
	denied bool
}

func (e *deniedError) Error() string { return "cannot forward: " + e.reason }

// Words of the access review, and of the note a person reads when the page is served through the proxy.
const (
	verbGet      = kubeerr.VerbGet
	subProxy     = "proxy"
	resServices  = kubeerr.Services
	resPods      = kubeerr.Pods
	fallbackNote = "the port-forward was refused (your account may not create pods/portforward), so the page is served through the Kubernetes API service proxy, which your account may use (%s %s/proxy)"
)

// startForward starts the entry's forward the way it asks. With via proxy it goes through the service proxy; with via
// forward it is the port-forward alone; with neither it is the port-forward, and when the cluster refuses that with
// Forbidden and an access review says the account may get the proxy of this object, the service proxy takes its place,
// on the same port and the same lock, with a note saying so. Any other failure keeps the port-forward's own message.
func (s *Session) startForward(ctx context.Context, c Connection, e entry.Entry, key lock.Key, port int) (launch, error) {
	if e.Via == entry.ViaProxy {
		if c.Proxy == nil {
			return launch{}, errors.New("this connection has no service proxy")
		}
		return s.startOne(ctx, c, e, key, port, c.Proxy, entry.ViaProxy)
	}
	l, err := s.startOne(ctx, c, e, key, port, c.Forwarder, "")
	var refused *deniedError
	if err == nil || e.Via != "" || c.Proxy == nil || !errors.As(err, &refused) || !refused.denied {
		return l, err
	}
	resource, ok := s.proxyAllowed(ctx, c, e)
	if !ok {
		return l, err
	}
	l, perr := s.startOne(ctx, c, e, key, port, c.Proxy, entry.ViaProxy)
	if perr != nil {
		return launch{}, fmt.Errorf("%w; the service proxy was tried and failed: %w", err, perr)
	}
	l.note = fmt.Sprintf(fallbackNote, verbGet, resource)
	return l, nil
}

// proxyFallback is what startForward does on a refusal, for a forward that is refused only at its first use.
func (s *Session) proxyFallback(c Connection, e entry.Entry) forward.Fallback {
	return func(ctx context.Context) (forward.Forwarder, string, bool) {
		resource, ok := s.proxyAllowed(ctx, c, e)
		if !ok {
			return nil, "", false
		}
		note := fmt.Sprintf(fallbackNote, verbGet, resource)
		if entry.SchemeVia("", e.RemotePort) != entry.SchemeVia(entry.ViaProxy, e.RemotePort) {
			note += "; its address is now " + entry.SchemeVia(entry.ViaProxy, e.RemotePort)
		}
		return c.Proxy, note, true
	}
}

// ProxyAccess is the question proxyAllowed asks, on the current connection, for doctor. resource is "services" or
// "pods", the one asked about, also when refused. An error means there is no answer: the object or the review could not be
// read.
func (s *Session) ProxyAccess(ctx context.Context, e entry.Entry) (resource string, allowed bool, err error) {
	return askProxy(ctx, s.conn(), e)
}

// proxyAllowed asks the API server, with a SelfSubjectAccessReview, whether this account may get the proxy of the
// entry's object: services/proxy of the Service, or pods/proxy of the pod a workload or a pod target goes through. It
// returns the resource asked, in words. Anything that goes wrong asking is "not allowed": the port-forward's own
// message stays.
func (s *Session) proxyAllowed(ctx context.Context, c Connection, e entry.Entry) (string, bool) {
	resource, allowed, err := askProxy(ctx, c, e)
	return resource, allowed && err == nil
}

// askProxy reviews the access to the proxy of the entry's object.
func askProxy(ctx context.Context, c Connection, e entry.Entry) (string, bool, error) {
	resource, name, err := proxyObject(ctx, c, e)
	if err != nil {
		return "", false, err
	}
	review := &authv1.SelfSubjectAccessReview{Spec: authv1.SelfSubjectAccessReviewSpec{
		ResourceAttributes: &authv1.ResourceAttributes{
			Namespace: e.Namespace, Verb: verbGet, Resource: resource, Subresource: subProxy, Name: name,
		},
	}}
	got, err := c.Pin.Client.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, review, metav1.CreateOptions{})
	if err != nil {
		return resource, false, err
	}
	return resource, got.Status.Allowed, nil
}

// proxyObject is the object whose proxy the page would go through, as the resource and its name: the Service, or the
// pod a pod proxy would use.
func proxyObject(ctx context.Context, c Connection, e entry.Entry) (resource, name string, err error) {
	if ref, perr := entry.ParseRef(e.Target); perr == nil && ref.Kind == entry.ResService && e.Pod == "" {
		return resServices, ref.Name, nil
	}
	pod, _, err := forward.ResolvePod(ctx, c.Pin.Client, specFor(e, 0), "")
	return resPods, pod, err
}

// reuseNote says so when the forward another terminal runs is not the way this entry asks for.
func reuseNote(e entry.Entry, info lock.Info) string {
	switch {
	case e.Via == entry.ViaProxy && info.Via != entry.ViaProxy:
		return "using the port-forward another terminal runs, not the service proxy"
	case e.Via == entry.ViaForward && info.Via == entry.ViaProxy:
		return "using the service proxy another terminal runs, not a port-forward"
	}
	return ""
}
