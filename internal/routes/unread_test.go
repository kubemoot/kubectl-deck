package routes

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func unreadFinder(t *testing.T, fail func(resource, namespace string) error) (*Finder, *fake.Clientset) {
	t.Helper()
	lists := map[schema.GroupVersionResource]string{}
	for _, s := range sources {
		lists[s.gvr] = "List"
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists)
	dyn.PrependReactor("list", "*", func(a k8stesting.Action) (bool, runtime.Object, error) {
		err := fail(a.GetResource().Resource, a.GetNamespace())
		return err != nil, nil, err
	})
	client := fake.NewSimpleClientset()
	return NewFinder(dyn, client), client
}

func refused(resource string) error {
	return apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "", errors.New("no"))
}

var unreadQuery = Query{Namespace: "mon", Service: "grafana"}

func unreadText(f *Finder) string {
	f.Find(context.Background(), unreadQuery)
	var parts []string
	for _, u := range f.Unread(unreadQuery) {
		parts = append(parts, string(u.Kind)+": "+u.Why)
	}
	return strings.Join(parts, "\n")
}

func TestAForbiddenListSaysWhichKindWasNotRead(t *testing.T) {
	f, _ := unreadFinder(t, func(r, _ string) error {
		if r == "httproutes" {
			return refused(r)
		}
		return nil
	})
	got := unreadText(f)
	if !strings.HasPrefix(got, "HTTPRoute: your account may not list httproutes") || strings.Contains(got, "Ingress") {
		t.Fatalf("%q", got)
	}
}

func TestAKindReadOnlyInItsNamespaceSaysSo(t *testing.T) {
	f, _ := unreadFinder(t, func(r, ns string) error {
		if r == "ingresses" && ns == "" {
			return refused(r)
		}
		return nil
	})
	if got := unreadText(f); !strings.HasPrefix(got, "Ingress: read only in namespace mon") {
		t.Fatalf("%q", got)
	}
}

func TestAKindTheClusterDoesNotServeIsNotUnread(t *testing.T) {
	f, _ := unreadFinder(t, func(r, _ string) error {
		if r == "virtualservices" {
			return apierrors.NewNotFound(schema.GroupResource{Resource: r}, "")
		}
		return nil
	})
	if got := unreadText(f); got != "" {
		t.Fatalf("%q", got)
	}
}

func TestAServiceThatCannotBeReadHidesItsLoadBalancer(t *testing.T) {
	f, client := unreadFinder(t, func(string, string) error { return nil })
	client.PrependReactor("get", "services", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, refused("services")
	})
	if got := unreadText(f); !strings.HasPrefix(got, "LoadBalancer: ") {
		t.Fatalf("%q", got)
	}
}

func TestAFinderWithNoClientSaysEveryListedKindIsUnread(t *testing.T) {
	got := unreadText(NewFinder(nil, nil))
	for _, want := range []string{"HTTPRoute: ", "Ingress: ", "VirtualService: "} {
		if !strings.Contains(got, want) {
			t.Errorf("%q lacks %q", got, want)
		}
	}
}
