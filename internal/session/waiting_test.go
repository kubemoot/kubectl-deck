package session

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const noPodsLine = "0 of 0 pods ready: the Service has no endpoints and no pod matches its selector"

func grafanaService(selector map[string]string) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "grafana", Namespace: "mon"},
		Spec: corev1.ServiceSpec{Selector: selector, Ports: []corev1.ServicePort{{Name: "http", Port: 80}}}}
}

func unreadyPod(name string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "mon", Labels: map[string]string{"app": "g"}},
		Status: corev1.PodStatus{Phase: corev1.PodPending}}
}

func waitRig(t *testing.T, objects ...runtime.Object) *rig {
	t.Helper()
	r := newRig(t)
	r.s.Pin.Client = fake.NewSimpleClientset(objects...)
	return r
}

func TestAServiceWithNoPodFailsAtOnceAndStartsNoForward(t *testing.T) {
	r := waitRig(t, grafanaService(map[string]string{"app": "g"}))
	r.up(3000)
	_, err := r.s.Open(context.Background(), fwdEntry())
	if err == nil || err.Error() != noPodsLine || len(r.fw.starts) != 0 {
		t.Fatalf("err %v, starts %d", err, len(r.fw.starts))
	}
}

func TestAServiceWithNoSelectorOrAReadyPodOrNoServiceStartsTheForward(t *testing.T) {
	ready := unreadyPod("g-1")
	ready.Status = corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}}
	slice := &discoveryv1.EndpointSlice{ObjectMeta: metav1.ObjectMeta{Name: "s", Namespace: "mon", Labels: map[string]string{"kubernetes.io/service-name": "grafana"}},
		Endpoints: []discoveryv1.Endpoint{{TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "g-1"}}}}
	for name, objects := range map[string][]runtime.Object{
		"no selector": {grafanaService(nil)},
		"ready pod":   {grafanaService(map[string]string{"app": "g"}), ready, slice},
		"no service":  nil,
	} {
		r := waitRig(t, objects...)
		r.up(3000)
		if _, err := r.s.Open(context.Background(), fwdEntry()); err != nil || len(r.fw.starts) != 1 {
			t.Errorf("%s: err %v, starts %d", name, err, len(r.fw.starts))
		}
	}
}

// waitingHandle is a forward that waits for a ready pod and says when it looked again.
type waitingHandle struct {
	*fakeHandle
	rechecks chan struct{}
}

func (h waitingHandle) Rechecks() <-chan struct{} { return h.rechecks }

type waitingForwarder struct{ h waitingHandle }

func (f waitingForwarder) Start(context.Context, forward.Spec) (forward.Handle, error) {
	return f.h, nil
}

func waitingFor(r *rig) waitingHandle {
	r.fw.handle.status = forward.Status{State: forward.Reconnecting, Reason: forward.ReasonNoReadyPod}
	h := waitingHandle{fakeHandle: r.fw.handle, rechecks: make(chan struct{}, 1)}
	r.s.Forwarder = waitingForwarder{h: h}
	return h
}

func TestAWaitSaysWhatItWaitsForUpdatesItAndTimesOutWithTheReadinessLine(t *testing.T) {
	r := waitRig(t, grafanaService(map[string]string{"app": "g"}), unreadyPod("g-1"))
	h := waitingFor(r)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	notes := make(chan string, 4)
	r.s.OnWait = func(note string) { notes <- note }
	ctx, expire := newExpiring(ctx)
	done := make(chan error, 1)
	go func() {
		_, err := r.s.Open(ctx, fwdEntry())
		done <- err
	}()
	if got := <-notes; !strings.HasPrefix(got, "waiting for a ready pod: 0 of 1 ready") || r.s.WaitingNote() != got {
		t.Fatalf("%q, %q", got, r.s.WaitingNote())
	}
	if _, err := r.s.Pin.Client.CoreV1().Pods("mon").Create(ctx, unreadyPod("g-2"), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	h.rechecks <- struct{}{}
	if got := <-notes; !strings.HasPrefix(got, "waiting for a ready pod: 0 of 2 ready") {
		t.Fatalf("%q", got)
	}
	expire()
	err := <-done
	var waited NoReadyPodError
	if !errors.As(err, &waited) || !strings.HasPrefix(err.Error(), "no pod became ready: 0 of 2 pods ready") || strings.Contains(err.Error(), "deadline") {
		t.Fatalf("%v", err)
	}
	if r.s.WaitingNote() != "" {
		t.Fatalf("the note outlives the wait: %q", r.s.WaitingNote())
	}
}

// expiring is a context that ends with DeadlineExceeded when the test says so, so no test waits for a clock.
type expiring struct {
	context.Context
	done chan struct{}
}

func newExpiring(parent context.Context) (context.Context, func()) {
	e := expiring{Context: parent, done: make(chan struct{})}
	return e, func() { close(e.done) }
}

func (e expiring) Done() <-chan struct{} { return e.done }

func (e expiring) Err() error {
	select {
	case <-e.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func TestPodsGoneDuringAWaitUpdateTheNoteAndKeepWaiting(t *testing.T) {
	r := waitRig(t, grafanaService(map[string]string{"app": "g"}), unreadyPod("g-1"))
	h := waitingFor(r)
	notes := make(chan string, 4)
	r.s.OnWait = func(note string) { notes <- note }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := r.s.Open(ctx, fwdEntry())
		done <- err
	}()
	<-notes
	if err := r.s.Pin.Client.CoreV1().Pods("mon").Delete(ctx, "g-1", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	h.rechecks <- struct{}{}
	if got := <-notes; got != "waiting for a ready pod: 0 of 0 ready" {
		t.Fatalf("%q", got)
	}
	select {
	case err := <-done:
		t.Fatalf("the wait ended: %v", err)
	default:
	}
	cancel()
	t.Log(<-done)
}
