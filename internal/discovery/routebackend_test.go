package discovery

import (
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func routeWith(refs ...any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "r", "namespace": "mon"},
		"spec":     map[string]any{"hostnames": []any{"a.example"}, "rules": []any{map[string]any{"backendRefs": refs}}},
	}}
}

func TestARouteEntryNamesItsFirstServiceBackendInItsNamespace(t *testing.T) {
	for want, refs := range map[string][]any{
		"b": {map[string]any{"name": "x", "kind": "Other"}, map[string]any{"name": "a", "namespace": "else"}, map[string]any{"name": "b"}},
		"":  {map[string]any{"name": "a", "namespace": "else"}},
	} {
		e := fromHTTPRoute(routeWith(refs...), nil)
		if e.Backend != want || e.RouteKind != "HTTPRoute" || e.Object != "r" {
			t.Errorf("%q: %+v", want, e)
		}
	}
	ing := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "i", "namespace": "mon"},
		"spec": map[string]any{"rules": []any{map[string]any{"host": "a.example", "http": map[string]any{"paths": []any{
			map[string]any{"backend": map[string]any{"service": map[string]any{"name": "web"}}},
		}}}}},
	}}
	if e := fromIngress(ing, nil); e.Backend != "web" || e.RouteKind != "Ingress" {
		t.Errorf("%+v", e)
	}
}
