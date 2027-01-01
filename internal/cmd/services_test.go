package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	listVerb = "list"
	allFlag  = "--" + allServicesFlag
	teamNS   = "team"
	shopWeb  = "storefront"
)

func webServices() *fake.Clientset {
	svc := func(name, namespace string, port int32) *corev1.Service {
		return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
			Spec: corev1.ServiceSpec{Ports: []corev1.ServicePort{{Port: port}}}}
	}
	return fake.NewClientset(svc(shopWeb, teamNS, 80), svc("database", teamNS, 5432), svc("other-web", "other", 8080))
}

// withServices gives every session of the harness a cluster that has the Services.
func (h *harness) withServices(client *fake.Clientset) {
	h.app.newSession = h.sessionWith(h.app.newSession, func(s *session.Session) { s.Pin.Client = client })
}

func TestListAllServicesShowsTheHTTPServicesOfTheNamespace(t *testing.T) {
	h := newHarness(t, sample()...)
	h.withServices(webServices())
	if err := h.run(t, listVerb, allFlag); err != nil {
		t.Fatal(err)
	}
	out := h.out.String()
	if !strings.Contains(out, shopWeb) || !strings.Contains(out, "team/svc/storefront :80") || strings.Contains(out, "database") ||
		strings.Contains(out, "other-web") || strings.Contains(out, "Grafana") {
		t.Fatalf("%q", out)
	}
}

func TestListAllServicesReadsTheNamespaceOfTheFlag(t *testing.T) {
	h := newHarness(t)
	h.withServices(webServices())
	if err := h.run(t, listVerb, allFlag, "-n", "other", "-o", outputName); err != nil {
		t.Fatal(err)
	}
	if h.out.String() != "other-web\n" {
		t.Fatalf("%q", h.out.String())
	}
}

func TestListAllServicesSaysWhenThereAreNone(t *testing.T) {
	h := newHarness(t)
	h.withServices(fake.NewClientset())
	if err := h.run(t, listVerb, allFlag); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(h.errOut.String(), "no HTTP Services in namespace team") {
		t.Fatal(h.errOut.String())
	}
}

func TestListAllServicesSaysARefusalPlainly(t *testing.T) {
	h := newHarness(t)
	client := fake.NewClientset()
	client.PrependReactor(listVerb, "services", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "services"}, "", errors.New("no"))
	})
	h.withServices(client)
	if err := h.run(t, listVerb, allFlag); err == nil || !strings.Contains(err.Error(), "may not list services in namespace team") {
		t.Fatalf("%v", err)
	}
}

func TestListAllServicesRefusesTheFlagsOfTheMenuList(t *testing.T) {
	for _, flags := range [][]string{{"--forwards"}, {"--all"}, {"--all-contexts"}, {"--page", "x"}, {"--tag", "lab"}} {
		h := newHarness(t)
		err := h.run(t, append([]string{listVerb, allFlag}, flags...)...)
		if err == nil || !strings.Contains(err.Error(), "cannot be combined with "+flags[0]) {
			t.Errorf("%v: %v", flags, err)
		}
	}
}

func TestTheControllerTogglesTheViewOfServices(t *testing.T) {
	h := newHarness(t, sample()...)
	h.withServices(webServices())
	ctx := context.Background()
	s, err := h.app.newSession(ctx, h.errOut)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, err := s.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := &controller{s: s, m: m}
	menuRows := len(c.Rows())
	if c.ServicesNamespace() != teamNS {
		t.Fatal(c.ServicesNamespace())
	}
	if _, err := c.ToggleServices(ctx); err != nil {
		t.Fatal(err)
	}
	assertServiceView(t, c)
	if _, err := c.ToggleServices(ctx); err != nil || c.ShowingServices() || len(c.Rows()) != menuRows {
		t.Fatalf("%v", err)
	}
}

func assertServiceView(t *testing.T, c *controller) {
	t.Helper()
	rows := c.Rows()
	if !c.ShowingServices() || len(rows) != 1 || rows[0].Name != shopWeb {
		t.Fatalf("%+v", rows)
	}
	if c.Tabs() != nil || c.Favorite(0) != "" {
		t.Fatal("the view has no pages")
	}
	if line, err := c.ServiceLine(0, true); err != nil || line != "open svc/storefront -n team --forward" {
		t.Fatalf("%q %v", line, err)
	}
}
