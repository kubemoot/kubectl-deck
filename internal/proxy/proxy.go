// Package proxy serves a page through the Kubernetes API server's proxy, for an account that may not port-forward.
// A port-forward needs create on pods/portforward; shared clusters often grant only get on services/proxy. deck listens
// on the loopback addresses, on the port a forward of the entry would use, and sends each request to the API server's
// proxy for the Service (or for one pod, for a workload) with the account's own credentials, so the requests run as the
// person and appear in the API server's audit log. The listener is loopback only (internal/loopback binds it) and refuses
// any Host that is not this machine's own loopback name for its port. It implements forward.Forwarder, so the session
// keeps its lock, its stable port and its state the same way it does for a port-forward.
package proxy

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

// readHeaderTimeout is a safety net against a client that opens a connection and never sends its request.
const readHeaderTimeout = 10 * time.Second

// Client starts proxies.
type Client struct {
	// Kubernetes reads the pods a workload's page goes through.
	Kubernetes kube.Client
	// The kubeconfig connection of the pinned context: its transport carries the user's credentials to the API server.
	Config *rest.Config
}

var _ forward.Forwarder = (*Client)(nil)

// Start looks once at the port through the API server's proxy, and opens the loopback listener when the port answers
// HTTP. It fails at once when the local port is taken, when the account is refused, and when the port does not speak
// HTTP; anything that changes later (a pod replaced) is met on the next request.
func (c *Client) Start(ctx context.Context, spec forward.Spec) (forward.Handle, error) {
	if spec.LocalPort != 0 && !loopback.Available(spec.LocalPort) {
		return nil, portInUse(spec.LocalPort)
	}
	rt, err := transportFor(c.Config)
	if err != nil {
		return nil, fmt.Errorf("connecting for the service proxy: %w", err)
	}
	base, _, err := rest.DefaultServerURL(c.Config.Host, "", schema.GroupVersion{}, true)
	if err != nil {
		return nil, fmt.Errorf("reading the API server address: %w", err)
	}
	up, err := newUpstream(ctx, c.Kubernetes, spec)
	if err != nil {
		return nil, err
	}
	if err := c.lookAt(ctx, rt, base, up, spec); err != nil {
		return nil, err
	}
	return serve(rt, base, up, spec)
}

// transportFor is the kubeconfig's transport, held to HTTP/1.1: a WebSocket upgrade does not exist in HTTP/2, so a
// transport that negotiated h2 with a TLS API server would break the pages that use one. The copy leaves the user's
// kubeconfig as it is.
func transportFor(c *rest.Config) (http.RoundTripper, error) {
	cfg := rest.CopyConfig(c)
	cfg.NextProtos = []string{"http/1.1"}
	return rest.TransportFor(cfg)
}

// lookAt asks the proxy once whether the port answers HTTP.
func (c *Client) lookAt(ctx context.Context, rt http.RoundTripper, base *url.URL, up *upstream, spec forward.Spec) error {
	prefix, err := up.prefix(ctx)
	if err != nil {
		return err
	}
	return look(ctx, rt, base, prefix, spec.Namespace+"/"+spec.Target, string(spec.RemotePort))
}

func portInUse(port int) error {
	return fmt.Errorf("%w (%s)", forward.ErrPortInUse, loopback.Display(port))
}

// serve opens the loopback listeners and the server behind them.
func serve(rt http.RoundTripper, base *url.URL, up *upstream, spec forward.Spec) (forward.Handle, error) {
	listeners, err := loopback.ListenBoth(spec.LocalPort)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", forward.ErrPortInUse, err.Error())
	}
	got := listeners[0].Addr().(*net.TCPAddr).Port
	ctx, cancel := context.WithCancel(context.Background())
	h := &handle{up: up, port: got, cancel: cancel, updates: make(chan forward.Status, 1), done: make(chan struct{})}
	h.srv = &http.Server{
		Handler:           newServer(cmp.Or(spec.FrontPort, got), spec.Label, up, base, rt, h.enter),
		ReadHeaderTimeout: readHeaderTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	for _, l := range listeners {
		h.wg.Add(1)
		safego.Go(func() {
			defer h.wg.Done()
			if err := h.srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				h.setLost(err)
			}
		})
	}
	return h, nil
}

// handle is a running proxy.
type handle struct {
	up      *upstream
	port    int
	srv     *http.Server
	cancel  context.CancelFunc
	updates chan forward.Status
	done    chan struct{}
	stop    sync.Once

	// wg counts the serving goroutines and the requests in flight; Stop waits for all of them.
	wg     sync.WaitGroup
	mu     sync.Mutex
	closed bool
	lost   string
}

var _ forward.Handle = (*handle)(nil)

// enter registers a request in flight, or says the proxy has stopped.
func (h *handle) enter() (func(), bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, false
	}
	h.wg.Add(1)
	return h.wg.Done, true
}

// setLost records that a listener failed, so the state says so.
func (h *handle) setLost(err error) {
	h.mu.Lock()
	h.lost = "the proxy's listener stopped: " + err.Error()
	h.mu.Unlock()
	h.publish()
}

func (h *handle) Status() forward.Status {
	h.mu.Lock()
	closed, lost := h.closed, h.lost
	h.mu.Unlock()
	st := forward.Status{State: forward.Up, LocalPort: h.port, Pod: h.up.currentPod(), Via: entry.ViaProxy}
	switch {
	case closed:
		st.State = forward.Stopped
	case lost != "":
		st.State, st.Reason = forward.Lost, lost
	}
	return st
}

// publish delivers the state; a reader that is behind sees only the latest.
func (h *handle) publish() {
	st := h.Status()
	for {
		select {
		case h.updates <- st:
			return
		default:
			select {
			case <-h.updates:
			default:
			}
		}
	}
}

func (h *handle) Updates() <-chan forward.Status { return h.updates }

func (h *handle) Done() <-chan struct{} { return h.done }

// Stop closes the listeners and every connection, waits for the requests in flight to end, and returns. A request that
// holds a connection open (a WebSocket) ends because its context is cancelled here.
func (h *handle) Stop() {
	h.stop.Do(func() {
		h.mu.Lock()
		h.closed = true
		h.mu.Unlock()
		h.cancel()
		_ = h.srv.Close()
		h.wg.Wait()
		h.publish()
		close(h.done)
	})
	<-h.done
}
