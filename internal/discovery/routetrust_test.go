package discovery

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func trustedRoute() *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{"metadata": map[string]any{"name": "r", "namespace": "mon"}, "spec": map[string]any{}}}
	acceptRoute(u)
	return u
}

// parentOf is the first parent of the route's status, for a test to change.
func parentOf(u *unstructured.Unstructured) map[string]any {
	parents, _, _ := unstructured.NestedFieldNoCopy(u.Object, "status", "parents")
	p, _ := parents.([]any)[0].(map[string]any)
	return p
}

func firstCondition(u *unstructured.Unstructured) map[string]any {
	c, _ := parentOf(u)["conditions"].([]any)[0].(map[string]any)
	return c
}

func TestAParentCountsOnlyWhenItSpeaksOfThisGenerationAndIsNamed(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*unstructured.Unstructured)
		want   bool
	}{
		"as accepted": {func(*unstructured.Unstructured) {}, true},
		"defaults spelled": {func(u *unstructured.Unstructured) {
			parentOf(u)["parentRef"] = map[string]any{"name": "gw", "namespace": "mon", "kind": kindGateway, "group": gatewayGroup}
		}, true},
		"older generation": {func(u *unstructured.Unstructured) { u.SetGeneration(2) }, false},
		"no generation":    {func(u *unstructured.Unstructured) { delete(firstCondition(u), keyObservedAt) }, false},
		"another parent":   {func(u *unstructured.Unstructured) { parentOf(u)["parentRef"] = map[string]any{"name": "mine"} }, false},
		"another section": {func(u *unstructured.Unstructured) {
			parentOf(u)["parentRef"] = map[string]any{"name": "gw", "sectionName": "x"}
		}, false},
		"no parentRef":      {func(u *unstructured.Unstructured) { delete(parentOf(u), "parentRef") }, false},
		"no spec parentRef": {func(u *unstructured.Unstructured) { unstructured.RemoveNestedField(u.Object, "spec", "parentRefs") }, false},
	} {
		u := trustedRoute()
		c.change(u)
		if got := AcceptedByAGateway(u); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// discoverRoute discovers one annotated HTTPRoute of tenant that names mon/grafana, after the change.
func discoverRoute(t *testing.T, annotations map[string]string, change func(*unstructured.Unstructured), grants ...*unstructured.Unstructured) Result {
	t.Helper()
	w := newWorld()
	ann := map[string]string{annEnabled: "true", annName: "Grafana"}
	for k, v := range annotations {
		ann[k] = v
	}
	w.add(kinds[2], "tenant", "r", ann, routeTo("tenant", "grafana", "mon"))
	u, _ := w.objs[0].(*unstructured.Unstructured)
	change(u)
	d := w.build(t)
	for _, g := range grants {
		if _, err := d.Dynamic.Resource(GrantGVRs[0]).Namespace(g.GetNamespace()).Create(context.Background(), g, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	return d.Discover(context.Background(), nil)
}

func TestAnAnnotatedRouteThatDoesNotCountIsADisabledRowThatSaysWhy(t *testing.T) {
	for why, change := range map[string]func(*unstructured.Unstructured){
		WhyNoGrant:     func(*unstructured.Unstructured) {},
		WhyNotAccepted: func(u *unstructured.Unstructured) { unstructured.RemoveNestedField(u.Object, "status") },
	} {
		res := discoverRoute(t, nil, change)
		e := res.Entries[0]
		if len(res.Entries) != 1 || e.URL != "" || !strings.HasSuffix(e.Disabled, why) || e.Name != "Grafana (tenant, not used)" {
			t.Errorf("%s: %+v", why, res.Entries)
		}
	}
}

func TestAnAnnotatedRouteWithAGrantCounts(t *testing.T) {
	grant := &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": GrantGVRs[0].GroupVersion().String(), "kind": "ReferenceGrant",
		"metadata": map[string]any{"name": "g", "namespace": "mon"},
		"spec": map[string]any{
			"from": []any{map[string]any{"group": gatewayGroup, "kind": kindHTTPRoute, "namespace": "tenant"}},
			"to":   []any{map[string]any{"group": "", "kind": kindService}},
		},
	}}
	e := discoverRoute(t, nil, func(*unstructured.Unstructured) {}, grant).Entries[0]
	if e.URL == "" || e.Disabled != "" || e.Name != "Grafana" {
		t.Errorf("%+v", e)
	}
}

func TestAnAnnotationCredentialOfARouteStaysInItsNamespace(t *testing.T) {
	res := discoverRoute(t, map[string]string{annCredential: "secret:mon/grafana-admin/password"}, func(*unstructured.Unstructured) {})
	if c := res.Entries[0].Credential; c != nil {
		t.Errorf("a credential of another namespace was taken: %+v", c)
	}
}

func TestARefusalToListGrantsSaysSo(t *testing.T) {
	refused := apierrors.NewForbidden(schema.GroupResource{Resource: "referencegrants"}, "", errors.New("no"))
	unserved := apierrors.NewNotFound(schema.GroupResource{Resource: "referencegrants"}, "")
	for name, c := range map[string]struct {
		errs []error
		want string
	}{
		"refused":               {[]error{refused, refused}, WhyGrantsRefused},
		"refused then unserved": {[]error{refused, unserved}, WhyGrantsRefused},
		"not served":            {[]error{unserved, unserved}, WhyNoGrant},
		"listed":                {[]error{nil}, WhyNoGrant},
	} {
		calls := 0
		_, err := ListGrants(func(schema.GroupVersionResource) ([]unstructured.Unstructured, error) {
			calls++
			return nil, c.errs[calls-1]
		})
		if got := GrantRefusal(err); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
