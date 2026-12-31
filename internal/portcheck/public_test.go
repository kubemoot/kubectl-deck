package portcheck

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	publicHost  = "app.example.com"
	publicHTTP  = "http://app.example.com/"
	publicHTTPS = "https://app.example.com/"
	htmlType    = "text/html; charset=utf-8"
)

// publicInspector sends whatever address the probe dials to the test server, and records what it was asked for.
func publicInspector(serverAddr string, dialed *[]string) Inspector {
	var mu sync.Mutex
	i := inspector()
	i.Dial = func(ctx context.Context, address string) (net.Conn, error) {
		mu.Lock()
		*dialed = append(*dialed, address)
		mu.Unlock()
		var d net.Dialer
		return d.DialContext(ctx, "tcp", serverAddr)
	}
	return i
}

func serverAddr(s *httptest.Server) string {
	return strings.TrimPrefix(strings.TrimPrefix(s.URL, "https://"), "http://")
}

func TestInspectPublicReadsAPageAndDialsTheHostsOwnPort(t *testing.T) {
	var seen http.Header
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Clone()
		w.Header().Set(contentTyp, htmlType)
	}))
	defer s.Close()
	var dialed []string
	got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTP)
	if !got.Page || got.Status != http.StatusOK || got.Cert != nil || !strings.Contains(got.Line, "HTTP 200 text/html") {
		t.Fatalf("got %+v", got)
	}
	if len(dialed) != 1 || dialed[0] != "app.example.com:80" {
		t.Errorf("dialed %v", dialed)
	}
	for _, h := range []string{"Authorization", "Cookie", "Proxy-Authorization"} {
		if seen.Get(h) != "" {
			t.Errorf("a %s header was sent", h)
		}
	}
	if seen.Get("User-Agent") != "kubectl-deck" {
		t.Errorf("user agent %q", seen.Get("User-Agent"))
	}
}

func TestInspectPublicFollowsNoRedirectAndGivesTheLocation(t *testing.T) {
	var requests atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "https://dex.example.com/dex/auth?client_id=grafana&state=secret", http.StatusFound)
	}))
	defer s.Close()
	var dialed []string
	got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTP)
	if got.Status != http.StatusFound || !got.Page || got.Location == nil || got.Location.Host != "dex.example.com" || got.Location.Path != "/dex/auth" {
		t.Fatalf("got %+v", got)
	}
	if requests.Load() != 1 {
		t.Errorf("%d requests", requests.Load())
	}
	if strings.Contains(got.Line, "secret") || strings.Contains(got.Line, "client_id") {
		t.Errorf("the query is not shown: %q", got.Line)
	}
}

func TestInspectPublicAsksAgainWithGetWhenTheServerRefusesHead(t *testing.T) {
	var methods []string
	var mu sync.Mutex
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.Method)
		mu.Unlock()
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set(contentTyp, htmlType)
	}))
	defer s.Close()
	var dialed []string
	got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTP)
	if !got.Page || strings.Join(methods, ",") != "HEAD,GET" {
		t.Fatalf("got %+v after %v", got, methods)
	}
}

func TestInspectPublicTakesA401PageAndRefusesJSON(t *testing.T) {
	for _, c := range []struct {
		status int
		ctype  string
		page   bool
	}{{http.StatusUnauthorized, htmlType, true}, {http.StatusForbidden, htmlType, true}, {http.StatusOK, "application/json", false}, {http.StatusInternalServerError, htmlType, false}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(contentTyp, c.ctype)
			w.WriteHeader(c.status)
		}))
		var dialed []string
		got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTP)
		s.Close()
		if got.Page != c.page || got.Status != c.status {
			t.Errorf("%d %s: got page=%v status=%d", c.status, c.ctype, got.Page, got.Status)
		}
	}
}

