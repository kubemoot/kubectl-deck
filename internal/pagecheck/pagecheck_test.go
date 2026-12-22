package pagecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

type recorder struct {
	heads, gets atomic.Int32
}

func serve(t *testing.T, r *recorder, head, get int) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method == http.MethodHead {
			r.heads.Add(1)
			w.WriteHeader(head)
			return
		}
		r.gets.Add(1)
		w.WriteHeader(get)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func TestA404IsReportedWithOneHeadRequest(t *testing.T) {
	var r recorder
	u := serve(t, &r, 404, 404)
	if got := (Checker{}).Note(context.Background(), u+"/missing"); got != NotFoundNote {
		t.Fatalf("got %q", got)
	}
	if r.heads.Load() != 1 || r.gets.Load() != 0 {
		t.Fatalf("heads %d gets %d: one HEAD and no retry", r.heads.Load(), r.gets.Load())
	}
}

func TestAPageThatAnswersIsLeftAlone(t *testing.T) {
	for _, code := range []int{200, 301, 302, 401, 403, 500} {
		var r recorder
		u := serve(t, &r, code, code)
		if got := (Checker{}).Note(context.Background(), u); got != "" {
			t.Errorf("%d: got %q", code, got)
		}
		if r.heads.Load() != 1 {
			t.Errorf("%d: %d requests", code, r.heads.Load())
		}
	}
}

func TestGetIsUsedOnlyWhenHeadIsRefused(t *testing.T) {
	for _, refused := range []int{405, 501} {
		var r recorder
		u := serve(t, &r, refused, 404)
		if got := (Checker{}).Note(context.Background(), u); got != NotFoundNote {
			t.Fatalf("%d: got %q", refused, got)
		}
		if r.heads.Load() != 1 || r.gets.Load() != 1 {
			t.Fatalf("%d: heads %d gets %d", refused, r.heads.Load(), r.gets.Load())
		}
	}
	var r recorder
	u := serve(t, &r, 405, 200)
	if got := (Checker{}).Note(context.Background(), u); got != "" {
		t.Fatalf("a GET that answers 200 is fine: %q", got)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	var hits atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		hits.Add(1)
		if q.URL.Path == "/" {
			http.Redirect(w, q, "/gone", http.StatusFound)
			return
		}
		w.WriteHeader(404)
	}))
	defer s.Close()
	if got := (Checker{}).Status(context.Background(), s.URL); got != http.StatusFound || hits.Load() != 1 {
		t.Fatalf("status %d after %d requests", got, hits.Load())
	}
}

func TestNothingListeningMeansNoNoteAndHttpsIsNotChecked(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	addr := s.URL
	s.Close()
	if got := (Checker{}).Status(context.Background(), addr); got != 0 {
		t.Fatalf("got %d", got)
	}
	var r recorder
	u := serve(t, &r, 404, 404)
	if got := (Checker{}).Status(context.Background(), "https"+u[len("http"):]); got != 0 || r.heads.Load() != 0 {
		t.Fatalf("an https address is not requested: %d %d", got, r.heads.Load())
	}
	if got := (Checker{}).Status(context.Background(), "http://bad host/"); got != 0 {
		t.Fatalf("got %d", got)
	}
}

func TestOnlyALoopbackHTTPAddressIsChecked(t *testing.T) {
	var r recorder
	loop := serve(t, &r, 200, 200) // http://127.0.0.1:port
	for _, bad := range []string{
		"https://localhost:1/", "http://example.com/", "http://localhost@" + loop[len("http://"):],
		"http://user:pw@127.0.0.1:1/", "ftp://localhost/", "://", "http://192.168.1.5/", "http://[::ffff:8.8.8.8]/", "",
	} {
		if got := (Checker{}).Status(context.Background(), bad); got != 0 {
			t.Errorf("%q answered %d, want it skipped", bad, got)
		}
	}
	for _, ok := range []string{loop, "http://localhost:1/", "http://[::1]:1/"} {
		if !loopbackHTTP(ok) {
			t.Errorf("%q is loopback http", ok)
		}
	}
	if r.heads.Load() != 0 {
		t.Fatal("no request left for a refused address")
	}
}

