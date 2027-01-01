package forward

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

const (
	podA  = "pod-a"
	podB  = "pod-b"
	podC  = "pod-c"
	appKV = "grafana"
)

func labelsOf() map[string]string { return map[string]string{"app": appKV} }

// phased is a pod of the grafana labels in a phase, ready or not.
func phased(name string, phase corev1.PodPhase, ready bool) *corev1.Pod {
	p := readyPod(name, ready, labelsOf(), corev1.ContainerPort{Name: "web", ContainerPort: 3000})
	p.Status.Phase = phase
	p.Status.PodIP = "10.1.0." + name[len(name)-1:]
	p.Spec.NodeName = "node-" + name[len(name)-1:]
	p.Status.ContainerStatuses = []corev1.ContainerStatus{{RestartCount: 2}, {RestartCount: 1}}
	return p
}

// fleet is a Service with a slice naming three pods (ready, not ready, Pending), a fourth pod outside it, and the Deployment.
func fleet() *fake.Clientset {
	svc := service(httpPort())
	svc.Spec.Selector = labelsOf()
	other := readyPod("other", true, map[string]string{"app": "other"})
	dep := deploymentOf(appKV, labelsOf())
	dep.UID = depUID
	bare := phased(podBare, corev1.PodRunning, true)
	foreign := owned(phased(podForeign, corev1.PodRunning, true), "rs-2")
	return fake.NewSimpleClientset(svc, dep, replicaSet("rs-1", depUID), replicaSet("rs-2", "other-dep-uid"),
		slice("s1", "http", 8080, endpoint{podA, yes(), nil}, endpoint{podB, no(), nil}, endpoint{podC, no(), nil}),
		owned(phased(podA, corev1.PodRunning, true), "rs-1"), owned(phased(podB, corev1.PodRunning, false), "rs-1"),
		owned(phased(podC, corev1.PodPending, false), "rs-1"), other, bare, foreign)
}

const (
	depUID     = types.UID("dep-uid")
	podBare    = "bare"
	podForeign = "foreign"
)

func isController() *bool { b := true; return &b }

// replicaSet is a ReplicaSet controlled by the Deployment with the UID.
func replicaSet(name string, deployment types.UID) *appsv1.ReplicaSet {
	return &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, UID: types.UID(name + "-uid"), Labels: labelsOf(),
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", UID: deployment, Controller: isController()}}}}
}

// owned makes the ReplicaSet the controller of the pod.
func owned(p *corev1.Pod, rs string) *corev1.Pod {
	p.OwnerReferences = []metav1.OwnerReference{{Kind: "ReplicaSet", Name: rs, UID: types.UID(rs + "-uid"), Controller: isController()}}
	return p
}

func names(reps []Replica) string {
	var out []string
	for _, r := range reps {
		out = append(out, r.Name)
	}
	return strings.Join(out, ",")
}

func TestReplicasOfAServiceListReadyAndNotReadyPodsBehindItWithTheirDetails(t *testing.T) {
	reps, err := Replicas(context.Background(), fleet(), ns, "svc/"+svcName, "", "http")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(reps); got != "pod-a,pod-b,pod-c" {
		t.Fatalf("the pods behind the Service, sorted, without the pod outside it: %s", got)
	}
	checkReadyReplica(t, reps[0])
	if reps[1].Ready || !reps[1].Forwardable() {
		t.Fatalf("a Running pod that is not Ready can be forwarded to: %+v", reps[1])
	}
	if reps[2].Forwardable() || !strings.Contains(reps[2].Unforwardable(), "Pending") {
		t.Fatalf("a Pending pod cannot: %+v", reps[2])
	}
}

// checkReadyReplica says the replica is the Ready pod of the fleet, with the details a person chooses by.
func checkReadyReplica(t *testing.T, a Replica) {
	t.Helper()
	if !a.Ready || a.Node != "node-a" || a.IP != "10.1.0.a" || a.Restarts != 3 || a.Port != 8080 || !a.PortOK || !a.Forwardable() || a.Unforwardable() != "" {
		t.Fatalf("%+v", a)
	}
}

func TestReplicasOfAServiceWithAnUnknownPortStillListsThePods(t *testing.T) {
	reps, err := Replicas(context.Background(), fleet(), ns, "svc/"+svcName, "", "")
	if err != nil || len(reps) != 3 {
		t.Fatalf("%v %v", reps, err)
	}
	if reps[0].PortOK {
		t.Fatalf("no port was asked for, so none is known: %+v", reps[0])
	}
}

