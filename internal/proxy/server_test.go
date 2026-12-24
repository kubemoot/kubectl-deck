package proxy

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func TestAServicePageIsServedThroughTheServiceProxyOfTheAPIServer(t *testing.T) {
	api := newFakeAPI(t, nil)
	h := startProxy(t, api, svcSpec())
	st := h.Status()
	if st.State != forward.Up || st.LocalPort == 0 || st.Via != entry.ViaProxy {
		t.Fatalf("%+v", st)
	}
	resp, body := get(t, h, hostOn("grafana.localhost", h), "/d/abc?orgId=1&x=a%20b", nil)
	if resp.StatusCode != http.StatusOK || body != "page" {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	got := api.only(t)
	if got.Path != svcPrefix+"/d/abc" || got.Query != "orgId=1&x=a%20b" {
		t.Fatalf("the API server was asked for %s?%s", got.Path, got.Query)
	}
}

func TestTheTLSPortsOfAServiceAskTheAPIServerToSpeakHTTPS(t *testing.T) {
	api := newFakeAPI(t, nil)
	spec := svcSpec()
	spec.RemotePort = "443"
	h := startProxy(t, api, spec)
	get(t, h, hostOn("localhost", h), "/", nil)
	if got := api.only(t); got.Path != "/api/v1/namespaces/mon/services/https:grafana:443/proxy/" {
		t.Fatalf("path %s", got.Path)
	}
}

func TestAPathThatAlreadyCarriesThePrefixIsNotPrefixedTwice(t *testing.T) {
	// The API server writes the root-absolute links of an HTML page with its prefix; the browser asks for them as written.
	api := newFakeAPI(t, nil)
	h := startProxy(t, api, svcSpec())
	get(t, h, hostOn("localhost", h), svcPrefix+"/static/app.js", nil)
	get(t, h, hostOn("localhost", h), svcPrefix+"x/other", nil)
	got := api.all()
	if len(got) != 2 || got[0].Path != svcPrefix+"/static/app.js" {
		t.Fatalf("a prefixed path is asked for as it is: %+v", got)
	}
	if got[1].Path != svcPrefix+svcPrefix+"x/other" {
		t.Fatalf("a path that only starts with the same letters is another path: %s", got[1].Path)
	}
}

func TestOnlyTheMachinesOwnLoopbackNamesOnThePortAreServed(t *testing.T) {
	api := newFakeAPI(t, nil)
	spec := svcSpec()
	spec.Label = "grafana"
	h := startProxy(t, api, spec)
	port := strconv.Itoa(h.Status().LocalPort)
	other := strconv.Itoa(h.Status().LocalPort + 1)
	refused := []string{"other.localhost:" + port, "Grafana-2.localhost:" + port, "x.localhost:" + port, "grafana.localhost:" + other,
		"evil.example:" + port, "evil.localhost.attacker.com:" + port, "localhost.attacker.com:" + port,
		"localhost:" + other, "localhost", "x.localhost", "127.0.0.2:" + port,
		"a.b.localhost:" + port, "grafana.localhost.evil.example:" + port, "evil-grafana.localhost:" + port,
		"[::ffff:127.0.0.1]:" + port, "0.0.0.0:" + port,
	}
	for _, host := range refused {
		if resp, _ := get(t, h, host, "/", nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("Host %q: status %d, want 403", host, resp.StatusCode)
		}
	}
	if n := len(api.all()); n != 0 {
		t.Fatalf("a refused request reached the API server: %d", n)
	}
	for _, host := range []string{"localhost:" + port, "127.0.0.1:" + port, "[::1]:" + port, "grafana.localhost:" + port, "GRAFANA.localhost:" + port} {
		if resp, _ := get(t, h, host, "/", nil); resp.StatusCode != http.StatusOK {
			t.Errorf("Host %q: status %d, want 200", host, resp.StatusCode)
		}
	}
}

func TestTheProxyAnswersOnBothLoopbackAddresses(t *testing.T) {
	probe, err := net.Listen("tcp6", net.JoinHostPort(loopback.HostV6, "0")) //nolint:forbidigo // asks whether this machine has ::1 at all
	if err != nil {
		t.Skip("this machine has no ::1")
	}
	_ = probe.Close()
	h := startProxy(t, newFakeAPI(t, nil), svcSpec())
	port := strconv.Itoa(h.Status().LocalPort)
	var d net.Dialer
	for network, addr := range map[string]string{"tcp4": net.JoinHostPort(loopback.HostV4, port), "tcp6": net.JoinHostPort(loopback.HostV6, port)} {
		c, err := d.DialContext(context.Background(), network, addr)
		if err != nil {
			t.Errorf("%s: %v", addr, err)
			continue
		}
		_ = c.Close()
	}
}

func TestTheBrowsersCredentialsNeverReachTheAPIServer(t *testing.T) {
	token := "tok" + strconv.Itoa(len(t.Name()))
	api := newFakeAPI(t, nil)
	c := &Client{Kubernetes: nil, Config: &rest.Config{Host: api.srv.URL, BearerToken: token}}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	api.reset()
	header := http.Header{
		"Authorization": {"Bearer from-the-browser"}, "Proxy-Authorization": {"Basic x"}, "Impersonate-User": {"system:admin"},
		"Impersonate-Group": {"system:masters"}, "X-Remote-User": {"admin"}, "Cookie": {"sid=1"}, "Accept-Language": {"en"},
	}
	get(t, h, hostOn("localhost", h), "/", header)
	got := api.only(t).Header
	if got.Get("Authorization") != "Bearer "+token {
		t.Errorf("the request runs as the account of the kubeconfig: %q", got.Get("Authorization"))
	}
	for _, name := range []string{"Proxy-Authorization", "Impersonate-User", "Impersonate-Group", "X-Remote-User"} {
		if v := got.Get(name); v != "" {
			t.Errorf("%s reached the API server: %q", name, v)
		}
	}
	if got.Get("Cookie") != "sid=1" || got.Get("Accept-Language") != "en" {
		t.Errorf("the application's own headers are kept: %v", got)
	}
}

func TestAPathThatClimbsOutOfTheProxiedObjectIsRefused(t *testing.T) {
	api := newFakeAPI(t, nil)
	h := startProxy(t, api, svcSpec())
	for _, path := range []string{"/../../../../secrets", "/a/../b", "/%2e%2e/secrets", "/a/%2E%2e/b", "/.%2e/x"} {
		resp := rawExchange(t, h, "GET "+path+" HTTP/1.1\r\nHost: {host}\r\nConnection: close\r\n\r\n")
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", path, resp.StatusCode)
		}
	}
	if n := len(api.all()); n != 0 {
		t.Fatalf("a refused path reached the API server: %d", n)
	}
	if resp, _ := get(t, h, hostOn("localhost", h), "/a..b/c.d/.hidden", nil); resp.StatusCode != http.StatusOK {
		t.Errorf("a name with dots is not a dot segment: %d", resp.StatusCode)
	}
}