func TestInspectPublicReadsTheCertificateFactsFromTheHandshake(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, htmlType) }))
	defer s.Close()
	var dialed []string
	got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTPS)
	if !got.Page || got.Cert == nil || got.Cert.WrongHost || !got.Cert.Untrusted || !strings.Contains(got.Cert.Issuer, "Acme Co") {
		t.Fatalf("the test certificate names *.example.com and is signed by no root: %+v", got)
	}
	if len(dialed) != 1 || dialed[0] != "app.example.com:443" {
		t.Errorf("dialed %v", dialed)
	}
	wrong := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), "https://app.example.org/")
	if wrong.Cert == nil || !wrong.Cert.WrongHost {
		t.Errorf("the certificate does not name example.org: %+v", wrong.Cert)
	}
}

// selfSigned makes a certificate for the names that is valid between the times.
func selfSigned(t *testing.T, notBefore, notAfter time.Time, names ...string) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Issuer", Organization: []string{"Test Org"}}, DNSNames: names,
		NotBefore: notBefore, NotAfter: notAfter, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}
}

func TestInspectPublicSaysWhenTheCertificateEnds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for _, c := range []struct {
		name    string
		end     time.Duration
		trusted bool
	}{
		{"in six days", 6 * 24 * time.Hour, true}, {"already", -3 * 24 * time.Hour, true},
		{"already, from an unknown root", -3 * 24 * time.Hour, false},
	} {
		cert := selfSigned(t, now.Add(-90*24*time.Hour), now.Add(c.end), publicHost)
		got := inspectWithCert(t, cert, now, c.trusted)
		if got.Cert == nil || !got.Cert.NotAfter.Equal(now.Add(c.end).Truncate(time.Second)) || got.Cert.WrongHost || got.Cert.Issuer != "Test Issuer (Test Org)" {
			t.Errorf("%s: %+v", c.name, got.Cert)
			continue
		}
		if got.Cert.Untrusted == c.trusted {
			t.Errorf("%s: untrusted is %v, whether or not the certificate has expired", c.name, got.Cert.Untrusted)
		}
	}
}

// inspectWithCert serves a page with the certificate and inspects it at now; trusted puts the certificate in the roots.
func inspectWithCert(t *testing.T, cert tls.Certificate, now time.Time, trusted bool) Public {
	t.Helper()
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, htmlType) }))
	s.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	s.StartTLS()
	defer s.Close()
	var dialed []string
	i := publicInspector(serverAddr(s), &dialed)
	i.Now = func() time.Time { return now }
	i.Roots = x509.NewCertPool()
	if trusted {
		leaf, err := x509.ParseCertificate(cert.Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		i.Roots.AddCert(leaf)
	}
	return i.InspectPublic(context.Background(), publicHTTPS)
}

func TestInspectPublicRefusesAddressesThatAreNotPublic(t *testing.T) {
	for _, address := range []string{
		"", "ftp://app.example.com/", "http://localhost:8080/", "http://127.0.0.1/", "http://[::1]/", "http://169.254.169.254/latest",
		"http://[fd00:ec2::254]/", "http://0.0.0.0/", "http://user:pw@app.example.com/", "https://app.example.com/a b", "javascript:alert(1)",
	} {
		var dialed []string
		i := inspector()
		i.Dial = func(_ context.Context, a string) (net.Conn, error) {
			dialed = append(dialed, a)
			return nil, errors.New("no")
		}
		got := i.InspectPublic(context.Background(), address)
		if got.Line != notPublic || got.Page || len(dialed) != 0 {
			t.Errorf("%q: line %q dialed %v", address, got.Line, dialed)
		}
	}
}

func TestInspectPublicSaysWhenItCannotConnect(t *testing.T) {
	i := inspector()
	i.Dial = func(context.Context, string) (net.Conn, error) {
		return nil, errors.New("dial \x1b[31mfailed\x1b[0m: no such host")
	}
	got := i.InspectPublic(context.Background(), publicHTTP)
	if got.Page || !strings.HasPrefix(got.Line, connectFail) || strings.Contains(got.Line, "\x1b") {
		t.Fatalf("got %+v", got)
	}
}

