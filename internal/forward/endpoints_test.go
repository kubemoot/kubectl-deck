package forward

import (
	"context"
	"testing"

	"k8s.io/client-go/kubernetes/fake"
)

func TestServiceEndpointsCountsReadyServingAndTerminating(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 3000,
		endpoint{pod: "a", ready: yes()},
		endpoint{pod: "b"},
		endpoint{pod: "c", ready: no()},
		endpoint{pod: "d", ready: no(), term: yes()},
	))
	got, err := ServiceEndpoints(context.Background(), cs, ns, svcName, "80")
	if err != nil {
		t.Fatal(err)
	}
	if want := (Endpoints{Total: 4, Ready: 2, Serving: 2, Terminating: 1}); got != want {
		t.Fatalf("got %+v want %+v", got, want)
	}
}

func TestServiceEndpointsOfAnUnknownServiceFailsInWords(t *testing.T) {
	if _, err := ServiceEndpoints(context.Background(), fake.NewSimpleClientset(), ns, svcName, "80"); err == nil {
		t.Fatal("no Service, no count")
	}
}

func TestServiceEndpointsLeavesOutOtherPortsAndOtherNamespaces(t *testing.T) {
	other := slice("s2", "metrics", 9090, endpoint{pod: "m", ready: yes()})
	foreign := slice("s3", "http", 3000, endpoint{pod: "x", ready: yes()})
	foreign.Endpoints[0].TargetRef.Namespace = "elsewhere"
	cs := fake.NewSimpleClientset(service(httpPort()), other, foreign, slice("s1", "http", 3000, endpoint{pod: "a", ready: yes()}))
	got, err := ServiceEndpoints(context.Background(), cs, ns, svcName, "http")
	if err != nil || got.Total != 1 || got.Ready != 1 {
		t.Fatalf("%+v %v", got, err)
	}
}
