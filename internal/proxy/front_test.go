package proxy

import (
	"net/http"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/loopback"
)

func TestAProxyBehindAnotherListenerAnswersForThatListenersPort(t *testing.T) {
	api := newFakeAPI(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	spec := svcSpec()
	spec.FrontPort = 4321
	h := startProxy(t, api, spec)
	for host, want := range map[string]int{
		loopback.URLHost(spec.FrontPort):       http.StatusOK,
		loopback.URLHost(h.Status().LocalPort): http.StatusForbidden,
	} {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+loopback.Addr(h.Status().LocalPort)+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("Host %s: %d, want %d", host, resp.StatusCode, want)
		}
	}
}
