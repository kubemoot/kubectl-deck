package cmd

// These tests hold what --kubeconfig, --context and -n mean, and how the kubeconfig is read, whatever builds the
// connection.

import (
	"bytes"
	"context"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/pflag"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"

	"github.com/kubemoot/kubectl-deck/internal/cluster"
)

const (
	firstKubeconfig = `apiVersion: v1
kind: Config
current-context: one
clusters:
- name: c1
  cluster: {server: "https://one.example:6443", certificate-authority: ca.crt}
contexts:
- name: one
  context: {cluster: c1, user: u1, namespace: team-one}
`
	secondKubeconfig = `apiVersion: v1
kind: Config
current-context: two
clusters:
- name: c2
  cluster: {server: "https://two.example:6443"}
- name: c1
  cluster: {server: "https://shadowed.example:6443"}
users:
- name: u1
  user: {token: t1}
- name: u2
  user: {token: t2}
contexts:
- name: two
  context: {cluster: c2, user: u2}
`
)

// writeKubeconfig writes a kubeconfig into its own folder and returns its path.
func writeKubeconfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// firstWithItsCA writes the first kubeconfig with the certificate authority it names beside it.
func firstWithItsCA(t *testing.T) string {
	t.Helper()
	path := writeKubeconfig(t, firstKubeconfig)
	srv := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "ca.crt"), ca, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// pinArgs parses the arguments as the command line does and pins the context, asking the server nothing.
func pinArgs(t *testing.T, args ...string) (*cluster.Pinned, error) {
	t.Helper()
	a := newApp()
	fs := pflag.NewFlagSet("deck", pflag.ContinueOnError)
	a.addFlags(fs)
	if err := fs.Parse(args); err != nil {
		t.Fatal(err)
	}
	return cluster.Pin(context.Background(), a.flags, func(context.Context, *rest.Config, string) error {
		return cluster.Down{Why: errors.New("not asked")}
	})
}