func TestARedirectOffLoopbackIsReturnedUnfollowed(t *testing.T) {
	var offHits atomic.Int32
	off := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { offHits.Add(1) }))
	t.Cleanup(off.Close)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, "http://example.invalid:9/elsewhere", http.StatusFound)
	}))
	t.Cleanup(s.Close)
	if got := (Checker{}).Status(context.Background(), s.URL); got != http.StatusFound {
		t.Fatalf("got %d, want the 302 itself", got)
	}
	if (Checker{}).Note(context.Background(), s.URL) != "" || offHits.Load() != 0 {
		t.Fatal("a redirect is not a 404 and is never followed")
	}
}

func TestReachSendsOneHeadOnlyAndNeverFollowsOrLogsIn(t *testing.T) {
	var r recorder
	if got := Reach(context.Background(), serve(t, &r, 200, 200)); got != 200 || r.heads.Load() != 1 || r.gets.Load() != 0 {
		t.Fatalf("%d heads=%d gets=%d", got, r.heads.Load(), r.gets.Load())
	}
	var r2 recorder
	if got := Reach(context.Background(), serve(t, &r2, 405, 503)); got != 405 || r2.heads.Load() != 1 || r2.gets.Load() != 0 {
		t.Fatalf("%d heads=%d gets=%d", got, r2.heads.Load(), r2.gets.Load())
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("Authorization") != "" || q.URL.User != nil {
			t.Error("no credential is sent")
		}
		http.Redirect(w, q, "http://example.invalid/", http.StatusFound)
	}))
	t.Cleanup(s.Close)
	if got := Reach(context.Background(), s.URL); got != http.StatusFound {
		t.Fatalf("a redirect is the answer: %d", got)
	}
}

func TestReachRefusesWhatIsNotAPlainHTTPAddress(t *testing.T) {
	for _, bad := range []string{"", "ftp://x.example/", "file:///etc/passwd", "http://u:p@x.example/", "https://", "x.example"} {
		if got := Reach(context.Background(), bad); got != 0 {
			t.Errorf("%q answered %d", bad, got)
		}
	}
	if got := Reach(context.Background(), "http://127.0.0.1:1/"); got != 0 {
		t.Fatalf("nothing listens: %d", got)
	}
}

func TestReachRefusesLiteralLinkLocalAndMetadataAddresses(t *testing.T) {
	for _, bad := range []string{
		"http://169.254.169.254/latest/meta-data", "http://169.254.0.1/", "https://169.254.255.255/",
		"http://[fe80::1]/", "http://[febf::1]/", "http://[fd00:ec2::254]/latest", "http://[::ffff:169.254.169.254]/",
	} {
		if webAddress(bad) || Reach(context.Background(), bad) != 0 {
			t.Errorf("%s was probed", bad)
		}
	}
	for _, ok := range []string{"http://127.0.0.1:80/", "https://10.0.0.5/", "http://example.org/", "http://[2001:db8::1]/", "http://169.253.1.1/"} {
		if !webAddress(ok) {
			t.Errorf("%s was refused", ok)
		}
	}
}

func TestAnAddressWithAUserNameIsNeitherProbedNorLoopback(t *testing.T) {
	for _, a := range []string{"http://user@127.0.0.1:1/", "https://u:p@localhost/", "http://localhost@evil.example/"} {
		if Loopback(a) || webAddress(a) {
			t.Errorf("%s is refused", a)
		}
		if Reach(context.Background(), a) != 0 {
			t.Errorf("%s sends no request", a)
		}
	}
}

func TestTheRetryClientKeepsTheProxyOfTheFirstOne(t *testing.T) {
	first, retry := newClient(ReachTimeout, false), newClient(ReachTimeout, true)
	a, b := first.Transport.(*http.Transport), retry.Transport.(*http.Transport)
	if a.Proxy == nil || b.Proxy == nil {
		t.Fatal("both clients use the environment's proxy settings")
	}
	if a.TLSClientConfig != nil && a.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("the first client verifies certificates")
	}
	if !b.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("the retry client classifies without verifying")
	}
	if first.CheckRedirect == nil || retry.CheckRedirect == nil {
		t.Fatal("neither follows a redirect")
	}
}
