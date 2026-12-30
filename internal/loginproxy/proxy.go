package loginproxy

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// readHeaderTimeout is a safety net against a client that opens a connection and never sends its request.
const readHeaderTimeout = 10 * time.Second

// Login is what is added to each request.
type Login interface {
	Apply(h http.Header)
}

// Options say which forward a listener stands in front of.
type Options struct {
	// Label is the label of the entry's own host, <label>.localhost.
	Label string
	// Port is the port of the forward on 127.0.0.1, and Scheme what the application speaks there, http or https.
	Port   int
	Scheme string
	// Ready says the forward holds its port now. Nothing is sent when it does not: another program could hold it.
	Ready func() bool
}

// Proxy is a running listener.
type Proxy struct {
	host     string
	port     int
	upstream int
	scheme   string
	ready    func() bool
	rp       *httputil.ReverseProxy
	srv      *http.Server
	cancel   context.CancelFunc
	stop     sync.Once

	// wg counts the serving goroutines and the requests in flight; Close waits for all of them.
	wg       sync.WaitGroup
	mu       sync.Mutex
	closed   bool
	login    Login
	tokens   []*Token
	sessions []digest
}

// Start listens on a free loopback port and serves the login in front of the forward.
func Start(o Options, login Login) (*Proxy, error) {
	if o.Label == "" {
		return nil, errors.New("a header login needs a host name of the entry's own")
	}
	listeners, err := loopback.ListenBoth(0)
	if err != nil {
		return nil, fmt.Errorf("listening for the header login: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Proxy{
		host: strings.ToLower(o.Label) + "." + loopback.Name, port: listeners[0].Addr().(*net.TCPAddr).Port,
		upstream: o.Port, scheme: o.Scheme, ready: o.Ready, login: login, cancel: cancel,
	}
	p.rp = newReverseProxy(p, transport(o.Port, p.host))
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: readHeaderTimeout, BaseContext: func(net.Listener) context.Context { return ctx }}
	for _, l := range listeners {
		p.wg.Add(1)
		safego.Go(func() {
			defer p.wg.Done()
			_ = p.srv.Serve(l) // ends when Close closes the server; a failed listener leaves the address refusing
		})
	}
	return p, nil
}

// transport reaches the forward and nothing else: it dials the loopback port whatever a request names, and takes no
// proxy from the environment. The hop is deck's own port-forward, carried inside the API server's verified tunnel, to a
// pod whose certificate is usually self-signed, so that certificate is not verified.
func transport(port int, serverName string) http.RoundTripper {
	var d net.Dialer
	return &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return d.DialContext(ctx, network, net.JoinHostPort(loopback.HostV4, fmt.Sprint(port)))
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, ServerName: serverName}, //nolint:gosec // our own port-forward on loopback, inside the API server's verified tunnel; the pod's certificate is usually self-signed
	}
}

// URL is an address of this listener for a path of the application.
func (p *Proxy) URL(path string) string {
	return "http://" + net.JoinHostPort(p.host, fmt.Sprint(p.port)) + path
}

// Upstream is the port of the forward the listener stands in front of.
func (p *Proxy) Upstream() int { return p.upstream }

// SetLogin replaces what is added to each request, as a new open reads the credential again.
func (p *Proxy) SetLogin(login Login) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.login = login
}

func (p *Proxy) currentLogin() Login {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.login
}

// enter registers a request in flight, or says the listener has closed.
func (p *Proxy) enter() (func(), bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil, false
	}
	p.wg.Add(1)
	return p.wg.Done, true
}

// Close ends every session and one-time address, closes the listeners and connections, and waits for them.
func (p *Proxy) Close() {
	p.stop.Do(func() {
		p.mu.Lock()
		p.closed = true
		tokens := p.tokens
		p.tokens, p.sessions, p.login = nil, nil, nil
		p.mu.Unlock()
		for _, t := range tokens {
			t.finish()
		}
		p.cancel()
		_ = p.srv.Close()
		p.wg.Wait()
	})
}
