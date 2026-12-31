package session

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/kubemoot/kubectl-deck/internal/auth"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/loginproxy"
)

// ErrNoBrowser says the browser was asked not to start: the address is for the person to open.
var ErrNoBrowser = errors.New("--no-browser is set")

// Why the way an entry is reached cannot carry a header, for the line that says the credential was copied.
const (
	notForward     = "only a forward can carry one"
	heldElsewhere  = "another terminal runs this forward, so deck cannot tell when its port is given up"
	throughService = "the Kubernetes API server removes the Authorization header from what its service proxy passes on"
	sharedHost     = "the entry opens on plain localhost, whose cookies every forward on it shares"
	notYetUsed     = "the forward waits for its first use, which deck does not make itself"
)

// fileOpener is a browser that can open a local file: a one-time address is put in a launcher file, never on a command
// line, which every user of the machine can read.
type fileOpener interface {
	OpenFile(ctx context.Context, path string) error
	// LauncherDir is the folder for the launcher page when the default private folder will not do (WSL), or "".
	LauncherDir(ctx context.Context) (string, error)
}

// headerRefused says why this open cannot send a header, or "" when it can.
func headerRefused(e entry.Entry, out Opened) string {
	switch {
	case e.Kind != entry.KindForward:
		return notForward
	case out.Proxied:
		return throughService
	case out.Reused:
		return heldElsewhere
	case out.Unused:
		return notYetUsed
	case e.HostLabel() == "":
		return sharedHost
	}
	return ""
}

// chooseLogin prepares the login the way this open can deliver it. An entry that asks for a header and cannot have one
// here has its credential copied, with the reason; any other way ends a header login an earlier open started.
func (s *Session) chooseLogin(ctx context.Context, c Connection, e entry.Entry, out *Opened) *auth.Header {
	if e.PublicRoute { // a route deck found carries no login, so nothing is read, copied or sent
		return nil
	}
	if e.AnnotationLink() { // nor does a link to an address an annotation gave: the login goes only through the forward
		sayForwardOnly(e, out)
		return nil
	}
	if s.Production() {
		s.dropLogin(c, e)
		withholdLogin(e, out)
		return nil
	}
	if e.LookOnly { // the entry carries no credential, so nothing is read, and an open login stays
		s.prepareLogin(ctx, c, e, out)
		return nil
	}
	refused := ""
	if e.HeaderLogin() {
		refused = headerRefused(e, *out)
	}
	if refused == "" && e.HeaderLogin() {
		return s.prepareLogin(ctx, c, e, out)
	}
	s.dropLogin(c, e)
	if refused != "" {
		e.Login = entry.LoginClipboard
	}
	s.prepareLogin(ctx, c, e, out)
	if refused != "" {
		out.Hint = auth.NotAsHeader(auth.Result{Hint: out.Hint}, refused).Hint
	}
	return nil
}

// openThroughLogin puts the header login in front of the forward the link reaches and sends the browser to its one-time
// address. When no listener can be started, the credential is copied instead and the forward's own address opens.
func (s *Session) openThroughLogin(ctx context.Context, c Connection, e entry.Entry, link string, out Opened, header *auth.Header) (Opened, error) {
	p, landing, err := s.loginFor(c, e, link, header)
	if err == nil {
		var tok *loginproxy.Token
		if tok, err = p.Mint(landing); err == nil {
			return s.sendBrowser(ctx, e, link, p.URL(landing), tok, out)
		}
	}
	e.Login = entry.LoginClipboard
	s.prepareLogin(ctx, c, e, &out)
	out.Warning = joinWarning(out.Warning, "the header login did not start: "+err.Error())
	return s.showPage(ctx, e, link, out, true)
}

