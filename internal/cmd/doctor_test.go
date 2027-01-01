package cmd

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	authv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

const doctorVerb = "doctor"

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
	for _, target := range []string{"svc/grafana", "Grafana", "grafana"} {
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
	r, err := doctorReport(t, h, "svc/grafana", "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || exitStatus(err) != 1 {
		t.Fatalf("%v", err)
	}
	if r.Loads || r.Cause == nil || r.Cause.Check != diagnose.CheckPods || !strings.Contains(r.Cause.Fix, "kubectl describe pod -n mon") {
		t.Fatalf("%+v", r)
	}
}

func TestDoctorNamesTheRightTheAccountLacks(t *testing.T) {
	h := statusHarness(t, reviews(statusCluster(true)))
	r, err := doctorReport(t, h, "svc/grafana", "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPermissions {
		t.Fatalf("%v %+v", err, r)
	}
	saysRefused(t, r.Cause.Summary, "create pods/portforward in namespace mon")
}

func TestDoctorReportsARefusedReadAsTheCause(t *testing.T) {
	h := statusHarness(t, forbid(statusCluster(true), listVerb, "pods"))
	r, err := doctorReport(t, h, "svc/grafana", "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPermissions {
		t.Fatalf("%v %+v", err, r)
	}
	saysRefused(t, r.Cause.Summary, "list pods in namespace mon")
}

func TestStatusSaysTheRightOnceWhenThePodsAreRefused(t *testing.T) {
	h := statusHarness(t, forbid(statusCluster(true), listVerb, "pods"))
	err := h.run(t, "status", "svc/grafana", "-n", "mon")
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
	r, err := doctorReport(t, h, "svc/grafana", "-n", "mon")
	if !errors.Is(err, errDoesNotLoad) || r.Way != diagnose.WayRoute || r.Cause == nil || r.Cause.Check != diagnose.CheckCertificate {
		t.Fatalf("the test server's certificate is not trusted: %v %+v", err, r)
	}
}

func TestDiagnosisLines(t *testing.T) {
	got := diagnosisLines(diagnose.Report{Entry: "G", Cause: &diagnose.Cause{Check: "pods", Summary: "none", Fix: "start"}, Notes: []string{"n"}})
	want := []string{"G does not load", "pods: none", "fix: start", "note: n"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
}