func TestReplicasOfAWorkloadAndOfASelectorFindPodsThroughTheSelector(t *testing.T) {
	for target, want := range map[string]string{"deploy/" + appKV: "pod-a,pod-b,pod-c", "app=" + appKV: "bare,foreign,pod-a,pod-b,pod-c"} {
		reps, err := Replicas(context.Background(), fleet(), ns, target, "", "web")
		if err != nil || names(reps) != want {
			t.Fatalf("%s: %v %v", target, names(reps), err)
		}
		if got := reps[len(reps)-1]; got.Port != 3000 || !got.PortOK {
			t.Fatalf("%s: the named container port resolves per pod: %+v", target, got)
		}
	}
}

func TestAPodBelongsToAWorkloadOnlyThroughItsControllerChainNotItsLabels(t *testing.T) {
	cs := fleet()
	for _, pod := range []string{podBare, podForeign} {
		h := start(t, cs, newFakeBackend(), pinnedSpec("deploy/"+appKV, pod, "web"))
		s := waitFor(t, h, pod, func(s Status) bool { return s.State == Lost })
		if !strings.Contains(s.Reason, "is not a pod of") {
			t.Errorf("%s: %+v", pod, s)
		}
	}
}

func TestAReplicaSetStatefulSetAndDaemonSetOwnTheirPodsDirectly(t *testing.T) {
	sel := &metav1.LabelSelector{MatchLabels: labelsOf()}
	rs := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "r", UID: "r-uid"}, Spec: appsv1.ReplicaSetSpec{Selector: sel}}
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "s", UID: "s-uid"}, Spec: appsv1.StatefulSetSpec{Selector: sel}}
	ds := &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "d", UID: "d-uid"}, Spec: appsv1.DaemonSetSpec{Selector: sel}}
	for target, uid := range map[string]string{"rs/r": "r", "sts/s": "s", "ds/d": "d"} {
		mine := phased(podA, corev1.PodRunning, true)
		mine.OwnerReferences = []metav1.OwnerReference{{UID: types.UID(uid + "-uid"), Controller: isController()}}
		cs := fake.NewSimpleClientset(rs, sts, ds, mine, phased(podBare, corev1.PodRunning, true))
		reps, err := Replicas(context.Background(), cs, ns, target, "", "web")
		if err != nil || names(reps) != podA {
			t.Errorf("%s: %v %v", target, names(reps), err)
		}
	}
}

func TestReplicasRefuseAPodTargetAndAMissingObject(t *testing.T) {
	cs := fleet()
	cases := map[string]string{"pod/pod-a": "no replicas", "deploy/ghost": "was not found", "svc/ghost": "was not found"}
	for target, want := range cases {
		if _, err := Replicas(context.Background(), cs, ns, target, "", "web"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", target, err)
		}
	}
}

func TestReplicaOfADeletingPodIsNotForwardable(t *testing.T) {
	p := phased(podA, corev1.PodRunning, true)
	now := metav1.NewTime(time.Now())
	p.DeletionTimestamp = &now
	reps, err := Replicas(context.Background(), fake.NewSimpleClientset(p), ns, "app="+appKV, "", "web")
	if err != nil || len(reps) != 1 || reps[0].Forwardable() || !strings.Contains(reps[0].Unforwardable(), "deleted") {
		t.Fatalf("%+v %v", reps, err)
	}
}

func pinnedSpec(target, pod, port string) Spec {
	return Spec{Namespace: ns, Target: target, RemotePort: entry.PortRef(port), Pod: pod}
}

func TestAPinnedServiceForwardGoesToTheChosenPodOnItsSlicePort(t *testing.T) {
	be := newFakeBackend()
	h := start(t, fleet(), be, pinnedSpec("svc/"+svcName, podB, "http"))
	s := waitFor(t, h, "up on pod-b", upOn(podB))
	if !strings.Contains(s.Reason, "not Ready") {
		t.Fatalf("a chosen pod that is not Ready is forwarded to with a warning: %+v", s)
	}
	if c := be.Calls(); len(c) != 1 || c[0].Pod != podB || c[0].Remote != 8080 {
		t.Fatalf("%+v", c)
	}
}

func TestAPinnedWorkloadForwardGoesToTheChosenReadyPodWithNoWarning(t *testing.T) {
	h := start(t, fleet(), newFakeBackend(), pinnedSpec("deploy/"+appKV, podA, "web"))
	if s := waitFor(t, h, "up on pod-a", upOn(podA)); s.Reason != "" {
		t.Fatalf("a Ready pod needs no warning: %+v", s)
	}
}

