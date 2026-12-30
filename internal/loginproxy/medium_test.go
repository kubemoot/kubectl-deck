//go:build medium

package loginproxy

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// browser is a client that keeps cookies, resolves *.localhost to loopback as a browser does, and does not follow
// redirects.
func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	var d net.Dialer
	tr.DialContext = dialLoopback(&d)
	return &http.Client{Jar: jar, Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func fetch(t *testing.T, c *http.Client, address string) (int, string, http.Header) {
	t.Helper()
	resp, err := c.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body), resp.Header
}

func TestMediumAHeaderLoginEndToEnd(t *testing.T) {
	for name, start := range map[string]func(http.Handler) *httptest.Server{"http": httptest.NewServer, "https": httptest.NewTLSServer} {
		t.Run(name, func(t *testing.T) {
			app := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/away" {
					http.Redirect(w, r, "https://elsewhere.example/", http.StatusFound)
					return
				}
				_, _ = io.WriteString(w, "auth="+r.Header.Get("Authorization")+" cookie="+r.Header.Get("Cookie"))
			}))
			defer app.Close()
			u, err := url.Parse(app.URL)
			if err != nil {
				t.Fatal(err)
			}
			port, err := strconv.Atoi(u.Port())
			if err != nil {
				t.Fatal(err)
			}
			p, err := Start(Options{Label: label, Port: port, Scheme: u.Scheme, Ready: func() bool { return true }}, fakeLogin{secretValue()})
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			checkSession(t, p)
		})
	}
}

func checkSession(t *testing.T, p *Proxy) {
	t.Helper()
	b := browser(t)
	if code, _, _ := fetch(t, b, p.URL("/")); code != http.StatusForbidden {
		t.Fatalf("before the session: %d", code)
	}
	tok, err := p.Mint("/page")
	if err != nil {
		t.Fatal(err)
	}
	if code, body, _ := fetch(t, b, tok.Address); code != http.StatusOK || !strings.Contains(body, "url=/page") {
		t.Fatalf("redeem: %d %s", code, body)
	}
	if code, body, _ := fetch(t, b, p.URL("/page")); code != http.StatusOK || body != "auth="+secretValue()+" cookie=" {
		t.Fatalf("page: %d %q", code, body)
	}
	checkUpgrades(t, b, p)
	if code, _, h := fetch(t, b, p.URL("/away")); code != http.StatusFound || h.Get("Location") != "https://elsewhere.example/" {
		t.Fatalf("redirect: %d %v", code, h)
	}
}

func checkUpgrades(t *testing.T, b *http.Client, p *Proxy) {
	t.Helper()
	if code := upgrade(t, b, p.URL("/page"), "http://"+label+".localhost:1"); code != http.StatusForbidden {
		t.Fatalf("a WebSocket from another origin: %d", code)
	}
	if code := upgrade(t, b, p.URL("/page"), p.URL("")); code == http.StatusForbidden {
		t.Fatalf("a WebSocket from the dashboard: %d", code)
	}
}

// upgrade asks for a WebSocket as the page at origin does, and returns the status.
func upgrade(t *testing.T, c *http.Client, address, origin string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "websocket")
	req.Header.Set("Origin", origin)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// dialLoopback sends every name to 127.0.0.1 on the port asked for.
func dialLoopback(d *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		return d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}
}
