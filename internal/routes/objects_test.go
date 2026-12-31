package routes

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/discovery"
)

// The names the tests share.
const (
	nsMon       = "monitoring"
	svcGrafana  = "grafana"
	hostGrafana = "grafana.example.com"
	urlGrafana  = "https://grafana.example.com"
	fakeVerb    = "list"
)

var listKinds = map[schema.GroupVersionResource]string{
	sources[0].gvr:         "HTTPRouteList",
	sources[1].gvr:         "IngressList",
	sources[2].gvr:         "VirtualServiceList",
	sources[3].gvr:         "VirtualServiceList",
	gvrGateway:             "GatewayList",
	gvrCertificate:         "CertificateList",
	discovery.GrantGVRs[0]: "ReferenceGrantList",
	discovery.GrantGVRs[1]: "ReferenceGrantList",
}

// object builds an unstructured object of a kind and version.
func object(apiVersion, kind, namespace, name string, spec, status map[string]any) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": apiVersion, "kind": kind,
		"metadata": map[string]any{"namespace": namespace, "name": name},
	}}
	if spec != nil {
		u.Object["spec"] = spec
	}
	if status != nil {
		u.Object["status"] = status
	}
	return u
}

func backend(name string) map[string]any {
	return map[string]any{"name": name, "port": int64(80)}
}

// httpRoute is an HTTPRoute whose one rule sends to the Services, with a prefix match when prefix is not empty.
func httpRoute(namespace, name string, hosts []any, prefix string, services ...string) *unstructured.Unstructured {
	refs := make([]any, 0, len(services))
	for _, s := range services {
		refs = append(refs, backend(s))
	}
	rule := map[string]any{"backendRefs": refs}
	if prefix != "" {
		rule["matches"] = []any{map[string]any{"path": map[string]any{"type": "PathPrefix", "value": prefix}}}
	}
	u := object("gateway.networking.k8s.io/v1", "HTTPRoute", namespace, name,
		map[string]any{"hostnames": hosts, "rules": []any{rule}, "parentRefs": []any{map[string]any{"name": "gw"}}}, acceptedStatus(condTrue, condTrue))
	u.SetGeneration(1)
	return u
}

// The condition types of a parent of a route.
const (
	condAccepted = "Accepted"
	condResolved = "ResolvedRefs"
)

// acceptedStatus is the status of an HTTPRoute whose one parent reports these two conditions of its first generation.
func acceptedStatus(accepted, resolved string) map[string]any {
	cond := func(kind, status string) map[string]any {
		return map[string]any{"type": kind, "status": status, "observedGeneration": int64(1)}
	}
	return map[string]any{"parents": []any{map[string]any{"parentRef": map[string]any{"name": "gw"}, "conditions": []any{
		cond(condAccepted, accepted), cond(condResolved, resolved),
	}}}}
}

// ingress is an Ingress with one rule: host and path to the Service, with a tls block for the host when secret is not empty.
func ingress(name, host, path, service, secret string) *unstructured.Unstructured {
	spec := map[string]any{"rules": []any{map[string]any{"host": host, "http": map[string]any{"paths": []any{
		map[string]any{"path": path, "pathType": "Prefix", "backend": map[string]any{"service": map[string]any{"name": service}}},
	}}}}}
	if secret != "" {
		spec["tls"] = []any{map[string]any{"hosts": []any{host}, "secretName": secret}}
	}
	status := map[string]any{"loadBalancer": map[string]any{"ingress": []any{map[string]any{"ip": "10.0.0.5"}}}}
	return object("networking.k8s.io/v1", "Ingress", nsMon, name, spec, status)
}

func virtualService(name string, hosts []any, destination string) *unstructured.Unstructured {
	route := map[string]any{"route": []any{map[string]any{"destination": map[string]any{"host": destination}}}}
	return object("networking.istio.io/v1", "VirtualService", nsMon, name, map[string]any{"hosts": hosts, "http": []any{route}}, nil)
}

func hosts(names ...string) []any {
	out := make([]any, len(names))
	for i, n := range names {
		out[i] = n
	}
	return out
}

func dynamicOf(objs ...runtime.Object) *dynamicfake.FakeDynamicClient {
	return dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), listKinds, objs...)
}

func readyEndpoints(ready ...bool) []discoveryv1.Endpoint {
	out := make([]discoveryv1.Endpoint, len(ready))
	for i := range ready {
		out[i] = discoveryv1.Endpoint{Conditions: discoveryv1.EndpointConditions{Ready: &ready[i]}}
	}
	return out
}

func slice(namespace, service string, ready ...bool) *discoveryv1.EndpointSlice {
	return &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: service + "-abc", Labels: map[string]string{labelServiceFor: service}},
		Endpoints:  readyEndpoints(ready...),
	}
}

func service(kind corev1.ServiceType, ports ...corev1.ServicePort) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: nsMon, Name: svcGrafana}, Spec: corev1.ServiceSpec{Type: kind, Ports: ports}}
}

func query() Query { return Query{Namespace: nsMon, Service: svcGrafana} }

// denyList makes every list of the resource fail with the error, as a cluster without the CRD or a person without the right does.
func denyList(c *dynamicfake.FakeDynamicClient, resource string, err error) {
	c.PrependReactor(fakeVerb, resource, func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, err })
}

func forbidden(resource string) error {
	return apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "", context.Canceled)
}

func finder(t *testing.T, dyn *dynamicfake.FakeDynamicClient, objs ...runtime.Object) *Finder {
	t.Helper()
	return NewFinder(dyn, kubefake.NewSimpleClientset(objs...))
}
