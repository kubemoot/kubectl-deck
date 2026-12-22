package cluster

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/version"
	fakediscovery "k8s.io/client-go/discovery/fake"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"
	clienttesting "k8s.io/client-go/testing"
)

const kubeconfigTemplate = `apiVersion: v1
kind: Config
current-context: CURRENT
clusters:
- name: a
  cluster: {server: "https://a.example:6443"}
- name: b
  cluster: {server: "https://b.example:6443"}
contexts:
- name: ctx-a
  context: {cluster: a, user: u, namespace: team-a}
- name: ctx-b
  context: {cluster: b, user: u}
users:
- name: u
  user: {token: fake}
`

func writeKubeconfig(t *testing.T, path, current string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(strings.Replace(kubeconfigTemplate, "CURRENT", current, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPinResolvesTheCurrentContextOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kubeconfig")
	writeKubeconfig(t, path, "ctx-a")
	p, err := Pin(context.Background(), LoaderFor(path))
	if err != nil {
		t.Fatal(err)
	}
	if p.Context != "ctx-a" || p.Server != "https://a.example:6443" || p.Namespace != "team-a" || p.User != "u" {
		t.Fatalf("%+v", p)
	}
	// Another terminal runs "kubectl config use-context ctx-b".
	writeKubeconfig(t, path, "ctx-b")
	if p.Context != "ctx-a" || p.Config.Host != "https://a.example:6443" {
		t.Fatalf("a context switch moved the pinned cluster: %+v", p)
	}
	again, err := Pin(context.Background(), LoaderFor(path))
	if err != nil || again.Context != "ctx-b" {
		t.Fatalf("a new start must see the new context: %+v %v", again, err)
	}
}

func TestPinHonorsAnExplicitContext(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kubeconfig")
	writeKubeconfig(t, path, "ctx-a")
	flags := LoaderFor(path)
	name := "ctx-b"
	flags.Context = &name
	p, err := Pin(context.Background(), flags)
	if err != nil || p.Context != "ctx-b" || p.Server != "https://b.example:6443" || p.Namespace != "default" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestPinRefusesAMissingOrUnknownContext(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kubeconfig")
	writeKubeconfig(t, path, "")
	if _, err := Pin(context.Background(), LoaderFor(path)); err == nil || !strings.Contains(err.Error(), "no kubernetes context") {
		t.Fatalf("no current context: %v", err)
	}
	writeKubeconfig(t, path, "ctx-a")
	flags := LoaderFor(path)
	bad := "nope"
	flags.Context = &bad
	if _, err := Pin(context.Background(), flags); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown context: %v", err)
	}
}

func TestIdentityIsServerAndKubeSystemUID(t *testing.T) {
	cs := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "uid-1234"}})
	p := PinWith(context.Background(), "ctx", "default", &rest.Config{Host: "https://K.example:6443/"}, cs)
	if p.Identity != "https://k.example:6443#uid-1234" || p.IdentityNote != "" {
		t.Fatalf("%+v", p)
	}
}

func TestIdentityFallsBackToTheServerAndSaysSo(t *testing.T) {
	cs := fake.NewSimpleClientset()
	cs.PrependReactor("get", "namespaces", func(clienttesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("forbidden")
	})
	p := PinWith(context.Background(), "ctx", "default", &rest.Config{Host: "https://k.example"}, cs)
	if p.Identity != "https://k.example" || !strings.Contains(p.IdentityNote, "address alone") {
		t.Fatalf("%+v", p)
	}
}

func TestTwoClustersWithTheSameContextNameHaveDifferentIdentities(t *testing.T) {
	mk := func(uid string) string {
		cs := fake.NewSimpleClientset(&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: types.UID("uid-" + uid)}})
		return PinWith(context.Background(), "same-name", "default", &rest.Config{Host: "https://k.example"}, cs).Identity
	}
	if mk("1") == mk("2") {
		t.Fatal("clusters behind one address with different kube-system UIDs must differ")
	}
}

// TestPinNamespaceNeverComesFromTheInClusterConfig sets what a pod has, and checks the kubeconfig still decides.
func TestPinNamespaceNeverComesFromTheInClusterConfig(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "10.0.0.1")
	t.Setenv("KUBERNETES_SERVICE_PORT", "443")
	t.Setenv("POD_NAMESPACE", "arc-runners-kubemoot")
	path := filepath.Join(t.TempDir(), "kubeconfig")
	writeKubeconfig(t, path, "ctx-a")
	p, err := Pin(context.Background(), LoaderFor(path))
	if err != nil || p.Namespace != "team-a" {
		t.Fatalf("the context's own namespace decides: %q %v", p.Namespace, err)
	}
	other := "ctx-b"
	noNS := LoaderFor(path)
	noNS.Context = &other
	if p, err := Pin(context.Background(), noNS); err != nil || p.Namespace != "default" {
		t.Fatalf("a context with no namespace is default, not the pod's: %q %v", p.Namespace, err)
	}
	flags := LoaderFor(path)
	ns := "team"
	flags.Namespace = &ns
	if p, err := Pin(context.Background(), flags); err != nil || p.Namespace != "team" {
		t.Fatalf("-n wins: %q %v", p.Namespace, err)
	}
}

func TestServerVersionIsTheServersGitVersionAndEmptyWhenItCannotBeRead(t *testing.T) {
	cs := fake.NewSimpleClientset()
	cs.Discovery().(*fakediscovery.FakeDiscovery).FakedServerVersion = &version.Info{GitVersion: "v1.35.2"}
	if got := ServerVersion(context.Background(), cs); got != "v1.35.2" {
		t.Fatalf("%q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if got := ServerVersion(ctx, fake.NewSimpleClientset()); got != "" && got != "v0.0.0-master+$Format:%H$" {
		t.Fatalf("a cancelled read gives nothing: %q", got)
	}
}
