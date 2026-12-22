package portcheck

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

const (
	step       = 42 * time.Millisecond
	took42     = "in 42 ms"
	contentTyp = "Content-Type"
	notPage    = "not a web page"
)

// steppingClock moves 42 ms at every reading, so each measured interval is 42 ms.
type steppingClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *steppingClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(step)
	return c.t
}

func inspector() Inspector { return Inspector{Now: (&steppingClock{t: time.Unix(1, 0)}).Now} }

// rawServer answers each connection with script, which owns the connection and closes it when it returns.
func rawServer(t *testing.T, script func(c net.Conn)) string {
	t.Helper()
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				script(c)
			}()
		}
	}()
	return "http://" + l.Addr().String() + "/"
}

func readRequest(c net.Conn) {
	buf := make([]byte, 1024)
	_ = c.SetReadDeadline(time.Now().Add(time.Second))
	_, _ = c.Read(buf)
}

func inspect(t *testing.T, address, declared string) Report {
	t.Helper()
	return inspector().Inspect(context.Background(), address, declared)
}

func webServer(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL + "/"
}

func TestInspectOpensAPageAndReportsTheResponseTime(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(contentTyp, "text/html; charset=utf-8")
	})
	r := inspect(t, addr, "")
	if !r.Open || r.Address != addr || r.Line != "HTTP 200 text/html "+took42 {
		t.Fatalf("%+v", r)
	}
}

func TestInspectOpensTextButSaysItIsNotAPage(t *testing.T) {
	for _, ct := range []string{"application/json", "text/plain", "text/css", "application/xml", "image/svg+xml", "application/vnd.api+json"} {
		addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, ct) })
		r := inspect(t, addr, "")
		if !r.Open || !strings.Contains(r.Line, "serves "+ct+", "+notPage) || !strings.Contains(r.Line, took42) {
			t.Errorf("%s: %+v", ct, r)
		}
	}
}

func TestInspectDoesNotOpenOtherContentTypes(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "application/octet-stream") })
	r := inspect(t, addr, "grpc")
	if r.Open || r.Address != addr || !strings.Contains(r.Line, "application/octet-stream") || !strings.Contains(r.Line, "(declared grpc)") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectReportsARedirectAndOpensTheOriginalAddress(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://login.example/start?token=secret", http.StatusFound)
	})
	r := inspect(t, addr, "")
	if !r.Open || r.Address != addr || !strings.Contains(r.Line, "HTTP 302 "+took42+", redirects to login.example/start") || strings.Contains(r.Line, "secret") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectSendsGetWhenHeadIsRefusedAndAsksForNothingElse(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	addr := webServer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		methods = append(methods, r.Method)
		mu.Unlock()
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("a credential was sent")
		}
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set(contentTyp, "text/html")
	})
	r := inspect(t, addr, "")
	if !r.Open || strings.Join(methods, ",") != "HEAD,GET" {
		t.Fatalf("%+v %v", r, methods)
	}
}