// loginFor is the listener of the entry's header login on the forward this deck runs, started when there is none, with
// the path of the link the browser is to land on.
func (s *Session) loginFor(c Connection, e entry.Entry, link string, header *auth.Header) (*loginproxy.Proxy, string, error) {
	u, err := url.Parse(link)
	if err != nil {
		return nil, "", fmt.Errorf("reading the forward's address: %w", err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		return nil, "", fmt.Errorf("reading the forward's port: %w", err)
	}
	landing := (&url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery}).String()
	if landing == "" {
		landing = "/"
	}
	kubeContext := c.Pin.Context
	login := seatbeltLogin{production: func() bool { return s.productionIn(kubeContext) }, login: header}
	p, replaced, err := s.placeLogin(forwardKey(c.Pin.Identity, e), e, u.Scheme, port, login)
	if replaced != nil {
		replaced.Close() // outside the lock: a request in flight asks for the forward's state under it
	}
	return p, landing, err
}

// placeLogin keeps the entry's listener in front of the port, or starts one and hands back the one it replaced.
func (s *Session) placeLogin(key lock.Key, e entry.Entry, scheme string, port int, header loginproxy.Login) (p, replaced *loginproxy.Proxy, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.running[key.Name()]
	if st == nil {
		return nil, nil, errors.New("the forward was stopped")
	}
	old := st.logins[e.Name]
	if old != nil && old.Upstream() == port {
		old.SetLogin(header)
		return old, nil, nil
	}
	p, err = loginproxy.Start(loginproxy.Options{
		Label: e.HostLabel(), Port: port, Scheme: scheme, Ready: func() bool { return s.forwardUp(key) },
	}, header)
	if err != nil {
		return nil, nil, err
	}
	if st.logins == nil {
		st.logins = map[string]*loginproxy.Proxy{}
	}
	st.logins[e.Name] = p
	return p, old, nil
}

// dropLogin ends the header login of the entry, when an open asks for the clipboard instead.
func (s *Session) dropLogin(c Connection, e entry.Entry) {
	if e.Kind != entry.KindForward {
		return
	}
	s.mu.Lock()
	var p *loginproxy.Proxy
	if st := s.running[forwardKey(c.Pin.Identity, e).Name()]; st != nil {
		p = st.logins[e.Name]
		delete(st.logins, e.Name)
	}
	s.mu.Unlock()
	if p != nil {
		p.Close() // outside the lock: a request in flight asks for the forward's state under it
	}
}

func (s *Session) forwardUp(key lock.Key) bool {
	st := s.runningFor(key)
	return st != nil && st.handle.Status().State == forward.Up
}

// sendBrowser carries the one-time address to the browser. The address it reports as opened is the page without the
// one-time code; with --no-browser, and when no browser opens, it is the one-time address, for the person to open.
func (s *Session) sendBrowser(ctx context.Context, e entry.Entry, link, page string, tok *loginproxy.Token, out Opened) (Opened, error) {
	err := s.launch(ctx, tok)
	switch {
	case err == nil:
		out.URL = page
		s.afterOpen(ctx, e, link, &out, true) // the forward itself is looked at, with no login
		return out, nil
	case errors.Is(err, ErrNoBrowser):
		if err := s.Browser.Open(ctx, tok.Address); err != nil {
			return out, fmt.Errorf("showing the address: %w", err)
		}
		out.URL = tok.Address
		return out, nil
	}
	out.URL, out.NotOpened, out.Address = "", true, tok.Address
	out.Warning = joinWarning(out.Warning, "the browser did not open: "+err.Error())
	return out, nil
}

// launch writes the launcher page of the address and opens it; the page is removed when the address is used or ends.
func (s *Session) launch(ctx context.Context, tok *loginproxy.Token) error {
	opener, ok := s.Browser.(fileOpener)
	if !ok {
		return errors.New("this browser opener cannot open a file")
	}
	store := s.Locks
	dir, err := opener.LauncherDir(ctx)
	if err != nil {
		return err
	}
	if dir != "" {
		store = lock.Store{Dir: dir, Protected: true}
	}
	path, err := store.WriteLoginLauncher(tok.Address)
	if err != nil {
		return err
	}
	if err := opener.OpenFile(ctx, path); err != nil {
		lock.RemoveLauncher(path)
		return err
	}
	tok.SetRelease(func() { lock.RemoveLauncher(path) })
	return nil
}
