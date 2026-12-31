package session

import (
	"context"
	"net/http"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/loginproxy"
	"github.com/kubemoot/kubectl-deck/internal/policy"
)

// labelTimeout is the most the one read of the cluster's policy label takes. It is a safety net: it ends with the answer.
const labelTimeout = 3 * time.Second

// productionWords is what an open says when the context is production and the entry has a login.
const productionWords = "production context: no login is copied or sent"

// Production says whether the settings mark the context deck is in as production.
func (s *Session) Production() bool { return s.productionIn(s.Current().Context) }

// productionIn says whether the settings mark the context as production. A settings file that cannot be read counts as
// production, so a broken file never turns the seatbelt off.
func (s *Session) productionIn(kubeContext string) bool {
	store := s.Store
	store.Warn, store.Shared = nil, nil // no shared file can set it, and the warning was given when the menu loaded
	f, err := store.Load()
	return err != nil || f.Production(kubeContext)
}

// seatbeltLogin is the header login of a running listener. It asks at every request whether the context of its forward is
// production by now, and then adds nothing.
type seatbeltLogin struct {
	production func() bool
	login      loginproxy.Login
}

// Apply adds the login, unless the context is production.
func (l seatbeltLogin) Apply(h http.Header) {
	if !l.production() {
		l.login.Apply(h)
	}
}

// forwardOnlyWords is what an open says for a link whose login is used only through the port-forward.
const forwardOnlyWords = "a link carries no login: p in the menu, or open --forward, forwards to the Service and uses it"

// sayForwardOnly says where the login of an annotation link is used, when it names one.
func sayForwardOnly(e entry.Entry, out *Opened) {
	if _, ok := e.Forwarded(); ok {
		out.Hint = forwardOnlyWords
	}
}

// withholdLogin says why the login of an entry that has one was not copied or sent.
func withholdLogin(e entry.Entry, out *Opened) {
	if e.HasCredential() {
		out.Hint = productionWords
	}
}

// labelRead is the one read of the label of a cluster.
type labelRead struct {
	pin   *cluster.Pinned
	label policy.Label
}

// Label is what the cluster deck is pinned to says it is, read once for the context, with its own credentials. It only
// labels the header and the open line: deck enforces nothing from it.
func (s *Session) Label(ctx context.Context) policy.Label {
	pin := s.Current()
	s.labelMu.Lock()
	defer s.labelMu.Unlock()
	if pin == nil || pin.Client == nil {
		return policy.Label{}
	}
	if s.label.pin != pin {
		ctx, cancel := context.WithTimeout(ctx, labelTimeout)
		defer cancel()
		s.label = labelRead{pin: pin, label: policy.Read(ctx, pin.Client)}
	}
	return s.label.label
}
