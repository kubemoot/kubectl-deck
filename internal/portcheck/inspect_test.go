package portcheck

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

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

// hostOf is host:port of a test server's address: what a report gives for a port that does not speak HTTP.
func hostOf(addr string) string { return strings.TrimSuffix(strings.TrimPrefix(addr, "http://"), "/") }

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
		if !r.Open || !strings.Contains(r.Line, ct+" in 42 ms: "+notPage) || !strings.Contains(r.Line, took42) {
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
	if r := inspect(t, addr, ""); !r.Open || r.Line != "HTTP 404 at / "+took42+": the page may be at another path (--path); opening it anyway" {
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
	if r.Open || r.Address != hostOf(addr) || !strings.Contains(r.Line, "speaks gRPC or HTTP/2, not a browser page") || !strings.Contains(r.Line, took42) || !strings.Contains(r.Line, "(declared grpc)") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectNamesAServerThatSpeaksFirst(t *testing.T) {
	cases := map[string]struct {
		greeting []byte
		want     string
	}{
		"ssh":      {[]byte("SSH-2.0-OpenSSH_9.6\r\n"), "speaks SSH: \"SSH-2.0-OpenSSH_9.6\""},
		"mysql":    {append([]byte{0x4a, 0, 0, 0, 0x0a}, []byte("8.0.36\x00junk")...), "speaks MySQL (in"},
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
		if r.Open || r.Address != hostOf(addr) || !strings.Contains(r.Line, c.want) || !strings.Contains(r.Line, took42) || !strings.Contains(r.Line, notPage) {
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

func TestInspectWithTheRealClockReportsARealTime(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "text/html") })
	r := Inspector{}.Inspect(context.Background(), addr, "")
	if !r.Open || !strings.HasPrefix(r.Line, "HTTP 200 text/html in ") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectNamesAGRPCServerThatSendsSettingsFirst(t *testing.T) {
	frame := append([]byte{0, 0, 0x12, 0x04, 0, 0, 0, 0, 0}, make([]byte, 18)...)
	addr := rawServer(t, func(c net.Conn) { _, _ = c.Write(frame); time.Sleep(50 * time.Millisecond) })
	r := inspect(t, addr, "")
	if r.Open || r.Address != hostOf(addr) || !strings.HasPrefix(r.Line, "speaks gRPC or HTTP/2, not a browser page (first bytes in 42 ms)") || strings.Contains(r.Line, "sent") {
		t.Fatalf("%+v", r)
	}
}

func TestInspectNeverShowsABinaryGreeting(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { _, _ = c.Write([]byte{'@', 0, 1, 2, 3, 0xff}); time.Sleep(50 * time.Millisecond) })
	r := inspect(t, addr, "")
	if r.Open || !strings.Contains(r.Line, "sent 6 bytes of binary data first") || strings.ContainsAny(r.Line, "@\x00") {
		t.Fatalf("%q", r.Line)
	}
}

func TestInspectNotFoundOnANonPageIsOneClause(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(contentTyp, "text/plain")
		w.WriteHeader(http.StatusNotFound)
	})
	want := "HTTP 404 at / in 42 ms: the page may be at another path (--path); opening it anyway"
	if r := inspect(t, addr, ""); !r.Open || r.Page || r.Line != want {
		t.Fatalf("%+v", r)
	}
}

func TestInspectCountsALoginProtectedHTMLAnswerAsAPage(t *testing.T) {
	for code, page := range map[int]bool{http.StatusOK: true, http.StatusUnauthorized: true, http.StatusForbidden: true, http.StatusNotFound: false, http.StatusInternalServerError: false} {
		addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set(contentTyp, "text/html")
			w.WriteHeader(code)
		})
		if r := inspect(t, addr, ""); r.Page != page {
			t.Errorf("%d: %+v", code, r)
		}
	}
}

func TestInspectClaimsNoProtocolFromAPortNameThatIsNone(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c) })
	want := "closed the connection on an HTTP request; the port is named tempo-zipkin, and it likely speaks another protocol"
	if r := inspect(t, addr, Named("tempo-zipkin")); r.Line != want {
		t.Fatalf("%q", r.Line)
	}
	if got := declaredNote(Named("peer-service")); got != " (the port is named peer-service)" {
		t.Fatal(got)
	}
	if got := nameLine("Redis", Named("x"), true); got != "speaks Redis" {
		t.Fatal(got)
	}
}

func TestInspectSaysWhatTheDeclaredNameSuggestsWhenTheServerCloses(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) { readRequest(c) })
	r := inspect(t, addr, "postgresql")
	want := "closed the connection on an HTTP request; it is declared postgresql, so it likely speaks PostgreSQL"
	if r.Open || r.Line != want {
		t.Fatalf("%q", r.Line)
	}
	if r := inspect(t, addr, ""); !strings.HasSuffix(r.Line, "it likely speaks another protocol") {
		t.Fatalf("%q", r.Line)
	}
}

func TestInspectAnHTTPSAddressOnAPlainServerGivesAnHTTPAddress(t *testing.T) {
	addr := webServer(t, func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "text/html") })
	r := inspect(t, strings.Replace(addr, "http://", "https://", 1), "")
	if !r.Open || r.Address != addr {
		t.Fatalf("the scheme in the address is a guess; the port decides: %+v", r)
	}
}