func TestLocationAndCookiePathsComeBackWithoutTheAPIPrefix(t *testing.T) {
	var api *fakeAPI
	api = newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/abs"):
			w.Header().Set("Location", api.srv.URL+svcPrefix+"/login?next=1")
		case strings.HasSuffix(r.URL.Path, "/rel"):
			w.Header().Set("Location", svcPrefix+"/")
		case strings.HasSuffix(r.URL.Path, "/foreign"):
			w.Header().Set("Location", "https://elsewhere.example"+svcPrefix+"/x")
		default:
			w.Header().Add("Set-Cookie", "sid=abc; Path="+svcPrefix+"/app; HttpOnly; SameSite=Lax")
			w.Header().Add("Set-Cookie", "theme=dark; Path=/")
			w.Header().Add("Set-Cookie", "other=1")
		}
		w.WriteHeader(http.StatusFound)
	})
	h := startProxy(t, api, svcSpec())
	host := hostOn("localhost", h)
	for path, want := range map[string]string{
		"/abs": "/login?next=1", "/rel": "/", "/foreign": "https://elsewhere.example" + svcPrefix + "/x",
	} {
		resp, _ := get(t, h, host, path, nil)
		if got := resp.Header.Get("Location"); got != want {
			t.Errorf("%s: Location %q, want %q", path, got, want)
		}
	}
	resp, _ := get(t, h, host, "/cookies", nil)
	want := []string{"sid=abc; Path=/app; HttpOnly; SameSite=Lax", "theme=dark; Path=/", "other=1"}
	if got := resp.Header.Values("Set-Cookie"); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("cookies %q, want %q", got, want)
	}
}

