package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

// forbid makes the fake cluster refuse the verb on the resource.
func forbid(client *fake.Clientset, verb, resource string) *fake.Clientset {
	client.PrependReactor(verb, resource, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "", errors.New("no"))
	})
	return client
}

// saysRefused fails the test unless the text names the right and links the Role.
func saysRefused(t *testing.T, text, right string) {
	t.Helper()
	if !strings.Contains(text, "may not "+right) || !strings.Contains(text, kubeerr.PermissionsPage) {
		t.Errorf("want %q and the Role in %q", right, text)
	}
}

func TestStatusNamesTheResourceThatWasRefused(t *testing.T) {
	for verb, resource := range map[string]string{"get": "services", listVerb: "pods"} {
		h := statusHarness(t, forbid(statusCluster(true), verb, resource))
		err := h.run(t, "status", "svc/grafana", "-n", "mon")
		if err == nil {
			t.Fatalf("%s %s: no error", verb, resource)
		}
		saysRefused(t, err.Error(), verb+" "+resource+" in namespace mon")
	}
}

func TestAnnotateNamesTheRightItWasRefused(t *testing.T) {
	h := newHarness(t, sample()...)
	s, err := h.app.newSession(context.Background(), h.errOut)
	if err != nil {
		t.Fatal(err)
	}
	s.Pin.Client = forbid(fake.NewSimpleClientset(), "get", "services")
	_, err = serviceAnnotations(context.Background(), s, "mon", "grafana")
	if err == nil {
		t.Fatal("no error")
	}
	saysRefused(t, err.Error(), "get services in namespace mon")
}

func TestTheDetailPaneNamesThePodsItMayNotList(t *testing.T) {
	c := probeSession(t, unreadyAPI(true), apiForward())
	client, ok := c.s.Current().Client.(*fake.Clientset)
	if !ok {
		t.Fatalf("%T", c.s.Current().Client)
	}
	forbid(client, listVerb, "pods")
	_, err := c.Probes(context.Background(), 0, c.Rows()[0])
	if err == nil {
		t.Fatal("no error")
	}
	saysRefused(t, err.Error(), "list pods in namespace "+nsApps)
}

func TestARefusedContextSwitchNamesTheRight(t *testing.T) {
	refused := apierrors.NewForbidden(schema.GroupResource{Resource: "services"}, "", errors.New("no"))
	got := switchFailure("staging", "prod", refused).Error()
	saysRefused(t, got, "list services at the cluster scope")
	if !strings.Contains(got, "Still on prod.") {
		t.Error(got)
	}
}
