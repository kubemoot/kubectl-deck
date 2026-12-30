package kube

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
)

// The full client set and its fake stay usable wherever deck takes a Client.
var (
	_ Client = kubernetes.Interface(nil)
	_ Client = (*fake.Clientset)(nil)
)

func TestEveryGroupDeckCallsReachesItsAPIPathWithAKubernetesUserAgent(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen[r.URL.Path] = r.UserAgent()
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/version" {
			_, _ = fmt.Fprint(w, `{"gitVersion":"v1.35.0"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	cfg := &rest.Config{Host: srv.URL}
	c, err := NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	_, _ = c.CoreV1().Pods("n").List(ctx, metav1.ListOptions{})
	_, _ = c.AppsV1().Deployments("n").List(ctx, metav1.ListOptions{})
	_, _ = c.DiscoveryV1().EndpointSlices("n").List(ctx, metav1.ListOptions{})
	_, _ = c.AuthorizationV1().RESTClient().Get().AbsPath("/apis/authorization.k8s.io/v1").DoRaw(ctx)
	v, err := c.Discovery().ServerVersion()
	if err != nil || v.GitVersion != "v1.35.0" {
		t.Fatalf("version %+v %v", v, err)
	}
	for _, path := range []string{"/api/v1/namespaces/n/pods", "/apis/apps/v1/namespaces/n/deployments",
		"/apis/discovery.k8s.io/v1/namespaces/n/endpointslices", "/apis/authorization.k8s.io/v1", "/version"} {
		if agent := seen[path]; !strings.Contains(agent, "kubernetes/") {
			t.Errorf("%s was asked with user agent %q", path, agent)
		}
	}
	if cfg.UserAgent != "" {
		t.Fatalf("the caller's config is not changed: %q", cfg.UserAgent)
	}
}

func TestAConfigThatCannotBeConnectedIsRefused(t *testing.T) {
	for name, cfg := range map[string]*rest.Config{
		"a missing certificate authority": {Host: "https://h", TLSClientConfig: rest.TLSClientConfig{CAFile: "absent"}},
		"two ways to sign in":             {Host: "https://h", BearerToken: "t", Username: "u"},
		"a host that is no address":       {Host: "http://%zz"},
	} {
		if _, err := NewForConfig(cfg); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
