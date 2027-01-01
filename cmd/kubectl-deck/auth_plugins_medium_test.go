//go:build medium

package main

// The auth-provider plugins are registered by an import of main, so this test builds main and runs the binary: a test
// that imported them itself would pass without that import.

import (
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// oidcKubeconfig writes a kubeconfig that signs in to the server with the oidc auth provider and an ID token.
func oidcKubeconfig(t *testing.T, srv *httptest.Server, idToken string) string {
	t.Helper()
	ca := base64.StdEncoding.EncodeToString(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))
	path := filepath.Join(t.TempDir(), "kubeconfig")
	content := "apiVersion: v1\nkind: Config\ncurrent-context: x\nclusters:\n- name: c\n  cluster: {server: \"" + srv.URL +
		"\", certificate-authority-data: " + ca + "}\ncontexts:\n- name: x\n  context: {cluster: c, user: u}\nusers:\n- name: u\n  user:\n" +
		"    auth-provider:\n      name: oidc\n      config: {idp-issuer-url: \"https://issuer.invalid\", client-id: deck, id-token: " + idToken + "}\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func buildDeck(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "kubectl-deck")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("building deck: %v\n%s", err, out)
	}
	return bin
}

func TestMediumAnAuthProviderPluginOfTheKubeconfigSignsIn(t *testing.T) {
	seen := make(chan string, 64)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case seen <- r.Header.Get("Authorization"):
		default:
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
	}))
	t.Cleanup(srv.Close)
	part := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	idToken := part(`{"alg":"none"}`) + "." + part(fmt.Sprintf(`{"exp":%d}`, time.Now().Add(time.Hour).Unix())) + "." + part("x")
	bin, kubeconfig, home := buildDeck(t), oidcKubeconfig(t, srv, idToken), t.TempDir()
	deck := exec.Command(bin, "list", "--no-browser", "--kubeconfig", kubeconfig)
	deck.Env = append(os.Environ(), "HOME="+home, "XDG_CONFIG_HOME="+home, "XDG_CACHE_HOME="+home, "XDG_STATE_HOME="+home,
		"XDG_RUNTIME_DIR="+home, "KUBECTL_DECK_SETTINGS="+filepath.Join(home, "settings.json"))
	out, err := deck.CombinedOutput()
	select {
	case got := <-seen:
		if got != "Bearer "+idToken {
			t.Fatalf("asked with %q\n%s", got, out)
		}
	default:
		t.Fatalf("the server was never asked: %v\n%s", err, out)
	}
}
