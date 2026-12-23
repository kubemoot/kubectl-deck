package podstate

import (
	"testing"
)

func TestWaitWordsTheNoteAndTheLine(t *testing.T) {
	w := Wait{Total: 2, Why: "readiness GET /healthz failing", summary: "pod api-1 ContainersNotReady"}
	if got := w.Note(); got != "waiting for a ready pod: 0 of 2 ready (readiness GET /healthz failing)" {
		t.Errorf("%q", got)
	}
	if got := w.Line(); got != "0 of 2 pods ready: pod api-1 ContainersNotReady" {
		t.Errorf("%q", got)
	}
	none := Wait{NoPods: true}
	if got := none.Line(); got != "0 of 0 pods ready: the Service has no endpoints and no pod matches its selector" {
		t.Errorf("%q", got)
	}
	if got := (Wait{Total: 1}).Line(); got != "0 of 1 pods ready" {
		t.Errorf("%q", got)
	}
}

func TestCauseNamesTheFailingReadinessProbeElseThePodsReason(t *testing.T) {
	failing := State{Readiness: "GET /healthz :8080 every 10s", Event: &Event{Message: "Readiness probe failed: 503"}}
	if got := failing.cause(); got != "readiness GET /healthz failing" {
		t.Errorf("%q", got)
	}
	other := State{Readiness: none, Pods: []Pod{{Why: "phase Pending"}}}
	if got := other.cause(); got != "phase Pending" {
		t.Errorf("%q", got)
	}
}
