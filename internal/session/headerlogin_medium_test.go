//go:build medium

package session

import (
	"context"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

func browserClient(t *testing.T) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	var d net.Dialer
	return &http.Client{Jar: jar, Transport: &http.Transport{DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		_, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		return d.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
	}}}
}

func TestMediumTheBrowserDeckOpenedIsLoggedInUntilTheForwardIsLost(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, r.Header.Get("Authorization"))
	}))
	defer app.Close()
	r, br, _ := headerRig(t)
	port := app.Listener.Addr().(*net.TCPAddr).Port
	r.fw.handle.status = forward.Status{State: forward.Up, LocalPort: port}
	<-r.fw.handle.updates
	r.fw.handle.updates <- r.fw.handle.status
	out, err := r.s.Open(context.Background(), headerEntry())
	if err != nil {
		t.Fatal(err)
	}
	client := browserClient(t)
	get := func(address string) (int, string) {
		resp, err := client.Get(address)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, _ := get(out.URL); code != http.StatusForbidden {
		t.Fatalf("before the one-time address: %d", code)
	}
	if code, body := get(br.address(t)); code != http.StatusOK || !strings.Contains(body, "url=/login") {
		t.Fatalf("%d %s", code, body)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte(fakeUser+":"+fakePassword()))
	if code, body := get(out.URL); code != http.StatusOK || body != want {
		t.Fatalf("%d %q", code, body)
	}
	r.fw.handle.status.State = forward.Lost
	if code, _ := get(out.URL); code != http.StatusBadGateway {
		t.Fatalf("a lost forward was still sent to: %d", code)
	}
}
