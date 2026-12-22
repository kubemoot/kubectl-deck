package cluster

import "testing"

func TestTheClusterIsCalledByItsKubeconfigNameElseTheServerHostMarked(t *testing.T) {
	p := &Pinned{Server: "https://10.0.0.10:6443", ClusterName: "lab-k8s-1", Identity: "id-1"}
	if got := p.ClusterLabel(); got != "lab-k8s-1" {
		t.Fatalf("%q", got)
	}
	p.ClusterName = ""
	if got := p.ClusterLabel(); got != "10.0.0.10:6443 (server)" {
		t.Fatalf("%q", got)
	}
	if got := (&Pinned{}).ClusterLabel(); got != "" {
		t.Fatalf("nothing known: %q", got)
	}
}

func TestTheNameIsNeverPartOfTheIdentity(t *testing.T) {
	a := &Pinned{Server: "https://s:6443", ClusterName: "a", Identity: "uid-1"}
	b := &Pinned{Server: "https://s:6443", ClusterName: "b", Identity: "uid-1"}
	if a.Identity != b.Identity {
		t.Fatal("two names for one cluster are one identity: locks and stable ports key on the identity")
	}
}
