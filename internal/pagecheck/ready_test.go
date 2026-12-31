package pagecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestReadyReturnsTheStatusOverHTTPAndHTTPS(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	for _, server := range []*httptest.Server{httptest.NewServer(handler), httptest.NewTLSServer(handler)} {
		defer server.Close()
		code, err := Checker{}.Ready(context.Background(), server.URL)
		if err != nil || code != http.StatusUnauthorized {
			t.Errorf("%s: %d %v", server.URL, code, err)
		}
	}
}

func TestReadySaysWhyNothingAnsweredAndAsksOnlyLoopback(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	address := server.URL
	server.Close()
	for _, a := range []string{address, "http://example.org/", "not a url"} {
		if code, err := (Checker{}).Ready(context.Background(), a); code != 0 || err == nil {
			t.Errorf("%q: %d %v", a, code, err)
		}
	}
}
