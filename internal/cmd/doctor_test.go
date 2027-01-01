package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	authv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const (
	doctorVerb     = "doctor"
	grafanaService = "svc/grafana"
)

// reviews makes the access reviews of the cluster answer allow for the resources named, and refuse the rest.
func reviews(client *fake.Clientset, allowed ...string) *fake.Clientset {
	client.PrependReactor("create", "selfsubjectaccessreviews", func(a k8stesting.Action) (bool, runtime.Object, error) {
		review, ok := a.(k8stesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		if !ok {
			return false, nil, nil
		}
		for _, r := range allowed {
			review.Status.Allowed = review.Status.Allowed || review.Spec.ResourceAttributes.Resource == r
		}
		return true, review, nil
	})
	return client
}

// doctorReport runs doctor with -o json and gives the report and the error.
func doctorReport(t *testing.T, h *harness, args ...string) (diagnose.Report, error) {
	t.Helper()
	err := h.run(t, append([]string{doctorVerb, "-o", outputJSON}, args...)...)
	var r diagnose.Report
	if jerr := json.Unmarshal(h.out.Bytes(), &r); jerr != nil {
		t.Fatalf("%v: %q (%v)", jerr, h.out, err)
	}
	return r, err
}

func TestDoctorSaysAHealthyServiceShouldLoad(t *testing.T) {
	for _, target := range []string{grafanaService, "Grafana", "grafana"} {
		h := statusHarness(t, reviews(statusCluster(true), "pods"))
		if err := h.run(t, doctorVerb, target, "-n", "mon"); err != nil {
			t.Fatalf("%s: %v %q", target, err, h.out)
		}
		if !strings.Contains(h.out.String(), "should load through the port-forward") {
			t.Errorf("%s: %q", target, h.out)
		}
	}
}

func TestDoctorStopsAtThePodsThatAreNotReady(t *testing.T) {
	h := statusHarness(t, reviews(statusCluster(false), "pods"))
	r, err := doctorReport(t, h, grafanaService, "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || exitStatus(err) != 1 {
		t.Fatalf("%v", err)
	}
	if r.Loads || r.Cause == nil || r.Cause.Check != diagnose.CheckPods || !strings.Contains(r.Cause.Fix, "kubectl describe pod -n mon") {
		t.Fatalf("%+v", r)
	}
}

func TestDoctorNamesTheRightTheAccountLacks(t *testing.T) {
	h := statusHarness(t, reviews(statusCluster(true)))
	r, err := doctorReport(t, h, grafanaService, "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPermissions {
		t.Fatalf("%v %+v", err, r)
	}
	saysRefused(t, r.Cause.Summary, "create pods/portforward in namespace mon")
}

func TestDoctorReportsARefusedReadAsTheCause(t *testing.T) {
	h := statusHarness(t, forbid(statusCluster(true), "get", "services"))
	r, err := doctorReport(t, h, grafanaService, "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPermissions {
		t.Fatalf("%v %+v", err, r)
	}
	saysRefused(t, r.Cause.Summary, "get services in namespace mon")
}

// A Service is forwarded by its EndpointSlices, so pods that may not be read do not stop the open.
func TestDoctorNotesPodsTheForwardDoesNotNeed(t *testing.T) {
	h := statusHarness(t, reviews(forbid(statusCluster(true), listVerb, "pods"), "pods"))
	r, err := doctorReport(t, h, grafanaService, "-n", "mon")
	if err != nil || !r.Loads || len(r.Notes) == 0 {
		t.Fatalf("%v %+v", err, r)
	}
	saysRefused(t, strings.Join(r.Notes, " "), "list pods in namespace mon")
}

func TestDoctorStopsWhenTheForwardMayNotListEndpointSlices(t *testing.T) {
	h := statusHarness(t, reviews(forbid(statusCluster(true), listVerb, "endpointslices"), "pods"))
	r, err := doctorReport(t, h, grafanaService, "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPermissions {
		t.Fatalf("%v %+v", err, r)
	}
	saysRefused(t, r.Cause.Summary, "list endpointslices in namespace mon")
}

func TestARouteEntryOpensWhateverMayBeReadOfItsBackend(t *testing.T) {
	h := routeHarness(t, forbid(statusCluster(true), "get", "services"), routeEntry("grafana"))
	h.app.publicInspect = answered(t)
	r, _ := doctorReport(t, h, "Graphs")
	if r.Cause != nil && r.Cause.Check == diagnose.CheckPermissions {
		t.Fatalf("%+v %+v", r, r.Cause)
	}
	saysRefused(t, strings.Join(r.Notes, " "), "get services in namespace mon")
}

func TestStatusSaysTheRightOnceWhenThePodsAreRefused(t *testing.T) {
	h := statusHarness(t, forbid(statusCluster(true), listVerb, "pods"))
	err := h.run(t, "status", grafanaService, "-n", "mon")
	if err == nil || strings.HasPrefix(err.Error(), "reading ") || strings.Count(err.Error(), "may not") != 1 {
		t.Fatalf("%v", err)
	}
}

func TestDoctorSaysAnEntrysServiceIsMissing(t *testing.T) {
	h := statusHarness(t, fake.NewSimpleClientset())
	r, err := doctorReport(t, h, "Grafana")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckService {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestDoctorRefusals(t *testing.T) {
	command := entry.Entry{Name: "Runs", Kind: entry.KindCommand, Argv: []string{"true"}, Cluster: fakeIdentity}
	for name, c := range map[string]struct {
		args []string
		code int
	}{
		"no such name":      {[]string{doctorVerb, "nothing here"}, 3},
		"no such object":    {[]string{doctorVerb, "svc/none", "-n", "mon"}, 3},
		"a command entry":   {[]string{doctorVerb, "Runs"}, 2},
		"an unknown output": {[]string{doctorVerb, "Grafana", "-o", "yaml"}, 2},
		"no argument":       {[]string{doctorVerb}, 2},
	} {
		h := routeHarness(t, statusCluster(true), append(sample(), command)...)
		if err := h.run(t, c.args...); err == nil || exitStatus(err) != c.code {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDoctorLooksAtALinkOnlyWhenItMay(t *testing.T) {
	h := newHarness(t, sample()...)
	h.app.publicInspect = silent()
	r, err := doctorReport(t, h, "Proxmox")
	if err != nil || !r.Loads || r.Way != diagnose.WayLink || len(r.Notes) == 0 {
		t.Fatalf("a link from an annotation is not probed: %v %+v", err, r)
	}
	h = newHarness(t, sample()...)
	h.app.publicInspect = silent()
	checkAll(t, h)
	r, err = doctorReport(t, h, "Proxmox")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPage {
		t.Fatalf("%v %+v", err, r)
	}
}

func TestDoctorFollowsAPublicRouteAndJudgesItsCertificate(t *testing.T) {
	h := statusHarness(t, reviews(statusCluster(true), "pods"))
	checkAll(t, h)
	h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
	r, err := doctorReport(t, h, grafanaService, "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Way != diagnose.WayRoute || r.Cause == nil || r.Cause.Check != diagnose.CheckCertificate {
		t.Fatalf("the test server's certificate is not trusted: %v %+v", err, r)
	}
}

func TestDoctorTakesTheWayOpenTakes(t *testing.T) {
	viaForward, viaProxy := sample()[0], sample()[0]
	viaForward.Via, viaProxy.Via = entry.ViaForward, entry.ViaProxy
	for name, c := range map[string]struct {
		entry      entry.Entry
		production bool
		way        string
	}{
		"an entry takes its route":          {sample()[0], false, diagnose.WayRoute},
		"via forward still takes the route": {viaForward, false, diagnose.WayRoute},
		"via proxy does not":                {viaProxy, false, diagnose.WayProxy},
		"production refuses the proxy":      {viaProxy, true, diagnose.WayRoute},
	} {
		h := routeHarness(t, reviews(statusCluster(true), "pods", "services"), c.entry)
		checkAll(t, h)
		h.app.routeBook, h.app.publicInspect = routeBookOf, answered(t)
		if c.production {
			markProduction(t, h)
		}
		r, _ := doctorReport(t, h, c.entry.Name)
		if r.Way != c.way {
			t.Errorf("%s: %+v %+v", name, r, r.Cause)
		}
		if c.production && (r.Loads || r.Cause == nil || r.Cause.Check != diagnose.CheckRoute) {
			t.Errorf("%s: open refuses it: %+v %+v", name, r, r.Cause)
		}
	}
}

func TestDoctorJudgesARouteEntryAsTheLinkOpenOpens(t *testing.T) {
	for _, backend := range []string{"grafana", ""} {
		h := routeHarness(t, statusCluster(true), routeEntry(backend))
		h.app.publicInspect = answered(t)
		r, _ := doctorReport(t, h, "Graphs")
		if r.Way != diagnose.WayLink || r.Address != "https://graphs.example" {
			t.Errorf("backend %q: %+v %+v", backend, r, r.Cause)
		}
	}
}

func TestDiagnosisLines(t *testing.T) {
	got := diagnosisLines(diagnose.Report{Entry: "G", Cause: &diagnose.Cause{Check: "pods", Summary: "none", Fix: "start"}, Notes: []string{"n"}})
	want := []string{"G does not load", "pods: none", "fix: start", "note: n"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}

// markProduction marks the harness's context as production, with every link checked.
func markProduction(t *testing.T, h *harness) {
	t.Helper()
	if err := os.WriteFile(h.cfg, []byte(`{"settings":{"checkLinks":"all"},"contexts":{"prod\u001b[2J":{"production":true}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}
