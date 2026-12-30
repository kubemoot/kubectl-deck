package cluster

import (
	"os"
	"path/filepath"
	"testing"
)

const namesKubeconfig = `apiVersion: v1
kind: Config
current-context: one
contexts:
- name: one
  context: {cluster: c1, user: u}
- name: two
  context: {cluster: c2, user: u}
clusters:
- name: c1
  cluster: {server: "https://127.0.0.1:1"}
- name: c2
  cluster: {server: "https://127.0.0.1:2"}
users:
- name: u
  user: {}
`

func namesFlags(t *testing.T, context string) *Flags {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(path, []byte(namesKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewFlags()
	*f.KubeConfig = path
	*f.Context = context
	return f
}

func TestNamesGivesTheCurrentContextAndItsCluster(t *testing.T) {
	cluster, context := namesFlags(t, "").Names()
	if cluster != "c1" || context != "one" {
		t.Fatalf("got %q %q, want c1 one", cluster, context)
	}
}

func TestNamesFollowsTheContextFlag(t *testing.T) {
	cluster, context := namesFlags(t, "two").Names()
	if cluster != "c2" || context != "two" {
		t.Fatalf("got %q %q, want c2 two", cluster, context)
	}
}

func TestNamesOfAContextTheKubeconfigLacksHasNoCluster(t *testing.T) {
	cluster, context := namesFlags(t, "three").Names()
	if cluster != "" || context != "three" {
		t.Fatalf("got %q %q, want \"\" three", cluster, context)
	}
}

func TestNamesOfAnUnreadableKubeconfigAreEmpty(t *testing.T) {
	f := NewFlags()
	*f.KubeConfig = filepath.Join(t.TempDir(), "missing")
	if cluster, context := f.Names(); cluster != "" || context != "" {
		t.Fatalf("got %q %q, want both empty", cluster, context)
	}
}
