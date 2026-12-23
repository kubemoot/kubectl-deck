package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/forward"
	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

// statusAnswer is an API server answer that is a Kubernetes Status, as the API server's own refusals are.
func statusAnswer(code int, message string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "message": message, "code": code})
	}
}

func startErr(t *testing.T, api *fakeAPI, spec forward.Spec) error {
	t.Helper()
	c := &Client{Config: &rest.Config{Host: api.srv.URL}}
	h, err := c.Start(context.Background(), spec)
	if h != nil {
		h.Stop()
	}
	return err
}

func TestAPortThatDoesNotSpeakHTTPIsRefusedInPlainWordsAndOpensNoListener(t *testing.T) {
	api := newFakeAPI(t, statusAnswer(http.StatusServiceUnavailable, "error trying to reach service: net/http: HTTP/1.x transport connection broken: malformed HTTP status code \"{\\\"server_id\\\":\\\"x\\\"}\""))
	port, err := loopback.FreePort()
	if err != nil {
		t.Fatal(err)
	}
	spec := svcSpec()
	spec.RemotePort = "5432"
	spec.LocalPort = port
	err = startErr(t, api, spec)
	var notHTTP *NotHTTPError
	if !errors.As(err, &notHTTP) {
		t.Fatalf("%v", err)
	}
	for _, want := range []string{"port 5432", "mon/svc/grafana", "only HTTP and HTTPS", "--via forward", "did not answer HTTP"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q is missing from %q", want, err)
		}
	}
	if loopback.Answering(context.Background(), port) || !loopback.Available(port) {
		t.Error("a refused port opened a listener")
	}
}

func TestWhatTheAPIServerSaidOfANonHTTPPortIsCutToOneShortLine(t *testing.T) {
	long := "error trying to reach service: " + strings.Repeat("x", 400) + "\nsecond line"
	err := startErr(t, newFakeAPI(t, statusAnswer(http.StatusBadGateway, long)), svcSpec())
	var notHTTP *NotHTTPError
	if !errors.As(err, &notHTTP) || len(notHTTP.Said) > maxSaid+3 || strings.Contains(notHTTP.Said, "second line") {
		t.Fatalf("%v", err)
	}
}

func TestAnAccountTheAPIServerRefusesTheProxyIsToldSo(t *testing.T) {
	said := `services "grafana" is forbidden: User "u" cannot get resource "services/proxy" in API group "" in the namespace "mon"`
	for _, code := range []int{http.StatusForbidden, http.StatusUnauthorized} {
		err := startErr(t, newFakeAPI(t, statusAnswer(code, said)), svcSpec())
		if !IsRefused(err) || !strings.Contains(err.Error(), "services/proxy") {
			t.Errorf("%d: %v", code, err)
		}
	}
	if IsRefused(errors.New("other")) || IsRefused(nil) {
		t.Error("only the refusal is a refusal")
	}
}

func TestAServiceWithNoReadyPodIsToldSo(t *testing.T) {
	err := startErr(t, newFakeAPI(t, statusAnswer(http.StatusServiceUnavailable, `no endpoints available for service "grafana"`)), svcSpec())
	var none *NoPodError
	if !errors.As(err, &none) || !strings.Contains(err.Error(), "no Ready pod") {
		t.Fatalf("%v", err)
	}
}

func TestTheApplicationsOwnErrorsAndPagesAreNotTheAPIServersRefusals(t *testing.T) {
	cases := map[string]http.HandlerFunc{
		"its own 403 page": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "no", http.StatusForbidden) },
		"its own 404":      func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) },
		"its own 503 page": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "busy", http.StatusServiceUnavailable) },
		"its own json 502": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(`{"error":"x"}`))
		},
		"a redirect to a login":   func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/login", http.StatusFound) },
		"a status of its own 4xx": statusAnswer(http.StatusConflict, "conflict"),
	}
	for name, handle := range cases {
		if err := startErr(t, newFakeAPI(t, handle), svcSpec()); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAnAPIServerThatDoesNotAnswerTheLookIsAnError(t *testing.T) {
	api := newFakeAPI(t, nil)
	api.srv.Close()
	if err := startErr(t, api, svcSpec()); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("%v", err)
	}
}

func TestShortKeepsOneLine(t *testing.T) {
	if got := short("a\r\nb"); got != "a" {
		t.Errorf("%q", got)
	}
	if got := short("plain"); got != "plain" {
		t.Errorf("%q", got)
	}
}
