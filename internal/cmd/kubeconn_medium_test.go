//go:build medium

package cmd

// What a kubeconfig says about how to reach the server holds for the connection deck builds: the proxy, the TLS
// settings, impersonation, and what happens inside a pod with no kubeconfig.

import (
	"context"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
)

// versionServer answers the server version and hands over each request it gets.
func versionServer(t *testing.T, start func(http.Handler) *httptest.Server) (*httptest.Server, <-chan *http.Request) {
	t.Helper()
	seen := make(chan *http.Request, 8)
	srv := start(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Clone(context.Background())
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"gitVersion":"v1.35.0"}`)
	}))
	t.Cleanup(srv.Close)
	return srv, seen
}

// reach pins a kubeconfig of one context with the cluster and user given, as YAML flow maps, and asks the version.
func reach(t *testing.T, clusterEntry, userEntry string) error {
	t.Helper()
	cfg := writeKubeconfig(t, "apiVersion: v1\nkind: Config\ncurrent-context: x\nclusters:\n- name: c\n  cluster: "+clusterEntry+
		"\ncontexts:\n- name: x\n  context: {cluster: c, user: u}\nusers:\n- name: u\n  user: "+userEntry+"\n")
	p := mustPin(t, "--kubeconfig", cfg)
	_, err := cluster.CheckServer(context.Background(), p.Client)
	return err
}

func authorityData(srv *httptest.Server) string {
	return base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
}

func TestMediumTheProxyOfTheKubeconfigCarriesTheRequests(t *testing.T) {
	proxy, seen := versionServer(t, httptest.NewServer)
	if err := reach(t, `{server: "http://cluster.invalid", proxy-url: "`+proxy.URL+`"}`, "{}"); err != nil {
		t.Fatal(err)
	}
	if got := (<-seen).URL.String(); got != "http://cluster.invalid/version" {
		t.Fatalf("the proxy was asked for %q", got)
	}
}

func TestMediumTheTLSSettingsOfTheKubeconfigDecideWhetherTheServerIsTrusted(t *testing.T) {
	srv, _ := versionServer(t, httptest.NewTLSServer)
	server := `server: "` + srv.URL + `"`
	trusted := server + ", certificate-authority-data: " + authorityData(srv)
	for name, c := range map[string]struct {
		cluster string
		ok      bool
	}{
		"its authority":                    {"{" + trusted + "}", true},
		"no authority":                     {"{" + server + "}", false},
		"verification skipped":             {"{" + server + ", insecure-skip-tls-verify: true}", true},
		"a server name in the certificate": {"{" + trusted + ", tls-server-name: example.com}", true},
		"a server name it does not have":   {"{" + trusted + ", tls-server-name: other.invalid}", false},
	} {
		if err := reach(t, c.cluster, "{}"); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestMediumTheImpersonationOfTheKubeconfigIsSent(t *testing.T) {
	srv, seen := versionServer(t, httptest.NewTLSServer)
	user := `{as: jane, as-uid: "42", as-groups: [ops, dev], as-user-extra: {reason: [audit]}}`
	if err := reach(t, `{server: "`+srv.URL+`", certificate-authority-data: `+authorityData(srv)+"}", user); err != nil {
		t.Fatal(err)
	}
	h := (<-seen).Header
	if h.Get("Impersonate-User") != "jane" || h.Get("Impersonate-Uid") != "42" || h.Get("Impersonate-Extra-Reason") != "audit" ||
		!slices.Equal(h.Values("Impersonate-Group"), []string{"ops", "dev"}) {
		t.Fatalf("headers %v", h)
	}
}

// deck pins a context of a kubeconfig, so the service account of a pod is never a fallback.
func TestMediumInAPodWithoutAKubeconfigDeckAsksForAContext(t *testing.T) {
	srv, seen := versionServer(t, httptest.NewTLSServer)
	host, port, _ := strings.Cut(strings.TrimPrefix(srv.URL, "https://"), ":")
	t.Setenv("KUBERNETES_SERVICE_HOST", host)
	t.Setenv("KUBERNETES_SERVICE_PORT", port)
	empty := writeKubeconfig(t, "")
	t.Setenv("KUBECONFIG", empty)
	for _, args := range [][]string{nil, {"--kubeconfig", empty}} {
		if _, err := pinArgs(t, args...); err == nil || !strings.Contains(err.Error(), "no kubernetes context") {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if len(seen) != 0 {
		t.Fatal("the pod's API server was asked")
	}
}
