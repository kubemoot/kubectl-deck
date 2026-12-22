package discovery

import (
	"reflect"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func ingressWith(rules ...any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"rules": rules}}}
}

func TestIngressRulePathsReadAPathAndItsService(t *testing.T) {
	rule := map[string]any{"host": "a.example.com", "http": map[string]any{"paths": []any{
		map[string]any{"path": "/x", "pathType": "Prefix", "backend": map[string]any{"service": map[string]any{"name": "web"}}},
		map[string]any{"path": "/y"},
		"not a map",
	}}}
	want := []IngressPath{{Service: "web", Type: "Prefix", Path: "/x"}, {Path: "/y"}, {}}
	if got := IngressRulePaths(rule); !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if IngressRuleHost(rule) != "a.example.com" || IngressRuleHost(nil) != "" {
		t.Fatal("host")
	}
	if got := ingressBackends(ingressWith(rule)); !reflect.DeepEqual(got, []string{"/web"}) {
		t.Fatalf("%v", got)
	}
}

func TestSharedReadersTakeMissingAndOddFieldsAsEmpty(t *testing.T) {
	if len(IngressRules(&unstructured.Unstructured{Object: map[string]any{}})) != 0 || IngressBackendService(5) != "" {
		t.Fatal("empty object")
	}
	if len(RouteHostnames(&unstructured.Unstructured{Object: map[string]any{}})) != 0 {
		t.Fatal("no hostnames")
	}
	u := &unstructured.Unstructured{Object: map[string]any{"spec": map[string]any{"hostnames": []any{"a.example.com"}}}}
	if got := RouteHostnames(u); !reflect.DeepEqual(got, []string{"a.example.com"}) {
		t.Fatalf("%v", got)
	}
}
