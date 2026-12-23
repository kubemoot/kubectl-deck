package proxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const (
	testNS   = "mon"
	testPort = "http"
	// svcPrefix is where the API server's proxy for the Service of these tests lives.
	svcPrefix = "/api/v1/namespaces/mon/services/http:grafana:http/proxy"
)

// seen is one request the fake API server got.
type seen struct {
	Path   string
	Query  string
	Host   string
	Header http.Header
}

// fakeAPI stands in for the Kubernetes API server: it records each request and answers with the handler.
type fakeAPI struct {
	srv    *httptest.Server
	mu     sync.Mutex
	reqs   []seen
	handle http.HandlerFunc
}

func newFakeAPI(t *testing.T, handle http.HandlerFunc) *fakeAPI {
	t.Helper()
	f := &fakeAPI{handle: handle}
	if f.handle == nil {
		f.handle = func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "page") }
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, seen{Path: r.URL.Path, Query: r.URL.RawQuery, Host: r.Host, Header: r.Header.Clone()})
		f.mu.Unlock()
		f.handle(w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeAPI) reset() {
	f.mu.Lock()
	f.reqs = nil
	f.mu.Unlock()
}

func (f *fakeAPI) all() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seen(nil), f.reqs...)
}

// only is the one request the API server got since the last reset.
func (f *fakeAPI) only(t *testing.T) seen {
	t.Helper()
	got := f.all()
	if len(got) != 1 {
		t.Fatalf("the API server got %d requests, want 1: %+v", len(got), got)
	}
	return got[0]
}

func svcSpec() forward.Spec {
	return forward.Spec{Namespace: testNS, Target: "svc/grafana", RemotePort: testPort, Label: "grafana"}
}

// startProxy starts a proxy to the fake API server and stops it when the test ends. The first request, the look at the
// port, is forgotten.
func startProxy(t *testing.T, api *fakeAPI, spec forward.Spec, objs ...runtime.Object) forward.Handle {
	t.Helper()
	return startProxyWith(t, &rest.Config{Host: api.srv.URL}, api, spec, objs...)
}

// startProxyWith is startProxy for a kubeconfig of the test's own.
func startProxyWith(t *testing.T, cfg *rest.Config, api *fakeAPI, spec forward.Spec, objs ...runtime.Object) forward.Handle {
	t.Helper()
	c := &Client{Kubernetes: fake.NewSimpleClientset(objs...), Config: cfg}
	h, err := c.Start(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	api.reset()
	return h
}

// get sends one request to the proxy's loopback port with the Host header the test names.
func get(t *testing.T, h forward.Handle, host, path string, header http.Header) (*http.Response, string) {
	t.Helper()
	port := h.Status().LocalPort
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(port)+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	for k, v := range header {
		req.Header[k] = v
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

// hostOn is the Host header of a request to the proxy by the given name.
func hostOn(name string, h forward.Handle) string {
	return name + ":" + strconv.Itoa(h.Status().LocalPort)
}

// rawExchange writes the bytes to the proxy's port as they are, and returns the response head: for requests a client
// library would clean before sending.
func rawExchange(t *testing.T, h forward.Handle, request string) *http.Response {
	t.Helper()
	conn, err := net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(h.Status().LocalPort))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := io.WriteString(conn, strings.ReplaceAll(request, "{host}", hostOn("localhost", h))); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}
