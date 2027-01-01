package cmd

import (
	"context"
	"errors"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/routes"
	"github.com/kubemoot/kubectl-deck/internal/session"
)

const (
	getVerb     = "get"
	monNS       = "mon"
	sliceRes    = "endpointslices"
	servicesRes = "services"
	podsRes     = "pods"
	reviewRes   = "selfsubjectaccessreviews"
)

// routedDoctor runs doctor on a cluster whose Grafana Service has a public route that answers.
func routedDoctor(t *testing.T, client *fake.Clientset, production bool, target string, entries ...entry.Entry) (diagnose.Report, error) {
	t.Helper()
	h := routeHarness(t, client, entries...)
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	if production {
		markProduction(t, h)
	}
	return doctorReport(t, h, target, "-n", monNS)
}

func TestDoctorJudgesEndpointsWhenThePodsAreRefused(t *testing.T) {
	h := statusHarness(t, reviews(forbid(statusCluster(false), listVerb, podsRes), podsRes))
	r, err := doctorReport(t, h, grafanaService, "-n", monNS)
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckEndpoints {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

func TestDoctorTakesAWorkingRouteWhateverMayBeRead(t *testing.T) {
	for name, c := range map[string]struct {
		verb, resource string
		production     bool
		entries        []entry.Entry
	}{
		"listed, no EndpointSlices":             {listVerb, sliceRes, false, sample()[:1]},
		"listed, no EndpointSlices, production": {listVerb, sliceRes, true, sample()[:1]},
		"listed, no Service":                    {getVerb, servicesRes, false, sample()[:1]},
		"listed, no Service, production":        {getVerb, servicesRes, true, sample()[:1]},
		"unlisted, no EndpointSlices":           {listVerb, sliceRes, false, nil},
	} {
		client := reviews(forbid(statusCluster(true), c.verb, c.resource))
		// the test's page server has a certificate nothing trusts, so the route that is judged ends there
		r, _ := routedDoctor(t, client, c.production, grafanaService, c.entries...)
		if r.Way != diagnose.WayRoute || r.Cause == nil || r.Cause.Check != diagnose.CheckCertificate {
			t.Errorf("%s: %+v %+v", name, r, r.Cause)
		}
	}
}

func TestDoctorNamesAnUnlistedServiceTheAccountMayNotGet(t *testing.T) {
	r, err := routedDoctor(t, forbid(statusCluster(true), getVerb, servicesRes), false, grafanaService)
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPermissions {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

func TestDoctorSaysARouteEntrysDeletedBackendIsTheCause(t *testing.T) {
	h := routeHarness(t, statusCluster(true), routeEntry("gone"))
	h.app.publicInspect = answered(t)
	r, err := doctorReport(t, h, "Graphs")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckService {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

// twoPorts is a cluster whose Service lists a metrics port before its web port, and only the web port has an endpoint.
func twoPorts() *fake.Clientset {
	client := statusCluster(true)
	client.PrependReactor(getVerb, servicesRes, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.Service{
			ObjectMeta: metav1.ObjectMeta{Name: "grafana", Namespace: monNS},
			Spec: corev1.ServiceSpec{Selector: map[string]string{"app": "g"}, Ports: []corev1.ServicePort{
				{Name: "metrics", Port: 9090}, {Name: "http", Port: 80},
			}},
		}, nil
	})
	return client
}

func TestDoctorJudgesThePortOpenChooses(t *testing.T) {
	h := routeHarness(t, reviews(twoPorts(), podsRes))
	r, err := doctorReport(t, h, grafanaService, "-n", monNS)
	if err != nil || !r.Loads {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

func TestDoctorGivesOpensErrorForAnObjectWithNoPort(t *testing.T) {
	client := statusCluster(true)
	client.PrependReactor(getVerb, servicesRes, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "grafana", Namespace: monNS}}, nil
	})
	h := routeHarness(t, client)
	if err := h.run(t, doctorVerb, grafanaService, "-n", monNS); err == nil || !strings.Contains(err.Error(), "declares no port") {
		t.Fatalf("%v", err)
	}
}

func TestDoctorDoesNotReadNoAnswerAboutTheProxyAsARefusal(t *testing.T) {
	viaProxy := sample()[0]
	viaProxy.Via = entry.ViaProxy
	client := statusCluster(true)
	client.PrependReactor("create", reviewRes, func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("the server is down")
	})
	h := routeHarness(t, client, viaProxy)
	r, err := doctorReport(t, h, viaProxy.Name)
	if err != nil || !r.Loads || r.Way != diagnose.WayProxy {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

func TestWayOfIsTheChoiceOpenAndDoctorShare(t *testing.T) {
	book := routeBookOf(nil)
	for name, c := range map[string]struct {
		forward, production, taken bool
		why                        string
	}{
		"a route is taken":               {taken: true},
		"--forward forwards":             {forward: true},
		"production takes the route":     {production: true, taken: true},
		"--forward forwards in any case": {forward: true, production: true},
	} {
		h := routeHarness(t, statusCluster(true), sample()[0])
		h.app.publicInspect, h.app.forward = answered(t), c.forward
		m := &session.Menu{}
		find := func() *routes.Book {
			h.app.lookAtRoutes(context.Background(), m, book, sample()[:1])
			return book
		}
		got := wayOf(true, sample()[0], h.app.ask(c.production), find)
		if got.taken != c.taken || got.why != c.why {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