func TestAPinnedForwardIsLostForAPodThatIsPendingOrNotOfTheTarget(t *testing.T) {
	cases := map[string][2]string{
		"Pending":   {podC, "not running"},
		"not of it": {"other", "is not a pod of"},
		"missing":   {"ghost", "is not a pod of"},
	}
	for name, c := range cases {
		h := start(t, fleet(), newFakeBackend(), pinnedSpec("svc/"+svcName, c[0], "http"))
		s := waitFor(t, h, name, func(s Status) bool { return s.State == Lost })
		if !strings.Contains(s.Reason, c[1]) || !strings.Contains(s.Reason, "does not move") {
			t.Errorf("%s: %+v", name, s)
		}
	}
}

func TestAPinnedForwardNeverMovesToAnotherPodWhenItsPodIsDeleted(t *testing.T) {
	cs := fleet()
	be := newFakeBackend()
	h := start(t, cs, be, pinnedSpec("deploy/"+appKV, podA, "web"))
	waitFor(t, h, "up on pod-a", upOn(podA))
	if err := cs.CoreV1().Pods(ns).Delete(context.Background(), podA, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost })
	for _, c := range be.Calls() {
		if c.Pod != podA {
			t.Fatalf("the forward moved to %s: %+v", c.Pod, be.Calls())
		}
	}
}

func TestAPinnedForwardDropsTheNotReadyWarningWhenThePodBecomesReady(t *testing.T) {
	cs := fleet()
	h := start(t, cs, newFakeBackend(), pinnedSpec("deploy/"+appKV, podB, "web"))
	waitFor(t, h, "up with warning", func(s Status) bool { return s.State == Up && strings.Contains(s.Reason, "not Ready") })
	if _, err := cs.CoreV1().Pods(ns).Update(context.Background(), owned(phased(podB, corev1.PodRunning, true), "rs-1"), metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, h, "up with no warning", func(s Status) bool { return s.State == Up && s.Pod == podB && s.Reason == "" })
}

func TestAPinnedForwardWithAPortThePodLacksIsLost(t *testing.T) {
	h := start(t, fleet(), newFakeBackend(), pinnedSpec("deploy/"+appKV, podA, "nope"))
	if s := waitFor(t, h, "lost", func(s Status) bool { return s.State == Lost }); !strings.Contains(s.Reason, "no port") {
		t.Fatalf("%+v", s)
	}
}

func TestPinnedAnswersWithTheChosenPodAndWhetherItIsNotReady(t *testing.T) {
	r := resolver{client: fleet()}
	pk, notReady, err := r.pinned(context.Background(), pinnedSpec("deploy/"+appKV, podB, "web"))
	if err != nil || pk.Pod != podB || pk.Port != 3000 || !notReady {
		t.Fatalf("%+v %v %v", pk, notReady, err)
	}
}

func TestAForbiddenReplicaSetListNamesTheVerbAndResource(t *testing.T) {
	cs := fleet()
	cs.PrependReactor("list", "replicasets", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "replicasets"}, "", errors.New("no"))
	})
	_, err := Replicas(context.Background(), cs, ns, "deploy/"+appKV, "", "web")
	if err == nil || !strings.Contains(err.Error(), "list replicasets") || !strings.Contains(err.Error(), "Forbidden") {
		t.Fatalf("%v", err)
	}
}

func TestTheReplicaSetListIsNarrowedByTheDeploymentsSelector(t *testing.T) {
	cs := fleet()
	var got string
	cs.PrependReactor("list", "replicasets", func(a k8stesting.Action) (bool, runtime.Object, error) {
		got = a.(k8stesting.ListAction).GetListRestrictions().Labels.String()
		return false, nil, nil
	})
	if _, err := Replicas(context.Background(), cs, ns, "deploy/"+appKV, "", "web"); err != nil || got != "app=grafana" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestAServiceKeepsItsEndpointCountsWhenItsPodsAreRefused(t *testing.T) {
	cs := fleet()
	cs.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("no"))
	})
	counts, reps, err := ServiceState(context.Background(), cs, ns, svcName, "http")
	var refused kubeerr.RefusedError
	if !errors.As(err, &refused) || refused.Refusal.Resource != kubeerr.Pods || len(reps) != 0 || counts.Total == 0 {
		t.Fatalf("%+v %v %v", counts, reps, err)
	}
}