func TestInspectAnHTTPSAddressOnATLSServerStaysHTTPS(t *testing.T) {
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Set(contentTyp, "text/html") }))
	t.Cleanup(s.Close)
	if r := inspect(t, s.URL+"/", ""); !r.Open || r.Address != s.URL+"/" {
		t.Fatalf("%+v", r)
	}
}

// countingConn counts the bytes the inspector reads.
type countingConn struct {
	net.Conn
	read *atomic.Int64
}

func (c countingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.read.Add(int64(n))
	return n, err
}

func countingInspector(read *atomic.Int64) Inspector {
	return Inspector{Dial: func(ctx context.Context, address string) (net.Conn, error) {
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", address)
		return countingConn{Conn: c, read: read}, err
	}}
}

func TestInspectReadsAtMostTheCapFromAServerThatNeverStopsSendingHeaders(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) {
		readRequest(c)
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n"))
		line := []byte("X-Filler: " + strings.Repeat("a", 900) + "\r\n")
		for {
			if _, err := c.Write(line); err != nil {
				return
			}
		}
	})
	var read atomic.Int64
	start := time.Now()
	r := countingInspector(&read).Inspect(context.Background(), addr, "")
	if r.Open && strings.Contains(r.Line, "text/html") {
		t.Fatalf("%+v", r)
	}
	if got := read.Load(); got > maxRead+maxGreeting {
		t.Fatalf("read %d bytes, the cap is %d", got, maxRead)
	}
	if time.Since(start) > InspectTimeout+500*time.Millisecond {
		t.Fatalf("the look is bounded: %v", time.Since(start))
	}
}

func TestInspectDoesNotReadTheBodyOfAnEndlessResponse(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) {
		readRequest(c)
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n"))
		chunk := []byte(strings.Repeat("x", 4096))
		for {
			if _, err := c.Write(chunk); err != nil {
				return
			}
		}
	})
	var read atomic.Int64
	r := countingInspector(&read).Inspect(context.Background(), addr, "")
	if !r.Open || !strings.HasPrefix(r.Line, "HTTP 200 text/html") {
		t.Fatalf("%+v", r)
	}
	if got := read.Load(); got > maxRead+maxGreeting {
		t.Fatalf("read %d bytes of a body that is never needed", got)
	}
}

func TestInspectEndsWithinTheBoundWhenAServerDripsOneByteAtATime(t *testing.T) {
	addr := rawServer(t, func(c net.Conn) {
		readRequest(c)
		for _, b := range []byte("HTTP/1.1 200 OK\r\nX-Slow: " + strings.Repeat("z", 400)) {
			if _, err := c.Write([]byte{b}); err != nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	start := time.Now()
	r := inspect(t, addr, "")
	if r.Open && strings.Contains(r.Line, "text/html") {
		t.Fatalf("%+v", r)
	}
	if took := time.Since(start); took > InspectTimeout+500*time.Millisecond {
		t.Fatalf("the look is bounded, and took %v", took)
	}
}

// pipeDial answers each connection with the given bytes: spoken first, or after the request has been read.
func pipeDial(data []byte, first bool) func(context.Context, string) (net.Conn, error) {
	return func(context.Context, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer func() { _ = server.Close() }()
			if !first {
				_ = server.SetReadDeadline(time.Now().Add(time.Second))
				_, _ = server.Read(make([]byte, 1024))
			}
			_ = server.SetWriteDeadline(time.Now().Add(time.Second))
			_, _ = server.Write(data)
		}()
		return client, nil
	}
}

// FuzzInspectWhatAServerSendsNeverBreaksTheReport drives the whole inspection against a server that sends arbitrary bytes,
// first or after the request, and holds that the report is one short clean line and a usable address.
func FuzzInspectWhatAServerSendsNeverBreaksTheReport(f *testing.F) {
	seeds := []string{
		"HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n", "HTTP/1.1 302 Found\r\nLocation: https://a.example/\x1b[2Jx\r\n\r\n",
		"HTTP/1.1 400 Bad Request\r\n\r\n", "HTTP/1.1 405 No\r\n\r\n", "SSH-2.0-OpenSSH\r\n", "\x00\x00\x12\x04\x00\x00\x00\x00\x00",
		"\x15\x03\x01\x00\x02\x02\x46", "-ERR\r\n", "\x1b]52;c;x\x07", "HTTP/1.1 200 OK\r\nContent-Type: \x1b\r\n\r\n", "",
	}
	for _, s := range seeds {
		f.Add([]byte(s), true)
		f.Add([]byte(s), false)
	}
	f.Fuzz(func(t *testing.T, data []byte, first bool) {
		in := Inspector{Dial: pipeDial(data, first), GreetWait: 5 * time.Millisecond}
		r := in.Inspect(context.Background(), "http://127.0.0.1:9/p", "grpc")
		if strings.ContainsAny(r.Line, "\x1b\x07\r\n\x00") || len(r.Line) > 600 || !utf8.ValidString(r.Line) {
			t.Fatalf("%q gave the line %q", data, r.Line)
		}
		if r.Address == "" || strings.ContainsAny(r.Address, "\x1b \r\n") {
			t.Fatalf("%q gave the address %q", data, r.Address)
		}
	})
}
