package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

// statusCluster is a Service "grafana" in mon with one pod, ready or not.
func statusCluster(ready bool) *fake.Clientset {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	port, name := int32(3000), "http"
	return fake.NewSimpleClientset(
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "grafana", Namespace: "mon"}, Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "g"}, Ports: []corev1.ServicePort{{Name: name, Port: 80}}}},
		&corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "g-1", Namespace: "mon", Labels: map[string]string{"app": "g"}}, Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status, Reason: "Probe"}}}},
		&discoveryv1.EndpointSlice{
			ObjectMeta: metav1.ObjectMeta{Name: "g-x", Namespace: "mon", Labels: map[string]string{"kubernetes.io/service-name": "grafana"}},
			Ports:      []discoveryv1.EndpointPort{{Name: &name, Port: &port}},
			Endpoints:  []discoveryv1.Endpoint{{Conditions: discoveryv1.EndpointConditions{Ready: &ready}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "g-1"}}},
		},
	)
}

func statusHarness(t *testing.T, client *fake.Clientset) *harness {
	t.Helper()
	h := newHarness(t, sample()...)
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Pin.Client = client })
	return h
}

func TestStatusOfAReadyServiceExitsZeroAndSaysEverything(t *testing.T) {
	for _, target := range []string{"svc/grafana", "Grafana", "grafana"} {
		h := statusHarness(t, statusCluster(true))
		if err := h.run(t, "status", target, "-n", "mon"); err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		out := h.out.String()
		for _, want := range []string{"1 of 1 pods ready", "endpoints: 1 of 1 ready", "pod g-1: phase Running", "restarts 0"} {
			if !strings.Contains(out, want) {
				t.Errorf("%s: %q lacks %q", target, out, want)
			}
		}
	}
}

func TestStatusOfAnUnreadyServiceExitsOne(t *testing.T) {
	h := statusHarness(t, statusCluster(false))
	err := h.run(t, "status", "svc/grafana", "-n", "mon", "-o", "json")
	if !errors.Is(err, errNotReady) || exitStatus(err) != 1 {
		t.Fatalf("%v", err)
	}
	var got statusJSON
	if err := json.Unmarshal(h.out.Bytes(), &got); err != nil || got.Ready || got.PodsTotal != 1 || got.Endpoints == nil || got.Pods[0].Phase != "Running" {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestStatusRefusals(t *testing.T) {
	for _, c := range []struct {
		args []string
		exit int
	}{
		{[]string{"status"}, exitUsage},
		{[]string{"status", "svc/grafana", "-o", "wide"}, exitUsage},
		{[]string{"status", "svc/grafana", "--timeout", "1s"}, exitUsage},
		{[]string{"status", "svc/grafana", "--wait", "--timeout", "0s"}, exitUsage},
		{[]string{"status", "svc/grafana", "--bogus"}, exitUsage},
		{[]string{"status", "Proxmox"}, exitUsage},
		{[]string{"status", "svc/absent", "-n", "mon"}, exitNotFound},
		{[]string{"status", "deploy/absent", "-n", "mon"}, exitNotFound},
		{[]string{"status", "pod/absent", "-n", "mon"}, exitNotFound},
		{[]string{"status", "Not A Name"}, exitNotFound},
	} {
		h := statusHarness(t, statusCluster(true))
		if err := h.run(t, c.args...); err == nil || exitStatus(err) != c.exit {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

func TestStatusWaitEndsWhenAPodBecomesReady(t *testing.T) {
	client := statusCluster(false)
	h := statusHarness(t, client)
	done := make(chan error, 1)
	go func() { done <- h.run(t, "status", "svc/grafana", "-n", "mon", "--wait") }()
	ready := statusCluster(true)
	pod, err := ready.CoreV1().Pods("mon").Get(context.Background(), "g-1", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// update until the command ends: a watch opened after the change still sees it on its first read
	if _, err := client.CoreV1().Pods("mon").UpdateStatus(context.Background(), pod, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.out.String(), "1 of 1 pods ready") {
		t.Fatalf("%q", h.out.String())
	}
}

func TestStatusWaitTimesOutSayingWhatWasLastSeen(t *testing.T) {
	h := statusHarness(t, statusCluster(false))
	err := h.run(t, "status", "svc/grafana", "-n", "mon", "--wait", "--timeout", "50ms")
	if err == nil || !strings.Contains(err.Error(), "not ready after 50ms") || !strings.Contains(err.Error(), "last seen: 0 of 1 pods ready") {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(h.out.String(), "0 of 1 pods ready") {
		t.Fatalf("%q", h.out.String())
	}
}

func TestStatusWaitCancelledSaysStopped(t *testing.T) {
	h := statusHarness(t, statusCluster(false))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := h.runCtx(ctx, t, "status", "svc/grafana", "-n", "mon", "--wait")
	if err == nil || !strings.Contains(err.Error(), "stopped waiting") {
		t.Fatalf("%v", err)
	}
}
