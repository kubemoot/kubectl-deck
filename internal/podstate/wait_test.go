package podstate

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestWaitWordsTheNote(t *testing.T) {
	w := Wait{Total: 2, Why: "readiness GET /healthz failing"}
	if got := w.Note(); got != "waiting for a ready pod: 0 of 2 ready (readiness GET /healthz failing)" {
		t.Errorf("%q", got)
	}
	if got := (Wait{}).Note(); got != "waiting for a ready pod: 0 of 0 ready" {
		t.Errorf("%q", got)
	}
}

// pendingCluster is a Service whose one pod is Pending, so no slice names it.
func pendingCluster(pod string) *fake.Clientset {
	selector := map[string]string{"app": "g"}
	return fake.NewSimpleClientset(
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "n"}, Spec: corev1.ServiceSpec{Selector: selector, Ports: []corev1.ServicePort{{Port: 80}}}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: pod, Namespace: "n", Labels: selector}, Status: corev1.PodStatus{Phase: corev1.PodPending}})
}

func TestAPendingPodWithNoEndpointGivesOneLineEverywhere(t *testing.T) {
	src := Source{Namespace: "n", Target: "svc/web"}
	c := pendingCluster("web-1")
	st, err := Read(context.Background(), c, src, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	w, err := ReadWait(context.Background(), c, src, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	line := st.Summary()
	if !strings.HasPrefix(line, "0 of 1 pods ready: pod web-1 ") || w.Line != line || !slices.Contains(st.Lines(), line) {
		t.Fatalf("summary %q, wait %q, pane %q", line, w.Line, st.Lines())
	}
}

func TestTheReadinessLineCleansThePodName(t *testing.T) {
	w, err := ReadWait(context.Background(), pendingCluster("web\x1b[31m-1"), Source{Namespace: "n", Target: "svc/web"}, time.Now())
	if err != nil || strings.Contains(w.Line, "\x1b") || !strings.Contains(w.Line, "web") {
		t.Fatalf("%q %v", w.Line, err)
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
