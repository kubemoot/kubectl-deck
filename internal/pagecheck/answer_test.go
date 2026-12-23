package pagecheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnswerGivesTheStatusAndWhereARedirectPoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		http.Redirect(w, r, "/login", http.StatusFound)
	}))
	defer srv.Close()
	code, to := (Checker{}).Answer(context.Background(), srv.URL)
	if code != http.StatusFound || to == nil || to.Path != "/login" {
		t.Fatalf("%d %v", code, to)
	}
	if code, to := (Checker{}).Answer(context.Background(), "http://192.0.2.1/"); code != 0 || to != nil {
		t.Fatalf("only a loopback address is asked: %d %v", code, to)
	}
}
