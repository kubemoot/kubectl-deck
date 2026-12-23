package cmd

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const noPodsWords = "0 of 0 pods ready: the Service has no endpoints and no pod matches its selector"

func unreadyWeb(ports ...corev1.ServicePort) *corev1.Service {
	if len(ports) == 0 {
		ports = []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromInt32(8080)}}
	}
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: nsApps},
		Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "api"}, Ports: ports}}
}

func TestOpenAServiceWithNoPodFailsAtOnce(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{unreadyWeb()})
	err := h.run(t, openVerb, svcWeb)
	if err == nil || err.Error() != noPodsWords || len(fwd.specs) != 0 {
		t.Fatalf("%v, %v", err, fwd.specs)
	}
}

func TestOpenAServiceWithSeveralPortsAndNoPodBlamesThePodsAndNotThePort(t *testing.T) {
	two := []corev1.ServicePort{{Name: "a", Port: 1000}, {Name: "b", Port: 2000}}
	for name, c := range map[string]struct {
		objects []runtime.Object
		want    string
	}{
		"no pod": {[]runtime.Object{unreadyWeb(two...)}, noPodsWords},
	} {
		h, fwd := resourceHarness(t, nsApps, c.objects)
		err := h.run(t, openVerb, svcWeb)
		if err == nil || !strings.HasPrefix(err.Error(), c.want) || len(fwd.specs) != 0 {
			t.Errorf("%s: %v, %v", name, err, fwd.specs)
		}
	}
}

func TestOpenPrintsWhatItWaitsForOnce(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{unreadyWeb(), apiPod(podReady1, corev1.PodPending, false)})
	h.handle.status = forward.Status{State: forward.Reconnecting, Reason: forward.ReasonNoReadyPod}
	<-h.handle.updates
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := h.runCtx(ctx, t, openVerb, svcWeb)
	if err == nil || !strings.HasPrefix(err.Error(), "no pod became ready: 0 of 1 pods ready") {
		t.Fatalf("%v", err)
	}
	if got := strings.Count(h.errOut.String(), "waiting for a ready pod: 0 of 1 ready"); got != 1 {
		t.Fatalf("%d times:\n%s", got, h.errOut.String())
	}
}

func TestOpenAServiceWithSeveralPortsWaitsForAPodLikeOnePort(t *testing.T) {
	two := []corev1.ServicePort{{Name: "a", Port: 1000}, {Name: "b", Port: 2000}}
	h, fwd := resourceHarness(t, nsApps, []runtime.Object{unreadyWeb(two...), apiPod(podReady1, corev1.PodPending, false)})
	h.handle.status = forward.Status{State: forward.Reconnecting, Reason: forward.ReasonNoReadyPod}
	<-h.handle.updates
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := h.runCtx(ctx, t, openVerb, svcWeb)
	if err == nil || !strings.HasPrefix(err.Error(), "no pod became ready: 0 of 1 pods ready: pod api-1 ") || len(fwd.specs) != 1 {
		t.Fatalf("%v, %v", err, fwd.specs)
	}
	if !strings.Contains(h.errOut.String(), "waiting for a ready pod: 0 of 1 ready") {
		t.Fatalf("%q", h.errOut.String())
	}
}
