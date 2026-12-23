package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const (
	flagPod   = "--pod"
	flagPick  = "--pick"
	deployAPI = "deploy/api"
	podReady1 = "api-1"
	podLoose2 = "api-2"
	podWait3  = "api-3"
)

// apiPod is a pod of the api Deployment in a phase, ready or not.
func apiPod(name string, phase corev1.PodPhase, ready bool) *corev1.Pod {
	p := appPod(ready)
	p.Name, p.Status.Phase = name, phase
	p.Spec.NodeName = "node-" + name[len(name)-1:]
	p.Status.PodIP = "10.2.0." + name[len(name)-1:]
	p.CreationTimestamp = metav1.NewTime(time.Now().Add(-3 * time.Hour))
	return p
}

// replicaFleet is the api Deployment with a Ready pod, a Running pod that is not Ready, a Pending pod, and a pod of
// another app.
func replicaFleet() []runtime.Object {
	stranger := apiPod("web-1", corev1.PodRunning, true)
	stranger.Labels = map[string]string{"app": "web"}
	return []runtime.Object{apiDeployment(), apiPod(podReady1, corev1.PodRunning, true), apiPod(podLoose2, corev1.PodRunning, false), apiPod(podWait3, corev1.PodPending, false), stranger}
}

// openWithInput runs open with the text on standard input and ends the command once the browser has the address, as
// Ctrl-C would. It says whether the browser was given an address.
func openWithInput(t *testing.T, h *harness, input string, args ...string) error {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.br.after = cancel
	root := newRoot(h.app, Streams{In: strings.NewReader(input), Out: h.out, Err: h.errOut})
	root.SetArgs(append([]string{openVerb}, args...))
	return root.ExecuteContext(ctx)
}

func TestOpenWithPodForwardsToThatPodAndWarnsWhenItIsNotReady(t *testing.T) {
	cases := []struct{ pod, warn string }{{podReady1, ""}, {podLoose2, "warning: pod api-2 is not Ready; forwarding to it as asked"}}
	for _, c := range cases {
		h, fwd := resourceHarness(t, nsApps, replicaFleet())
		if err := openWithInput(t, h, "", deployAPI, flagPod, c.pod, "--port", "8080"); err != nil {
			t.Fatalf("%s: %v", c.pod, err)
		}
		if spec := fwd.last(); spec.Pod != c.pod || spec.Target != "app=api" {
			t.Errorf("%s: %+v", c.pod, spec)
		}
		if got := strings.Contains(h.errOut.String(), "warning: pod"); got != (c.warn != "") || (c.warn != "" && !strings.Contains(h.errOut.String(), c.warn)) {
			t.Errorf("%s: %q", c.pod, h.errOut.String())
		}
	}
}

func TestOpenWithPodRefusesAPodThatIsNotRunningOrNotOfTheWorkload(t *testing.T) {
	cases := []struct{ pod, want string }{
		{podWait3, "pod api-3 is not running (phase Pending), so it cannot be forwarded to"},
		{"web-1", "pod web-1 is not a pod of app=api in namespace apps (its pods are api-1, api-2, api-3)"},
		{"ghost", "is not a pod of"},
	}
	for _, c := range cases {
		h, fwd := resourceHarness(t, nsApps, replicaFleet())
		err := h.run(t, openVerb, deployAPI, flagPod, c.pod, "--port", "8080")
		if err == nil || !strings.Contains(err.Error(), c.want) || len(fwd.specs) != 0 {
			t.Errorf("%s: %v (starts %d)", c.pod, err, len(fwd.specs))
		}
	}
}

