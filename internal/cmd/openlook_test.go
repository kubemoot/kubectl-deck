package cmd

import (
	"context"
	"net"
	"net/url"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/portcheck"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

// headerGiver hands every entry a header, as a header login's credential does.
type headerGiver struct{}

func (headerGiver) Prepare(context.Context, entry.Entry) (auth.Result, error) {
	return auth.Result{Hint: "sent", Header: &auth.Header{}}, nil
}

// linkOnlyBrowser cannot open a file, so a header login gives back its one-time address.
type linkOnlyBrowser struct{}

func (linkOnlyBrowser) Open(context.Context, string) error { return nil }

func TestASecondLookAtAPortLeavesALiveHeaderLoginOpen(t *testing.T) {
	a := newApp()
	a.inspect = func(_ context.Context, address, _ string) portcheck.Report {
		return portcheck.Report{Open: true, Page: true, Address: address}
	}
	h, _ := loginHarness(t, entry.LoginHeader)
	s, err := h.app.newSession(context.Background(), h.errOut)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.Browser = linkOnlyBrowser{}
	s.Auth = func(entry.Entry) auth.Authenticator { return headerGiver{} }
	s.Forwarder = &manyForwarder{}
	e := entry.Entry{Name: "web", Slug: "web", Kind: entry.KindForward, Namespace: "mon", Target: "svc/web", RemotePort: "80",
		Login: entry.LoginHeader, Credential: &entry.Credential{Source: entry.CredToken}, Cluster: fakeIdentity}
	listen := openHeaderLogin(t, s, e)
	if st := s.Status(e); st.State != forward.Up {
		t.Fatalf("status %+v", st)
	}
	if _, err := a.lookDeclared(context.Background(), s, e, ""); err != nil {
		t.Fatal(err)
	}
	c, err := net.Dial("tcp4", listen)
	if err != nil {
		t.Fatalf("the header login was closed by a look: %v", err)
	}
	_ = c.Close()
}

// openHeaderLogin opens the entry and gives where its login listens.
func openHeaderLogin(t *testing.T, s *session.Session, e entry.Entry) string {
	t.Helper()
	out, err := s.Open(context.Background(), e)
	if err != nil || out.Address == "" {
		t.Fatalf("%+v %v", out, err)
	}
	u, err := url.Parse(out.Address)
	if err != nil {
		t.Fatal(err)
	}
	return net.JoinHostPort("127.0.0.1", u.Port())
}
