package pagecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/linkstate"
)

// A server with a self-signed certificate (httptest's own) is the case the check must classify: it answers, and this
// machine does not trust it.
func TestASelfSignedServerAnswersButIsNotTrusted(t *testing.T) {
	var heads, others atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			heads.Add(1)
		} else {
			others.Add(1)
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("nothing is sent with the probe")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	if got := Reach(context.Background(), srv.URL); got != linkstate.Untrusted {
		t.Fatalf("got %d, want the untrusted state", got)
	}
	if others.Load() != 0 || heads.Load() != 1 {
		t.Fatalf("one HEAD reached the server and nothing else: %d heads, %d others", heads.Load(), others.Load())
	}
}

func TestAnUntrustedServerThatRefusesHeadStillAnswers(t *testing.T) {
	for _, code := range []int{http.StatusMethodNotAllowed, http.StatusNotImplemented, http.StatusNotFound} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
		if got := Reach(context.Background(), srv.URL); got != linkstate.Untrusted {
			t.Errorf("%d: got %d", code, got)
		}
		srv.Close()
	}
}

func TestACertificateProblemIsTheOnlyReasonForTheUnverifiedRetry(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	address := srv.URL
	srv.Close() // nothing listens: a refused connection is no answer, and no retry makes it one
	if got := Reach(context.Background(), address); got != 0 {
		t.Fatalf("got %d, want no answer", got)
	}
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	defer plain.Close()
	if got := Reach(context.Background(), plain.URL); got != http.StatusNoContent {
		t.Fatalf("a plain http answer keeps its status: %d", got)
	}
}
