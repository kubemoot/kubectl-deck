package cluster

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

func clientFor(t *testing.T, h http.HandlerFunc) kubernetes.Interface {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := kubernetes.NewForConfig(&rest.Config{Host: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAServerThatAnswersSlowlyWithARefusalIsAnUnauthorizedNotSilence(t *testing.T) {
	c := clientFor(t, func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","message":"Unauthorized","reason":"Unauthorized","code":401}`))
	})
	_, err := checkServer(context.Background(), c, 5*time.Second)
	if !apierrors.IsUnauthorized(err) {
		t.Fatalf("the answer is the refusal, read as it came: %v", err)
	}
	if kind, _ := kubeerr.Explain(err); kind != kubeerr.Credentials {
		t.Fatalf("the cause is the credentials: %v", kind)
	}
}

func TestAServerThatNeverAnswersIsTheDeadlineAndNothingElse(t *testing.T) {
	release := make(chan struct{})
	c := clientFor(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) }) // registered after the server's, so it runs first and the server can close
	_, err := checkServer(context.Background(), c, 150*time.Millisecond)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
	if kind, _ := kubeerr.Explain(err); kind != kubeerr.Unreachable {
		t.Fatalf("no answer at all counts as unreachable: %v", kind)
	}
}

func TestAnAnswerThatIsNotARefusalKeepsItsOwnError(t *testing.T) {
	c := clientFor(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "boom", http.StatusInternalServerError) })
	v, err := checkServer(context.Background(), c, 5*time.Second)
	if v != "" || err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%q %v", v, err)
	}
}
