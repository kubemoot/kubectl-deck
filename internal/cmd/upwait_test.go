package cmd

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/pagecheck"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	grafana  = "Grafana"
	upVerb   = "up"
	ctxFlag  = "--context"
	shortTO  = "300ms"
	timedOut = " after 300ms"
)

// backend points the harness's forward at a server that answers, and uses the real look.
func backend(t *testing.T, h *harness, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	h.handle.status = forward.Status{State: forward.Up, LocalPort: port}
	<-h.handle.updates
	h.handle.updates <- h.handle.status
	h.app.appAnswers = pagecheck.Checker{}.Ready
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
}

func TestUpWaitsThroughA503UntilTheAppAnswers(t *testing.T) {
	h := newHarness(t, sample()...)
	var asked atomic.Int32
	var path atomic.Value
	backend(t, h, func(w http.ResponseWriter, r *http.Request) {
		path.Store(r.URL.RequestURI())
		if asked.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	if err := runUpUntil(t, h, upVerb, grafana, ctxFlag, "c", "--health-path", "/healthz?full=1"); err != nil {
		t.Fatal(err)
	}
	if asked.Load() != 3 || path.Load() != "/healthz?full=1" || !strings.Contains(h.out.String(), "\tup\n") ||
		!strings.Contains(h.errOut.String(), "Grafana: waiting for the app to answer: HTTP 503") {
		t.Fatalf("%d %v %q %q", asked.Load(), path.Load(), h.out.String(), h.errOut.String())
	}
}

// plainEntry is a forward that says nothing about HTTP beyond the port it is given: no path, from the settings file.
func plainEntry(port entry.PortRef) entry.Entry {
	return entry.Entry{Name: grafana, Kind: entry.KindForward, Namespace: teamNS, Target: "service/db", RemotePort: port}
}

func TestOnlyAForwardKnownToSpeakHTTPIsWaitedFor(t *testing.T) {
	appProtocol := "kubernetes.io/h2c"
	db := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: teamNS},
		Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{
			{Name: "postgres", Port: 5432},
			{Name: "http", Port: 8000},
			{Name: "grpc-web", Port: 9000, AppProtocol: &appProtocol},
			{Port: 7000},
		}},
	}
	for _, c := range []struct {
		port  entry.PortRef
		extra []string
		waits bool
	}{
		{port: "postgres"},
		{port: "5432"},
		{port: "7000"},
		{port: "1234"},
		{port: "http", waits: true},
		{port: "8000", waits: true},
		{port: "9000", waits: true},
		{port: "7000", extra: []string{"--health-path", "/healthz"}, waits: true},
	} {
		h := newHarness(t, plainEntry(c.port))
		client := fake.NewClientset(db)
		h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Pin.Client = client })
		var asked atomic.Int32
		h.app.appAnswers = func(context.Context, string) (int, error) {
			asked.Add(1)
			return 0, syscall.ECONNRESET
		}
		args := append([]string{upVerb, grafana, ctxFlag, "c", "--wait-timeout", shortTO}, c.extra...)
		err := runUpUntil(t, h, args...)
		if waited := asked.Load() > 0; waited != c.waits || errors.Is(err, errUpFailed) != c.waits {
			t.Errorf("port %s %v: asked %d, %v, %q", c.port, c.extra, asked.Load(), err, h.out.String())
		}
		if !c.waits && !strings.Contains(h.out.String(), "\tup\n") {
			t.Errorf("port %s is not reported up: %q", c.port, h.out.String())
		}
	}
}

func TestARedirectAndALoginWallCountAsAnswers(t *testing.T) {
	for _, code := range []int{http.StatusFound, http.StatusUnauthorized, http.StatusNotFound} {
		h := newHarness(t, sample()...)
		backend(t, h, status(code))
		if err := runUpUntil(t, h, upVerb, grafana, ctxFlag, "c"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(h.out.String(), "\tup\n") {
			t.Errorf("%d: %q", code, h.out.String())
		}
	}
}

func TestAnAppThatNeverAnswersFailsItsEntryAndTheCommandDoesNotRun(t *testing.T) {
	h := newHarness(t, sample()...)
	backend(t, h, status(http.StatusServiceUnavailable))
	t.Setenv(childEnv, "report")
	err := h.run(t, upVerb, grafana, ctxFlag, "c", "--wait-timeout", shortTO, "--", os.Args[0])
	if !errors.Is(err, errUpFailed) || exitStatus(err) != 1 {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(h.errOut.String(), "failed: HTTP 503"+timedOut) || h.out.String() != "" || !h.handle.isStopped() {
		t.Fatalf("%q %q", h.out.String(), h.errOut.String())
	}
}

func TestWithoutACommandUpEndsWhenNoAppAnswered(t *testing.T) {
	h := newHarness(t, sample()...)
	h.app.appAnswers = func(context.Context, string) (int, error) { return 0, syscall.ECONNREFUSED }
	err := h.run(t, upVerb, grafana, ctxFlag, "c", "--wait-timeout", shortTO)
	if !errors.Is(err, errUpFailed) {
		t.Fatalf("%v", err)
	}
	if want := "Grafana\t-\tfailed: connection refused" + timedOut + "\nready\n"; h.out.String() != want {
		t.Fatalf("%q", h.out.String())
	}
}

func TestAWaitTimeoutOfZeroAndAForwardOnFirstUseAskNothing(t *testing.T) {
	for _, flag := range []string{"--wait-timeout=0", "--on-first-use"} {
		h := newHarness(t, sample()...)
		h.app.appAnswers = func(context.Context, string) (int, error) {
			t.Error("the app was asked with " + flag)
			return 0, nil
		}
		if flag == "--on-first-use" {
			h.handle.status = forward.Status{State: forward.Waiting, LocalPort: 3000}
		}
		if err := runUpUntil(t, h, upVerb, grafana, ctxFlag, "c", flag); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEndingUpWhileItWaitsPrintsNothing(t *testing.T) {
	h := newHarness(t, sample()...)
	ctx, cancel := context.WithCancel(context.Background())
	h.app.appAnswers = func(context.Context, string) (int, error) {
		cancel()
		return http.StatusBadGateway, nil
	}
	if err := h.runCtx(ctx, t, upVerb, grafana, ctxFlag, "c"); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "" || !h.handle.isStopped() {
		t.Fatalf("%q", h.out.String())
	}
}

func TestBadWaitFlagsAreUsageErrors(t *testing.T) {
	for _, flag := range []string{"--health-path=x", "--health-path=//host/x", "--health-path=http://h/x", "--wait-timeout=-1s", "--wait-timeout=soon"} {
		h := newHarness(t, sample()...)
		if err := h.run(t, upVerb, grafana, ctxFlag, "c", flag); exitStatus(err) != exitUsage {
			t.Errorf("%s: %v", flag, err)
		}
	}
}

func TestWhatOneLookSawIsSaidInWords(t *testing.T) {
	for want, err := range map[string]error{
		"connection closed without an answer": &url.Error{Op: "Head", URL: "u", Err: io.EOF},
		"boom":                                &url.Error{Op: "Head", URL: "u", Err: errors.New("boom")},
		noAnswer:                              nil,
	} {
		if got := describeAnswer(0, err); got != want {
			t.Errorf("%v: %q", err, got)
		}
	}
	for d, want := range map[time.Duration]string{2 * time.Minute: "2m", time.Hour: "1h", 90 * time.Second: "1m30s", 10 * time.Second: "10s"} {
		if got := shortDuration(d); got != want {
			t.Errorf("%v: %q", d, got)
		}
	}
}
