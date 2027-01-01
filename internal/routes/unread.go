package routes

import (
	"errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

var errNoClient = errors.New("there is no client to read it with")

// LookedAt names every kind of public route Find looks for, in words.
const LookedAt = "HTTPRoutes, Ingresses, Istio VirtualServices and the LoadBalancer address of the Service"

// Unread is a kind of route that could not be read, or could be read in part, and why.
type Unread struct {
	Kind Kind
	Why  string
}

// Unread are the kinds the lists and reads made for the query could not read. A kind the cluster does not have is read and
// holds nothing. A kind that may be listed only in the Service's namespace says so, since a route elsewhere is missed.
func (f *Finder) Unread(q Query) []Unread {
	var out []Unread
	for _, kind := range []Kind{KindHTTPRoute, KindIngress, KindVirtualService} {
		if why := f.whyUnread(kind, q.Namespace); why != "" {
			out = append(out, Unread{kind, why})
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.serviceErr[objectName(q.Namespace, q.Service)]; err != nil && !apierrors.IsNotFound(err) {
		out = append(out, Unread{KindLoadBalancer, words(err)})
	}
	return out
}

// whyUnread says why the kind could not be read, or "" when some version of it was read everywhere, or none is served.
func (f *Finder) whyUnread(kind Kind, namespace string) string {
	var failed error
	here := false
	for _, s := range sources {
		if s.kind != kind {
			continue
		}
		all := f.listed(listKey{s.gvr, metav1.NamespaceAll})
		if all == nil || !all.failed {
			return ""
		}
		if absent(all.err) {
			continue
		}
		failed = all.err
		if own := f.listed(listKey{s.gvr, namespace}); own != nil && !own.failed {
			here = true
		}
	}
	switch {
	case failed == nil:
		return ""
	case here:
		return "read only in namespace " + sanitize.Line(namespace) + ": " + words(failed)
	}
	return words(failed)
}

// listed is the list made for the key, or nil when none was.
func (f *Finder) listed(key listKey) *listing {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lists[key]
}

func (f *Finder) noteService(q Query, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.serviceErr == nil {
		f.serviceErr = map[string]error{}
	}
	f.serviceErr[objectName(q.Namespace, q.Service)] = err
}

// absent says the cluster does not serve the resource.
func absent(err error) bool { return apierrors.IsNotFound(err) || meta.IsNoMatchError(err) }

func words(err error) string {
	asked := kubeerr.Refusal{Verb: kubeerr.VerbList, Resource: kubeerr.Services}
	if w, ok := kubeerr.Refused(err, asked, "look for a route there"); ok {
		return w
	}
	_, w := kubeerr.Explain(err)
	return sanitize.Line(w)
}