func mustPin(t *testing.T, args ...string) *cluster.Pinned {
	t.Helper()
	p, err := pinArgs(t, args...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// pinIs checks the context, server and namespace of a pin.
func pinIs(t *testing.T, p *cluster.Pinned, name, server, namespace string) {
	t.Helper()
	if p.Context != name || p.Config.Host != server || p.Namespace != namespace {
		t.Fatalf("pinned context %q server %q namespace %q, want %q %q %q", p.Context, p.Config.Host, p.Namespace, name, server, namespace)
	}
}

func TestTheHelpListsTheKubectlFlagsWithTheirMeaning(t *testing.T) {
	var out bytes.Buffer
	root := NewRoot(Streams{In: strings.NewReader(""), Out: &out, Err: &out})
	root.SetArgs([]string{"--help"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	help := strings.Join(strings.Fields(out.String()), " ")
	for _, want := range []string{
		"--context string the kubeconfig context to use; deck resolves it once at start and keeps it",
		"--kubeconfig string path to the kubeconfig file (default: KUBECONFIG or ~/.kube/config)",
		"-n, --namespace string the namespace to read when your account is not allowed to list all namespaces",
	} {
		if !strings.Contains(help, want) {
			t.Errorf("the help lacks %q:\n%s", want, out.String())
		}
	}
	for _, gone := range []string{"--server", "--cluster ", "--user ", "--token", "--as "} {
		if strings.Contains(help, gone) {
			t.Errorf("deck has no flag %s", gone)
		}
	}
}

func TestSeveralKubeconfigsInTheVariableMergeAsKubectlMergesThem(t *testing.T) {
	first, second := firstWithItsCA(t), writeKubeconfig(t, secondKubeconfig)
	t.Setenv("KUBECONFIG", first+string(os.PathListSeparator)+filepath.Join(t.TempDir(), "absent")+string(os.PathListSeparator)+second)
	p := mustPin(t)
	// the first file wins the current context and the cluster c1; the user comes from the second
	pinIs(t, p, "one", "https://one.example:6443", "team-one")
	if p.Config.BearerToken != "t1" || p.ClusterName != "c1" || p.User != "u1" {
		t.Fatalf("token %q cluster %q user %q", p.Config.BearerToken, p.ClusterName, p.User)
	}
	if want := filepath.Join(filepath.Dir(first), "ca.crt"); p.Config.CAFile != want {
		t.Fatalf("a relative path is relative to its own file: %q, want %q", p.Config.CAFile, want)
	}
	if !slices.Equal(p.Contexts, []string{"one", "two"}) {
		t.Fatalf("contexts %v", p.Contexts)
	}
	pinIs(t, mustPin(t, "--context", "two"), "two", "https://two.example:6443", "default")
}

func TestTheKubeconfigFlagIsReadAloneAndBeatsTheVariable(t *testing.T) {
	t.Setenv("KUBECONFIG", firstWithItsCA(t))
	p := mustPin(t, "--kubeconfig", writeKubeconfig(t, secondKubeconfig))
	pinIs(t, p, "two", "https://two.example:6443", "default")
	if !slices.Equal(p.Contexts, []string{"two"}) || p.Config.BearerToken != "t2" {
		t.Fatalf("contexts %v token %q", p.Contexts, p.Config.BearerToken)
	}
	if _, err := pinArgs(t, "--kubeconfig", filepath.Join(t.TempDir(), "absent")); err == nil || !strings.Contains(err.Error(), "reading the kubeconfig") {
		t.Fatalf("a named file that is not there: %v", err)
	}
}

func TestWithoutTheFlagOrTheVariableTheKubeconfigInHomeIsRead(t *testing.T) {
	before := clientcmd.RecommendedHomeFile
	t.Cleanup(func() { clientcmd.RecommendedHomeFile = before })
	clientcmd.RecommendedHomeFile = writeKubeconfig(t, secondKubeconfig)
	pinIs(t, mustPin(t), "two", "https://two.example:6443", "default")
}

func TestTheNamespaceFlagWinsOverTheContextsNamespace(t *testing.T) {
	cfg := firstWithItsCA(t)
	pinIs(t, mustPin(t, "--kubeconfig", cfg, "-n", "mine"), "one", "https://one.example:6443", "mine")
	pinIs(t, mustPin(t, "--kubeconfig="+cfg, "--namespace=other"), "one", "https://one.example:6443", "other")
}

func TestAContextThatCannotBeUsedIsRefusedInWords(t *testing.T) {
	cfg := writeKubeconfig(t, secondKubeconfig)
	if _, err := pinArgs(t, "--kubeconfig", cfg, "--context", "nope"); err == nil || !strings.Contains(err.Error(), `no context named "nope"`) {
		t.Fatalf("an unknown context: %v", err)
	}
	empty := writeKubeconfig(t, "")
	if _, err := pinArgs(t, "--kubeconfig", empty); err == nil || !strings.Contains(err.Error(), "no kubernetes context") {
		t.Fatalf("an empty kubeconfig: %v", err)
	}
	if _, err := pinArgs(t, "--kubeconfig", writeKubeconfig(t, "not: [a kubeconfig")); err == nil || !strings.Contains(err.Error(), "reading the kubeconfig") {
		t.Fatalf("a broken kubeconfig: %v", err)
	}
}

func TestAContextWithoutAClusterAddressGetsKubectlsDefault(t *testing.T) {
	cfg := writeKubeconfig(t, "apiVersion: v1\nkind: Config\ncurrent-context: x\nclusters: [{name: c, cluster: {}}]\ncontexts: [{name: x, context: {cluster: c}}]\n")
	if host := mustPin(t, "--kubeconfig", cfg).Config.Host; host != clientcmd.ClusterDefaults.Server {
		t.Fatalf("server %q, want %q", host, clientcmd.ClusterDefaults.Server)
	}
}
