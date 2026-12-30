package forward

import (
	"context"
	"testing"
)

func TestARefusalIsAskedAboutAgainOnceTheClusterStoppedAnswering(t *testing.T) {
	l := &lazy{
		spec:       Spec{Fallback: func(context.Context) (Forwarder, string, bool) { return nil, "", false }},
		changed:    make(chan struct{}),
		updates:    make(chan Status, updateBuffer),
		noFallback: true,
	}
	l.show(Status{State: Reconnecting, Reason: "the connection ended"})
	if l.mayFallBack() {
		t.Fatal("the refusal no longer stands after an ordinary change")
	}
	l.show(Status{State: Lost, Unreachable: true})
	if !l.mayFallBack() {
		t.Error("the refusal still stands after the cluster stopped answering")
	}
}