func TestOpenWithPodOnAServiceChecksItsEndpoints(t *testing.T) {
	slice := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Name: "web-x", Namespace: nsApps, Labels: map[string]string{"kubernetes.io/service-name": "web"}},
		Ports:      []discoveryv1.EndpointPort{{Name: ptr("http"), Port: ptr(int32(8080))}},
		Endpoints: []discoveryv1.Endpoint{
			{TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: podLoose2}, Conditions: discoveryv1.EndpointConditions{Ready: ptr(false)}},
		},
	}
	svc := webService(nsApps)
	svc.Spec.Selector = map[string]string{"app": "api"}
	objects := append(replicaFleet(), svc, slice)
	h, fwd := resourceHarness(t, nsApps, objects)
	if err := openWithInput(t, h, "", svcWeb, flagPod, podLoose2, "--port", "http"); err != nil {
		t.Fatal(err)
	}
	if spec := fwd.last(); spec.Pod != podLoose2 || spec.Target != svcWeb {
		t.Fatalf("%+v", spec)
	}
	h, _ = resourceHarness(t, nsApps, objects)
	if err := h.run(t, openVerb, svcWeb, flagPod, podReady1, "--port", "http"); err == nil || !strings.Contains(err.Error(), "its pods are api-2") {
		t.Fatalf("api-1 is not behind the Service: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestOpenPickPrintsTheNumberedPodsAndTakesTheNumberTyped(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, replicaFleet())
	h.app.stdinTerminal = func() bool { return true }
	if err := openWithInput(t, h, "2\n", deployAPI, flagPick, "--port", "8080"); err != nil {
		t.Fatal(err)
	}
	if spec := fwd.last(); spec.Pod != podLoose2 {
		t.Fatalf("%+v", spec)
	}
	out := h.out.String()
	for _, want := range []string{"NAME", "READY", "NODE", "RESTARTS", "AGE", "IP", "api-1", "node-1", "10.2.0.2", "3h", "not Ready; can be forwarded to", "phase Pending; cannot be forwarded to"} {
		if !strings.Contains(out, want) {
			t.Errorf("the list lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "web-1") {
		t.Errorf("a pod of another app is listed:\n%s", out)
	}
	if !strings.Contains(h.errOut.String(), "Pod number (1-3): ") || !strings.Contains(h.errOut.String(), "warning: pod api-2 is not Ready") {
		t.Errorf("%q", h.errOut.String())
	}
}

func TestOpenPickWithoutATerminalPrintsTheListAndAsksForPodNeverReadingInput(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, replicaFleet())
	h.app.stdinTerminal = func() bool { return false }
	err := h.run(t, openVerb, deployAPI, flagPick, "--port", "8080")
	if err == nil || !strings.Contains(err.Error(), "pass --pod <name>") || len(fwd.specs) != 0 {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(h.out.String(), "api-1") || strings.Contains(h.errOut.String(), "Pod number") {
		t.Fatalf("out %q err %q", h.out.String(), h.errOut.String())
	}
}

func TestOpenPickRefusesWhatIsNotAPodNumberOrAPodThatCannotBeForwardedTo(t *testing.T) {
	cases := []struct{ input, want string }{
		{"9\n", "is not a number from 1 to 3"},
		{"x\n", `"x" is not a number from 1 to 3`},
		{"", "no pod was chosen"},
		{"3\n", "pod api-3 is not running"},
	}
	for _, c := range cases {
		h, fwd := resourceHarness(t, nsApps, replicaFleet())
		h.app.stdinTerminal = func() bool { return true }
		root := newRoot(h.app, Streams{In: strings.NewReader(c.input), Out: h.out, Err: h.errOut})
		root.SetArgs([]string{openVerb, deployAPI, flagPick, "--port", "8080"})
		if err := root.Execute(); err == nil || !strings.Contains(err.Error(), c.want) || len(fwd.specs) != 0 {
			t.Errorf("%q: %v", c.input, err)
		}
	}
}

func TestOpenPickOfAWorkloadWithNoPodsSaysSo(t *testing.T) {
	h, _ := resourceHarness(t, nsApps, []runtime.Object{apiDeployment()})
	h.app.stdinTerminal = func() bool { return true }
	if err := h.run(t, openVerb, deployAPI, flagPick, "--port", "8080"); err == nil || !strings.Contains(err.Error(), "no pods to choose from") {
		t.Fatalf("%v", err)
	}
}

func TestPodFlagsThatCannotWorkTogetherAreRefusedBeforeTheClusterIsRead(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{deployAPI, flagPod, podReady1, flagPick}, "use one"},
		{[]string{"--favorite", flagPod, podReady1}, "not to --favorite"},
		{[]string{"--favorite", flagPick}, "not to --favorite"},
		{[]string{"pod/api-1", flagPod, podReady1}, "already names one pod"},
		{[]string{"pod/api-1", flagPick}, "already names one pod"},
	}
	for _, c := range cases {
		h, fwd := resourceHarness(t, nsApps, replicaFleet())
		err := h.run(t, append([]string{openVerb}, c.args...)...)
		if err == nil || !strings.Contains(err.Error(), c.want) || len(fwd.specs) != 0 {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}

func TestPodAndPickApplyToAnEntryOfTheMenuThatForwardsAndNotToOtherKinds(t *testing.T) {
	forwarding := entry.Entry{Name: "API", Kind: entry.KindForward, Namespace: nsApps, Target: "app=api", RemotePort: "http"}
	link := entry.Entry{Name: "Docs", Kind: entry.KindURL, URL: "https://docs.example"}
	h, fwd := resourceHarness(t, nsApps, replicaFleet(), forwarding, link)
	if err := openWithInput(t, h, "", "API", flagPod, podLoose2); err != nil {
		t.Fatal(err)
	}
	if spec := fwd.last(); spec.Pod != podLoose2 || spec.Target != "app=api" {
		t.Fatalf("%+v", spec)
	}
	if err := h.run(t, openVerb, "Docs", flagPod, podReady1); err == nil || !strings.Contains(err.Error(), "not one") {
		t.Fatalf("%v", err)
	}
	h, _ = resourceHarness(t, nsApps, replicaFleet(), forwarding)
	if err := h.run(t, openVerb, "API", flagPod, "web-1"); err == nil || !strings.Contains(err.Error(), "is not a pod of") {
		t.Fatalf("%v", err)
	}
}

func TestOpenWithoutPodFlagsStartsNoPinnedForward(t *testing.T) {
	h, fwd := resourceHarness(t, nsApps, replicaFleet())
	if err := openUntilBrowser(t, h, deployAPI, "--port", "8080"); err != nil {
		t.Fatal(err)
	}
	if spec := fwd.last(); spec.Pod != "" {
		t.Fatalf("%+v", spec)
	}
}

func TestAgeTextIsShortAndNeverNegative(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Second: "0s", 5 * time.Second: "5s", 90 * time.Second: "1m", 3 * time.Hour: "3h", 47 * time.Hour: "47h", 72 * time.Hour: "3d",
	}
	for d, want := range cases {
		if got := ageText(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}

func TestWriteReplicasMarksPodsAndCleansTheirText(t *testing.T) {
	var buf bytes.Buffer
	now := time.Now()
	writeReplicas(&buf, []forward.Replica{
		{Name: "a\x1b[2J", Phase: "Running", Ready: true, Created: now},
		{Name: "b", Phase: "Running", Terminating: true, Created: now},
	}, now)
	out := buf.String()
	if strings.Contains(out, "\x1b") || !strings.Contains(out, "being deleted; cannot be forwarded to") || !strings.Contains(out, "1  ") {
		t.Fatalf("%q", out)
	}
}