func TestInspectPublicSaysWhenTheServerDoesNotSpeakHTTP(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c); _, _ = c.Write([]byte("SSH-2.0-test\r\n")) })
	var dialed []string
	got := publicInspector(hostOf(addr), &dialed).InspectPublic(context.Background(), publicHTTP)
	if got.Page || got.Status != 0 || !strings.Contains(got.Line, "not HTTP") {
		t.Fatalf("got %+v", got)
	}
}

func TestInspectPublicEndsWhenTheContextEnds(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c); time.Sleep(3 * time.Second) }) //nolint:forbidigo // a server that never answers, to show the look ends on its context
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	var dialed []string
	start := time.Now()
	got := publicInspector(hostOf(addr), &dialed).InspectPublic(ctx, publicHTTP)
	if got.Page || time.Since(start) > PublicTimeout {
		t.Fatalf("got %+v after %v", got, time.Since(start))
	}
}

func TestIsRedirect(t *testing.T) {
	for status, want := range map[int]bool{200: false, 299: false, 300: true, 302: true, 308: true, 399: true, 400: false, 0: false} {
		if IsRedirect(status) != want {
			t.Errorf("IsRedirect(%d) = %v", status, !want)
		}
	}
}

func TestDialAddressAndServerName(t *testing.T) {
	for _, c := range []struct{ address, dial, name string }{
		{"http://app.example.com/", "app.example.com:80", "app.example.com"},
		{"https://app.example.com/", "app.example.com:443", "app.example.com"},
		{"https://app.example.com:8443/x", "app.example.com:8443", "app.example.com"},
		{"https://[fd00::1]/", "[fd00::1]:443", "fd00::1"},
		{"https://127.0.0.1:9443/", "127.0.0.1:9443", "localhost"},
		{"http://localhost:8080/", "localhost:8080", "localhost"},
	} {
		u, err := url.Parse(c.address)
		if err != nil {
			t.Fatal(err)
		}
		if got := dialAddress(u); got != c.dial {
			t.Errorf("dialAddress(%q) = %q, want %q", c.address, got, c.dial)
		}
		if got := serverName(u); got != c.name {
			t.Errorf("serverName(%q) = %q, want %q", c.address, got, c.name)
		}
	}
}

func TestInspectPublicDropsALocationItCannotParse(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://[::1/bad")
		w.WriteHeader(http.StatusFound)
	}))
	defer s.Close()
	var dialed []string
	got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTP)
	if got.Status != http.StatusFound || got.Location != nil {
		t.Fatalf("a bad Location is dropped and the status stays: %+v", got)
	}
}

func TestInspectPublicTakesALoginChallengeAsAWorkingPage(t *testing.T) {
	for name, c := range map[string]struct {
		status    int
		challenge string
		ctype     string
		want      bool
	}{
		"401 with no type":        {http.StatusUnauthorized, "", "", true},
		"401 of an API":           {http.StatusUnauthorized, "Bearer", "application/json", true},
		"403 with a challenge":    {http.StatusForbidden, "Basic realm=x", "application/json", true},
		"403 with no challenge":   {http.StatusForbidden, "", "application/json", false},
		"200 with a header alone": {http.StatusOK, "Basic realm=x", "application/json", false},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if c.ctype != "" {
				w.Header().Set(contentTyp, c.ctype)
			}
			if c.challenge != "" {
				w.Header().Set("Www-Authenticate", c.challenge)
			}
			w.WriteHeader(c.status)
		}))
		var dialed []string
		got := publicInspector(serverAddr(s), &dialed).InspectPublic(context.Background(), publicHTTP)
		s.Close()
		if got.Page != c.want || got.Challenge != c.want {
			t.Errorf("%s: page=%v challenge=%v", name, got.Page, got.Challenge)
		}
	}
}
