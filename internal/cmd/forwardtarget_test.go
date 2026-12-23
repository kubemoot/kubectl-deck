package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/kubemoot/kubectl-deck/internal/lock"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

func TestAForwardShowsTheTargetAsWrittenAndItsPod(t *testing.T) {
	v := newForwardView(session.LiveForward{Record: lock.Record{Info: lock.Info{Namespace: "kube-system", Target: "k8s-app=kube-dns", As: "deploy/coredns", Pod: "coredns-1", LocalPort: 3000, Started: time.Now()}}})
	if got := v.where(); got != "kube-system/deploy/coredns" {
		t.Errorf("%q", got)
	}
	if cells := strings.Join(v.cells(false), " "); !strings.Contains(cells, "coredns-1") {
		t.Errorf("%q", cells)
	}
	if j := v.json(); j.Target != "deploy/coredns" || j.Pod != "coredns-1" {
		t.Errorf("%+v", j)
	}
}

func TestAnOpenForwardSaysItsPod(t *testing.T) {
	var b strings.Builder
	reportOpen(&b, session.Opened{URL: "http://x", Pod: "coredns-1", Held: true})
	if !strings.Contains(b.String(), "forwarding to pod coredns-1\n") {
		t.Fatalf("%q", b.String())
	}
}
