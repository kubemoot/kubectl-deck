package resource

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

const webNS = "web"

func svcWith(name, namespace string, ports ...corev1.ServicePort) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace}, Spec: corev1.ServiceSpec{Ports: ports}}
}

func TestOnlyPortsThatLookLikeHTTPMakeARow(t *testing.T) {
	h2c := "kubernetes.io/h2c"
	upper := "HTTPS"
	client := fake.NewClientset(
		svcWith("named", webNS, corev1.ServicePort{Name: "ui", Port: 1234}),
		svcWith("proto", webNS, corev1.ServicePort{Port: 1234, AppProtocol: &upper}),
		svcWith("cluster-h2c", webNS, corev1.ServicePort{Port: 1234, AppProtocol: &h2c}),
		svcWith("named-web-wins", webNS, corev1.ServicePort{Name: "reloader-web", Port: 8080}, corev1.ServicePort{Name: "http-web", Port: 9093}),
		svcWith("numbered", webNS, corev1.ServicePort{Port: 9090}),
		svcWith("second", webNS, corev1.ServicePort{Name: "db", Port: 5432}, corev1.ServicePort{Name: "web", Port: 7000}),
		svcWith("database", webNS, corev1.ServicePort{Name: "postgres", Port: 5432}),
		svcWith("udp", webNS, corev1.ServicePort{Name: "http", Port: 80, Protocol: corev1.ProtocolUDP}),
		svcWith("no-ports", webNS),
		svcWith("elsewhere", "other", corev1.ServicePort{Port: 80}),
		&corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "external", Namespace: webNS},
			Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeExternalName, Ports: []corev1.ServicePort{{Port: 443}}}},
	)
	got, err := HTTPServices(context.Background(), client, webNS, "id")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range got {
		names = append(names, e.Name+":"+string(e.RemotePort))
		if e.Namespace != webNS || e.Cluster != "id" || e.Target != "svc/"+e.Name {
			t.Errorf("%+v", e)
		}
	}
	want := []string{"cluster-h2c:1234", "named:ui", "named-web-wins:http-web", "numbered:9090", "proto:1234", "second:web"}
	if !slices.Equal(names, want) {
		t.Fatalf("%v, want %v", names, want)
	}
}

func TestARefusalToListServicesIsSaidPlainly(t *testing.T) {
	client := fake.NewClientset()
	client.PrependReactor("list", "services", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "services"}, "", errors.New("no"))
	})
	_, err := HTTPServices(context.Background(), client, webNS, "")
	if err == nil || !strings.Contains(err.Error(), "may not list services in namespace web") || !strings.Contains(err.Error(), kubeerr.PermissionsPage) {
		t.Fatalf("%v", err)
	}
}

func TestDeclaresHTTPSaysNoWhenNothingSaysSo(t *testing.T) {
	client := fake.NewClientset()
	for _, c := range []struct {
		target string
		port   entry.PortRef
		want   bool
	}{
		{"app=web", "web", true},
		{"app=web", "80", false},
		{"service/gone", "80", false},
		{"service/gone", "", false},
	} {
		if got := DeclaresHTTP(t.Context(), client, "shop", c.target, c.port); got != c.want {
			t.Errorf("%s:%s = %v", c.target, c.port, got)
		}
	}
}