func TestInspectHintsAtTheNotFoundPath(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(contentTyp, "text/html")
		w.WriteHeader(http.StatusNotFound)
	})
	if r := inspect(t, addr, ""); !r.Open || !strings.Contains(r.Line, "HTTP 404 text/html "+took42+" (check the path)") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectFindsTLSAndOpensHTTPS(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "text/html") }))
	t.Cleanup(s.Close)
	r := inspect(t, strings.Replace(s.URL, "https://", "http://", 1)+"/x", "")
	if !r.Open || !strings.HasPrefix(r.Address, "https://127.0.0.1:") || !strings.HasSuffix(r.Address, "/x") || !strings.Contains(r.Line, "HTTP 200 text/html") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectSaysH2OnlyIsNotABrowserPage(t *testing.T) {
	settings := []byte{0, 0, 0, 4, 0, 0, 0, 0, 0}
	addr := rawServer(t, func(c net.Conn) {
		readRequest(c)
		_, _ = c.Write(settings)
	})
	r := inspect(t, addr, "grpc")
	if r.Open || r.Address != addr || !strings.Contains(r.Line, "speaks gRPC or HTTP/2, not a browser page") || !strings.Contains(r.Line, took42) || !strings.Contains(r.Line, "(declared grpc)") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectNamesAServerThatSpeaksFirst(t *testing.T) {
	cases := map[string]struct {
		greeting []byte
		want     string
	}{
		"ssh":      {[]byte("SSH-2.0-OpenSSH_9.6\r\n"), "speaks SSH: \"SSH-2.0-OpenSSH_9.6\""},
		"mysql":    {append([]byte{0x4a, 0, 0, 0, 0x0a}, []byte("8.0.36\x00junk")...), "speaks MySQL"},
		"smtp":     {[]byte("220 mail.example ESMTP Postfix\r\n"), "speaks SMTP"},
		"ftp":      {[]byte("220 FTP server ready\r\n"), "speaks FTP"},
		"unclear":  {[]byte("220 hello\r\n"), "likely speaks SMTP or FTP"},
		"unknown":  {[]byte("HELLO there\r\n"), "sent \"HELLO there\" before any request"},
		"declared": {[]byte("SSH-2.0-x\r\n"), "speaks mysql (declared)"},
	}
	for name, c := range cases {
		addr := rawServer(t, func(conn net.Conn) { _, _ = conn.Write(c.greeting); time.Sleep(50 * time.Millisecond) })
		declared := ""
		if name == "declared" {
			declared = "mysql"
		}
		r := inspect(t, addr, declared)
		if r.Open || r.Address != addr || !strings.Contains(r.Line, c.want) || !strings.Contains(r.Line, took42) || !strings.Contains(r.Line, notPage) {
			t.Errorf("%s: %+v", name, r)
		}
	}
}

func TestInspectSanitizesAndShortensAHostileGreeting(t *testing.T) {
	hostile := []byte("\x1b[2J\x1b]52;c;ZXZpbA==\x07evil " + strings.Repeat("A", 500) + "\r\nsecond line")
	addr := rawServer(t, func(c net.Conn) { _, _ = c.Write(hostile); time.Sleep(50 * time.Millisecond) })
	r := inspect(t, addr, "")
	if strings.ContainsAny(r.Line, "\x1b\x07\n") || len(r.Line) > 220 || strings.Contains(r.Line, "second line") {
		t.Fatalf("%q", r.Line)
	}
}

func TestInspectSaysWhenTheServerStaysSilent(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c); time.Sleep(InspectTimeout + time.Second) })
	start := time.Now()
	r := inspect(t, addr, "postgres")
	if r.Open || !strings.Contains(r.Line, "did not answer HTTP; it may be a protocol that waits for the client, such as PostgreSQL or Redis") || !strings.Contains(r.Line, "(declared postgres)") {
		t.Fatalf("%+v", r)
	}
	if time.Since(start) > InspectTimeout+500*time.Millisecond {
		t.Fatalf("the look is bounded: %v", time.Since(start))
	}
}

func TestInspectSaysWhenTheServerResets(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c) })
	r := inspect(t, addr, "")
	if r.Open || !strings.Contains(r.Line, "closed the connection on an HTTP request") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectNamesARedisReply(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c); _, _ = c.Write([]byte("-ERR unknown command 'HEAD'\r\n")) })
	if r := inspect(t, addr, ""); r.Open || !strings.Contains(r.Line, "speaks Redis, "+notPage) {
		t.Fatalf("%+v", r)
	}
}

func TestInspectSaysWhenNothingListens(t *testing.T) {
	l, err := loopback.Listen(0)
	if err != nil {
		t.Fatal(err)
	}
	addr := "http://" + l.Addr().String() + "/"
	_ = l.Close()
	if r := inspect(t, addr, ""); r.Open || !strings.Contains(r.Line, "could not connect") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectLeavesANonLoopbackAddressAlone(t *testing.T) {
	r := inspect(t, "https://example.com/", "")
	if !r.Open || r.Address != "https://example.com/" || r.Line != "" {
		t.Fatalf("%+v", r)
	}
}

func TestInspectRefusesToTrustTheCallerClockOrder(t *testing.T) {
	// The injected clock is the only source of the reported time: a real clock reports a real, small number.
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "text/html") })
	r := Inspector{}.Inspect(context.Background(), addr, "")
	if !r.Open || !strings.HasPrefix(r.Line, "HTTP 200 text/html in ") {
		t.Fatalf("%+v", r)
	}
}
