package forward

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestServiceStateCountsReadyServingAndTerminating(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 3000,
		endpoint{pod: "a", ready: yes()},
		endpoint{pod: "b"},
		endpoint{pod: "c", ready: no()},
		endpoint{pod: "d", ready: no(), term: yes()},
	))
	got, _, err := ServiceState(context.Background(), cs, ns, svcName, "80")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Endpoints{Total: 4, Ready: 2, Serving: 2, Terminating: 1}); got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestServiceStateOfAnUnknownServiceFailsInWords(t *testing.T) {
	if _, _, err := ServiceState(context.Background(), fake.NewSimpleClientset(), ns, svcName, "80"); err == nil {
		t.Fatal("no Service, no count")
	}
}

func TestServiceStateLeavesOutOtherPortsAndOtherNamespaces(t *testing.T) {
	other := slice("s2", "metrics", 9090, endpoint{pod: "m", ready: yes()})
	foreign := slice("s3", "http", 3000, endpoint{pod: "x", ready: yes()})
	foreign.Endpoints[0].TargetRef.Namespace = "elsewhere"
	cs := fake.NewSimpleClientset(service(httpPort()), other, foreign, slice("s1", "http", 3000, endpoint{pod: "a", ready: yes()}))
	got, _, err := ServiceState(context.Background(), cs, ns, svcName, "http")
	if err != nil || got.Total != 1 || got.Ready != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestServiceStateReadsTheServiceAndItsSlicesOnceAndGivesThePodObjects(t *testing.T) {
	svc := service(httpPort())
	svc.Spec.Selector = labelsOf()
	cs := fake.NewSimpleClientset(svc, slice("s1", "http", 3000, endpoint{pod: podB, ready: yes()}, endpoint{pod: podA, ready: no()}),
		phased(podA, corev1.PodRunning, false), phased(podB, corev1.PodRunning, true))
	counts, reps, err := ServiceState(context.Background(), cs, ns, svcName, "80")
	if err != nil || counts.Total != 2 || len(reps) != 2 {
		t.Fatalf("%+v %+v %v", counts, reps, err)
	}
	if first := reps[0]; first.Name != podA || first.Pod == nil || first.Pod.Name != podA || first.Port != 3000 {
		t.Fatalf("%+v", first)
	}
	assertOneReadEach(t, cs)
}

// assertOneReadEach says the fake cluster saw the Service, its slices and the pods read once each, and no pod read alone.
func assertOneReadEach(t *testing.T, cs *fake.Clientset) {
	t.Helper()
	reads := map[string]int{}
	for _, a := range cs.Actions() {
		reads[a.GetVerb()+" "+a.GetResource().Resource]++
	}
	for _, k := range []string{"get services", "list endpointslices", "list pods"} {
		if reads[k] != 1 {
			t.Errorf("%s: %d reads, want one (%v)", k, reads[k], reads)
		}
	}
}
