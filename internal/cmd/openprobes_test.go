package cmd

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const probeMessage = "Readiness probe failed: HTTP probe failed with statuscode: 503"

// unreadyAPI is the api Deployment whose only pod is Running but not Ready, and the kubelet's Unhealthy event for it.
func unreadyAPI(withEvent bool) []runtime.Object {
	dep := apiDeployment()
	dep.UID = "api-uid"
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "api-rs", Namespace: nsApps, UID: "api-rs-uid", Labels: map[string]string{"app": "api"},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", UID: dep.UID, Controller: ptr(true)}}}}
	objs := []runtime.Object{dep, rs, ownedByRS(apiPod(podReady1, corev1.PodRunning, false))}
	if withEvent {
		objs = append(objs, &corev1.Event{ObjectMeta: metav1.ObjectMeta{Name: "ev", Namespace: nsApps},
			InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: podReady1}, Reason: "Unhealthy", Message: probeMessage,
			LastTimestamp: metav1.NewTime(time.Now().Add(-2 * time.Minute))})
	}
	return objs
}

func TestOpenAnObjectWithNoReadyPodPrintsTheReadinessLine(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, unreadyAPI(true))
	err := h.run(t, openVerb, deployAPI)
	if err == nil || !strings.Contains(err.Error(), "no ready pod") {
		t.Fatalf("the open's own error stands: %v", err)
	}
	if want := "0 of 1 pods ready: " + probeMessage + " (event 2m ago)"; !strings.Contains(h.errOut.String(), want) {
		t.Fatalf("want %q in:\n%s", want, h.errOut.String())
	}
}

func TestTheReadinessLineFallsBackToThePodsOwnReasonWithoutAnEvent(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, unreadyAPI(false))
	_ = h.run(t, openVerb, deployAPI)
	if !strings.Contains(h.errOut.String(), "0 of 1 pods ready: pod api-1 ") {
		t.Fatalf("%s", h.errOut.String())
	}
}

// probeSession is a session whose cluster holds the objects.
func probeSession(t *testing.T, objects []runtime.Object, entries ...entry.Entry) *controller {
	t.Helper()
	h, _ := resourceHarness(t, nsApps, objects, entries...)
	return editController(t, h, func(string) string { return "" })
}

func apiForward() entry.Entry {
	return entry.Entry{Name: "API", Kind: entry.KindForward, Namespace: nsApps, Target: deployAPI, RemotePort: "http"}
}

func TestAFailedForwardOpenSaysWhyNoPodIsReady(t *testing.T) {
	c := probeSession(t, unreadyAPI(true), apiForward())
	var out bytes.Buffer
	explainNotReady(context.Background(), &out, c.s, apiForward(), session.NoReadyPodError{})
	if !strings.Contains(out.String(), "0 of 1 pods ready: "+probeMessage) {
		t.Fatalf("%q", out.String())
	}
}

func TestOtherOpenFailuresGetNoReadinessLine(t *testing.T) {
	c := probeSession(t, unreadyAPI(true), apiForward())
	var out bytes.Buffer
	explainNotReady(context.Background(), &out, c.s, apiForward(), errors.New("another deck holds this forward but its port does not answer"))
	explainNotReady(context.Background(), &out, c.s, apiForward(), nil)
	if out.Len() != 0 {
		t.Fatalf("%q", out.String())
	}
}

func TestTheReadinessLineIsSilentWhenAPodIsReadyTheEntryIsNotAForwardOrTheClusterCannotBeRead(t *testing.T) {
	c := probeSession(t, replicaFleet(), apiForward())
	cases := map[string]entry.Entry{
		"a pod is ready":  apiForward(),
		"not a forward":   {Name: "Docs", Kind: entry.KindURL, URL: "https://example.com"},
		"nothing to read": {Name: "Gone", Kind: entry.KindForward, Namespace: nsApps, Target: "svc/none", RemotePort: "80"},
	}
	for name, e := range cases {
		var out bytes.Buffer
		explainNotReady(context.Background(), &out, c.s, e, session.NoReadyPodError{})
		if out.Len() != 0 {
			t.Errorf("%s: %q", name, out.String())
		}
	}
}

func TestOpenAPodThatIsNotReadyPrintsTheReadinessLineToo(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{apiPod(podReady1, corev1.PodRunning, false)})
	err := h.run(t, openVerb, "pod/"+podReady1)
	if err == nil || !strings.Contains(err.Error(), "not running and ready") {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(h.errOut.String(), "0 of 1 pods ready: pod api-1 ") {
		t.Fatalf("%s", h.errOut.String())
	}
}
