//go:build medium

package cmd

// The sign-in plugins a kubeconfig can name work through deck's flags.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	// registers the auth-provider plugins, as main does
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
)

const execHelperVariable = "DECK_EXEC_PLUGIN_HELPER"

// TestMediumExecPluginHelper is the credential plugin of the test below, run as a second process.
func TestMediumExecPluginHelper(_ *testing.T) {
	token := os.Getenv(execHelperVariable)
	if token == "" {
		return
	}
	_, _ = os.Stdout.WriteString(`{"apiVersion":"client.authentication.k8s.io/v1","kind":"ExecCredential","status":{"token":"` + token + `"}}`)
	os.Exit(0)
}

// askedWith serves the version over TLS and tells the Authorization header it was asked with.
func askedWith(t *testing.T, user string) string {
	t.Helper()
	seen := make(chan string, 8)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"gitVersion":"v1.35.0"}`)
	}))
	t.Cleanup(srv.Close)
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	cfg := writeKubeconfig(t, "apiVersion: v1\nkind: Config\ncurrent-context: x\nclusters:\n- name: c\n  cluster:\n    server: "+srv.URL+
		"\n    certificate-authority-data: "+ca+"\ncontexts:\n- name: x\n  context: {cluster: c, user: u}\nusers:\n- name: u\n  user:\n"+user)
	p := mustPin(t, "--kubeconfig", cfg)
	if _, err := cluster.CheckServer(context.Background(), p.Client); err != nil {
		t.Fatal(err)
	}
	return <-seen
}

func TestMediumAnExecPluginOfTheKubeconfigSignsIn(t *testing.T) {
	token := strings.Repeat("e", 12)
	command, err := json.Marshal(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	user := "    exec:\n      apiVersion: client.authentication.k8s.io/v1\n      interactiveMode: Never\n      command: " + string(command) +
		"\n      args: [\"-test.run=^TestMediumExecPluginHelper$\"]\n      env: [{name: " + execHelperVariable + ", value: " + token + "}]\n"
	if got := askedWith(t, user); got != "Bearer "+token {
		t.Fatalf("asked with %q", got)
	}
}

func TestMediumAnAuthProviderPluginOfTheKubeconfigSignsIn(t *testing.T) {
	part := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	idToken := part(`{"alg":"none"}`) + "." + part(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(time.Hour).Unix())) + "." + part("x")
	user := "    auth-provider:\n      name: oidc\n      config:\n        idp-issuer-url: https://issuer.invalid\n        client-id: deck\n        id-token: " + idToken + "\n"
	if got := askedWith(t, user); got != "Bearer "+idToken {
		t.Fatalf("asked with %q", got)
	}
}