func TestAClusterBehindAGatewayKeepsItsBasePathInFrontOfTheProxyPath(t *testing.T) {
	api := newFakeAPI(t, nil)
	c := &Client{Config: &rest.Config{Host: api.srv.URL + "/k8s/clusters/c1/"}}
	h, err := c.Start(context.Background(), svcSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	api.reset()
	get(t, h, hostOn("localhost", h), "/x", nil)
	if got := api.only(t); got.Path != "/k8s/clusters/c1"+svcPrefix+"/x" {
		t.Fatalf("path %s", got.Path)
	}
}

func TestAnAPIServerThatCannotBeReachedGivesABadGatewayAndNoDetail(t *testing.T) {
	api := newFakeAPI(t, nil)
	h := startProxy(t, api, svcSpec())
	api.srv.CloseClientConnections()
	api.srv.Close()
	resp, body := get(t, h, hostOn("localhost", h), "/", nil)
	if resp.StatusCode != http.StatusBadGateway || strings.Contains(body, api.srv.URL) {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
}

func TestAPanicInAHandlerIsAPlainErrorWithoutItsValue(t *testing.T) {
	rec := httptest.NewRecorder()
	func() {
		defer guardPanic(rec)
		panic("value that could carry a credential")
	}()
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "credential") {
		t.Fatalf("%d %q", rec.Code, rec.Body.String())
	}
}

func TestAnAbortedResponseStaysAnAbort(t *testing.T) {
	defer func() {
		if recover() != http.ErrAbortHandler { //nolint:errorlint // the sentinel the net/http package panics with
			t.Error("the abort sentinel passes through the guard")
		}
	}()
	func() {
		defer guardPanic(httptest.NewRecorder())
		panic(http.ErrAbortHandler)
	}()
}

func TestStripCredentialsRemovesEveryIdentityHeader(t *testing.T) {
	h := http.Header{}
	for _, k := range []string{"Authorization", "Proxy-Authorization", "Impersonate-User", "impersonate-extra-scopes", "X-Remote-Group", "X-Remote-Extra-Y", "Cookie", "Accept"} {
		h.Set(k, "v")
	}
	stripCredentials(h)
	if len(h) != 2 || h.Get("Cookie") == "" || h.Get("Accept") == "" {
		t.Fatalf("%v", h)
	}
}

func TestTheGrafanaLoginRedirectStaysOnTheHostTheBrowserUsedAndCookiesStayHostOnly(t *testing.T) {
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		// the application names the loopback host it was told, with the port it saw
		w.Header().Set("Location", "http://localhost:"+strings.Split(r.Header.Get("X-Test-Port"), ",")[0]+"/login")
		w.Header().Add("Set-Cookie", "grafana_session=abc; Domain=localhost; Path="+svcPrefix+"/; HttpOnly")
		w.WriteHeader(http.StatusFound)
	})
	spec := svcSpec()
	spec.Label = "svc-grafana"
	h := startProxy(t, api, spec)
	port := strconv.Itoa(h.Status().LocalPort)
	host := "svc-grafana.localhost:" + port
	resp, _ := get(t, h, host, "/", http.Header{"X-Test-Port": {port}})
	if got := resp.Header.Get("Location"); got != "http://"+host+"/login" {
		t.Fatalf("Location %q", got)
	}
	if got := resp.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "grafana_session=abc; Path=/; HttpOnly" {
		t.Fatalf("cookies %q", got)
	}
}
