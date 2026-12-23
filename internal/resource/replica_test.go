package resource

import (
	"context"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

const (
	podOne = "myapp-1"
	podTwo = "myapp-2"
)

func notReady(p *corev1.Pod) *corev1.Pod {
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionFalse}}
	return p
}

func pending(p *corev1.Pod) *corev1.Pod {
	p.Status.Phase = corev1.PodPending
	return notReady(p)
}

func owned(p *corev1.Pod) *corev1.Pod {
	yes := true
	p.OwnerReferences = []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "rs", UID: "rs-uid", Controller: &yes}}
	return p
}

func appPods() []*corev1.Pod {
	labels := map[string]string{appLabel: appName}
	port := corev1.ContainerPort{Name: "http", ContainerPort: 8080}
	return []*corev1.Pod{owned(readyPod(podOne, labels, port)), owned(notReady(readyPod(podTwo, labels, port))), owned(pending(readyPod("myapp-3", labels, port))),
		readyPod("stranger", map[string]string{appLabel: "x"}, port), readyPod("bare", labels, port)}
}

// fleetClient is the Deployment with its ReplicaSet and pods, a pod of another app, and a bare pod with the same labels.
func fleetClient() *fake.Clientset {
	yes := true
	dep := deployment(corev1.ContainerPort{Name: "http", ContainerPort: 8080})
	dep.UID = "dep-uid"
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "rs", Namespace: nsFoo, UID: "rs-uid", Labels: map[string]string{appLabel: appName},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", UID: dep.UID, Controller: &yes}}}}
	cs := fake.NewSimpleClientset(dep, rs)
	for _, p := range appPods() {
		_, _ = cs.CoreV1().Pods(nsFoo).Create(context.Background(), p, metav1.CreateOptions{})
	}
	return cs
}

func TestBuildWithAPodPinsTheEntryAndWarnsForAPodThatIsNotReady(t *testing.T) {
	cases := []struct{ pod, note string }{{podOne, ""}, {podTwo, "warning: pod myapp-2 is not Ready; forwarding to it as asked"}}
	for _, c := range cases {
		req := request(Deployment, appName)
		req.Pod = c.pod
		plan, err := Build(context.Background(), fleetClient(), req)
		if err != nil || plan.Entry.Pod != c.pod || plan.Note != c.note {
			t.Errorf("%s: %+v %v", c.pod, plan, err)
		}
		if plan.Entry.Target != "app=myapp" {
			t.Errorf("the target stays the workload's, so its lock and stable port are unchanged: %+v", plan.Entry)
		}
	}
}

func TestBuildWithAPodRefusesAPodThatIsPendingOrNotOfTheObject(t *testing.T) {
	cases := map[string]string{"myapp-3": "phase Pending", "stranger": "its pods are myapp-1, myapp-2, myapp-3", "bare": "is not a pod of deploy/myapp", "ghost": "is not a pod of"}
	for pod, want := range cases {
		req := request(Deployment, appName)
		req.Pod = pod
		if _, err := Build(context.Background(), fleetClient(), req); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", pod, err)
		}
	}
}

func TestBuildWithPodOrPickNeedsNoReadyPodAndNoDaemonSetNote(t *testing.T) {
	cs := fake.NewSimpleClientset(deployment(corev1.ContainerPort{Name: "http", ContainerPort: 8080}), notReady(readyPod(podOne, map[string]string{appLabel: appName})))
	if _, err := Build(context.Background(), cs, request(Deployment, appName)); err == nil || !strings.Contains(err.Error(), "no ready pod") {
		t.Fatalf("without a choice a Ready pod is still needed: %v", err)
	}
	req := request(Deployment, appName)
	req.Pick = true
	if _, err := Build(context.Background(), cs, req); err != nil {
		t.Fatalf("a person who picks may pick a pod that is not Ready: %v", err)
	}
}

func TestBuildRefusesPodAndPickForAPodReference(t *testing.T) {
	cs := fleetClient()
	for _, req := range []Request{{Pod: podOne}, {Pick: true}} {
		req.Ref, req.Namespace = Ref{Kind: Pod, Name: podOne}, nsFoo
		if _, err := Build(context.Background(), cs, req); err == nil || !strings.Contains(err.Error(), "already names one pod") {
			t.Errorf("%+v: %v", req, err)
		}
	}
}

func TestCheckPodAnswersWithTheWarningOrTheRefusal(t *testing.T) {
	cs := fleetClient()
	plan, err := Build(context.Background(), cs, request(Deployment, appName))
	if err != nil {
		t.Fatal(err)
	}
	if warn, err := CheckPod(context.Background(), cs, plan.Entry, podOne); warn != "" || err != nil {
		t.Fatalf("%q %v", warn, err)
	}
	e := plan.Entry
	e.RemotePort = "nope"
	if _, err := CheckPod(context.Background(), cs, e, podOne); err == nil || !strings.Contains(err.Error(), `no port "nope"`) {
		t.Fatalf("%v", err)
	}
	e.Target = "pod/" + podOne
	if _, err := CheckPod(context.Background(), cs, e, podOne); err == nil {
		t.Fatal("a pod target has no replicas")
	}
}
