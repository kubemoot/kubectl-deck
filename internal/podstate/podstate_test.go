package podstate

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

const (
	nsApps   = "apps"
	svcWeb   = "web"
	appLabel = "app"
	portHTTP = "http"
	podOne   = "web-1"
	podTwo   = "web-2"
	stsUID   = types.UID("sts-uid")
	statusOK = "503"
)

var epoch = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

func boolp(b bool) *bool { return &b }

// webPod is a pod of the web labels with a serving container that has a readiness probe on 8080.
func webPod(name string, ready bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	ctrl := true
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: nsApps, Name: name, Labels: map[string]string{appLabel: svcWeb},
			OwnerReferences: []metav1.OwnerReference{{UID: stsUID, Controller: &ctrl}}},
		Spec: corev1.PodSpec{Containers: []corev1.Container{
			{Name: "sidecar"},
			{Name: "app", Ports: []corev1.ContainerPort{{Name: portHTTP, ContainerPort: 8080}},
				ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt32(8080)}}}},
		}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}},
			ContainerStatuses: []corev1.ContainerStatus{{Name: "app", Started: boolp(ready)}}},
	}
}

func webService() *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: nsApps, Name: svcWeb},
		Spec: corev1.ServiceSpec{Selector: map[string]string{appLabel: svcWeb}, Ports: []corev1.ServicePort{{Name: portHTTP, Port: 80, TargetPort: intstr.FromInt32(8080)}}}}
}

func webSlice(pods map[string]bool) *discoveryv1.EndpointSlice {
	name, port := portHTTP, int32(8080)
	s := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Namespace: nsApps, Name: "web-abc", Labels: map[string]string{"kubernetes.io/service-name": svcWeb}},
		Ports:      []discoveryv1.EndpointPort{{Name: &name, Port: &port}},
	}
	for pod, ready := range pods {
		s.Endpoints = append(s.Endpoints, discoveryv1.Endpoint{Addresses: []string{"10.0.0.1"}, Conditions: discoveryv1.EndpointConditions{Ready: boolp(ready)},
			TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: pod}})
	}
	return s
}

func unhealthy(pod, message string, at time.Time) *corev1.Event {
	return &corev1.Event{
		ObjectMeta:     metav1.ObjectMeta{Namespace: nsApps, Name: fmt.Sprintf("ev-%s-%d", pod, at.Unix())},
		InvolvedObject: corev1.ObjectReference{Kind: "Pod", Name: pod}, Reason: reasonUnhealthy, Message: message,
		LastTimestamp: metav1.NewTime(at),
	}
}

func readSvc(t *testing.T, cs *fake.Clientset) State {
	t.Helper()
	st, err := Read(context.Background(), cs, Source{Namespace: nsApps, Target: "svc/" + svcWeb, Remote: "80"}, epoch)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func mustContain(t *testing.T, got []string, wants ...string) {
	t.Helper()
	all := strings.Join(got, "\n")
	for _, w := range wants {
		if !strings.Contains(all, w) {
			t.Errorf("lacks %q in:\n%s", w, all)
		}
	}
}

func TestProbeTextTellsEachKind(t *testing.T) {
	cases := map[string]*corev1.Probe{
		"GET /healthz :8080 every 10s":  {ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/healthz", Port: intstr.FromInt32(8080)}}},
		"GET /live :web https every 5s": {PeriodSeconds: 5, ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/live", Port: intstr.FromString("web"), Scheme: corev1.URISchemeHTTPS}}},
		"GET / :80 every 10s":           {ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Port: intstr.FromInt32(80)}}},
		"tcp :5432 every 3s":            {PeriodSeconds: 3, ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(5432)}}},
		"exec every 10s":                {ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"cat", "/tmp/ok"}}}},
		"grpc :9090 every 10s":          {ProbeHandler: corev1.ProbeHandler{GRPC: &corev1.GRPCAction{Port: 9090}}},
		"unknown action every 10s":      {},
		"tcp :db every 10s":             {ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromString("db")}}},
		"GET /a :8080 every 10s":        {PeriodSeconds: -1, ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/a", Port: intstr.FromInt32(8080)}}},
	}
	for want, p := range cases {
		if got := probeText(p); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
	if got := probeText(nil); got != none {
		t.Fatalf("a missing probe is %q, got %q", none, got)
	}
	if got := probeText(&corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/x\x1b[2J", Port: intstr.FromInt32(1)}}}); strings.ContainsRune(got, 0x1b) {
		t.Fatalf("an escape sequence survived: %q", got)
	}
}

func TestAServiceShowsItsEndpointCountsAndTheServingContainersProbes(t *testing.T) {
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: true, podTwo: false}), webPod(podOne, true), webPod(podTwo, true))
	st := readSvc(t, cs)
	if st.Endpoints.Ready != 1 || st.Endpoints.Total != 2 || st.PodsTotal != 2 || st.PodsReady != 2 {
		t.Fatalf("%+v", st)
	}
	if st.Container != "app" || st.Readiness != "GET /healthz :8080 every 10s" || st.Startup != none || st.Liveness != none {
		t.Fatalf("the serving container is the one with the port: %+v", st)
	}
	mustContain(t, st.Lines(), "endpoints: 1 of 2 ready", "readiness: GET /healthz :8080 every 10s", "startup: none", "probes of container app", "probe failures: none recorded")
}

func TestANotReadyPodShowsItsReasonStartedAndRestartsWithTheLastEnd(t *testing.T) {
	bad := webPod(podOne, false)
	bad.Status.Conditions[0].Reason, bad.Status.Conditions[0].Message = "ContainersNotReady", "containers with unready status: [app]"
	bad.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", Started: boolp(false), RestartCount: 3,
		LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", FinishedAt: metav1.NewTime(epoch.Add(-2 * time.Hour))}}}}
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: false}), bad)
	st := readSvc(t, cs)
	mustContain(t, st.Lines(), "pod web-1: started no, not ready (ContainersNotReady: containers with unready status: [app]), restarts 3 (last OOMKilled 2h ago)")
	if st.Summary() != "0 of 1 pods ready: pod web-1 ContainersNotReady: containers with unready status: [app]" {
		t.Fatalf("%q", st.Summary())
	}
}

func TestAReadyPodWithNoStartedFlagOrEndSaysUnknown(t *testing.T) {
	p := webPod(podOne, true)
	p.Status.ContainerStatuses = nil
	st := readSvc(t, fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: true}), p))
	mustContain(t, st.Lines(), "pod web-1: started unknown, ready, restarts 0")
	if st.Summary() != "1 of 1 pods ready" {
		t.Fatalf("%q", st.Summary())
	}
}

func TestTheLatestProbeFailureEventIsShownAndOldOnesAndOtherPodsAreNot(t *testing.T) {
	msg := "Readiness probe failed: HTTP probe failed with statuscode: " + statusOK
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: false}), webPod(podOne, false),
		unhealthy(podOne, "Readiness probe failed: older", epoch.Add(-time.Hour)),
		unhealthy(podOne, msg, epoch.Add(-2*time.Minute)),
		unhealthy("other-pod", "Liveness probe failed: elsewhere", epoch.Add(-time.Second)))
	st := readSvc(t, cs)
	if st.Event == nil || st.Event.Message != msg || st.Event.Age != 2*time.Minute {
		t.Fatalf("%+v", st.Event)
	}
	mustContain(t, st.Lines(), "latest probe failure: web-1, 2m ago: "+msg)
	if want := "0 of 1 pods ready: " + msg + " (event 2m ago)"; st.Summary() != want {
		t.Fatalf("%q", st.Summary())
	}
}

func TestAnEventMessageIsOneCleanTruncatedLine(t *testing.T) {
	long := "Readiness probe failed:\n\x1b]0;title\x07 " + strings.Repeat("x", 400)
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: false}), webPod(podOne, false), unhealthy(podOne, long, epoch))
	got := readSvc(t, cs).Event.Message
	if strings.ContainsAny(got, "\n\x1b\x07") || len([]rune(got)) > maxText || !strings.HasSuffix(got, "...") {
		t.Fatalf("%q", got)
	}
}

func TestWithoutTheRightToListEventsThePaneSaysSoInOnePlainLine(t *testing.T) {
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: true}), webPod(podOne, true))
	cs.PrependReactor("list", "events", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "events"}, "", fmt.Errorf("no"))
	})
	st := readSvc(t, cs)
	if !st.EventsDenied || st.EventsFailed {
		t.Fatalf("%+v", st)
	}
	lines := st.Lines()
	if last := lines[len(lines)-1]; !strings.Contains(last, "may not list events in namespace") || !strings.Contains(last, kubeerr.PermissionsPage) {
		t.Fatalf("%q", lines)
	}
}

func TestAFailedEventListIsNotAnError(t *testing.T) {
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: true}), webPod(podOne, true))
	cs.PrependReactor("list", "events", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, fmt.Errorf("the connection dropped")
	})
	st := readSvc(t, cs)
	if !st.EventsFailed || st.EventsDenied {
		t.Fatalf("%+v", st)
	}
	mustContain(t, st.Lines(), "probe events could not be read")
}

func TestManyPodsAreCappedAndTheNotReadyOnesComeFirst(t *testing.T) {
	pods := map[string]bool{}
	objs := []runtime.Object{webService()}
	for i := 0; i < 7; i++ {
		name := fmt.Sprintf("web-%d", i)
		ready := i != 6
		pods[name] = ready
		objs = append(objs, webPod(name, ready))
	}
	objs = append(objs, webSlice(pods))
	st := readSvc(t, fake.NewSimpleClientset(objs...))
	if len(st.Pods) != MaxPods || st.PodsTotal != 7 || st.PodsReady != 6 || st.Pods[0].Name != "web-6" {
		t.Fatalf("%d %d %d %v", len(st.Pods), st.PodsTotal, st.PodsReady, st.Pods[0])
	}
	mustContain(t, st.Lines(), "and 3 more")
}

func TestAWorkloadCountsItsPodsReadyConditionInsteadOfEndpoints(t *testing.T) {
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: nsApps, Name: svcWeb, UID: stsUID},
		Spec: appsv1.StatefulSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{appLabel: svcWeb}}}}
	cs := fake.NewSimpleClientset(sts, webPod(podOne, true), webPod(podTwo, false))
	st, err := Read(context.Background(), cs, Source{Namespace: nsApps, Target: "sts/" + svcWeb, Remote: portHTTP}, epoch)
	if err != nil {
		t.Fatal(err)
	}
	if st.Service || st.PodsReady != 1 || st.PodsTotal != 2 {
		t.Fatalf("%+v", st)
	}
	mustContain(t, st.Lines(), "pods: 1 of 2 ready")
	if got := strings.Join(st.Lines(), "\n"); strings.Contains(got, "endpoints:") {
		t.Fatalf("a workload has no endpoints line:\n%s", got)
	}
}

func TestTheWorkloadOfWinsOverTheSelectorTarget(t *testing.T) {
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: nsApps, Name: svcWeb, UID: stsUID},
		Spec: appsv1.StatefulSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{appLabel: svcWeb}}}}
	cs := fake.NewSimpleClientset(sts, webPod(podOne, true))
	st, err := Read(context.Background(), cs, Source{Namespace: nsApps, Target: "app=web", Of: "sts/" + svcWeb, Remote: portHTTP}, epoch)
	if err != nil || st.PodsTotal != 1 {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestAPodTargetIsItsOwnSinglePod(t *testing.T) {
	cs := fake.NewSimpleClientset(webPod(podOne, false))
	st, err := Read(context.Background(), cs, Source{Namespace: nsApps, Target: "pod/" + podOne, Remote: "8080"}, epoch)
	if err != nil || st.PodsTotal != 1 || st.PodsReady != 0 || st.Service {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := Read(context.Background(), cs, Source{Namespace: nsApps, Target: "pod/gone", Remote: "8080"}, epoch); err == nil {
		t.Fatal("a pod that is gone is an error")
	}
}

func TestAServiceWithNoEndpointsSaysSo(t *testing.T) {
	st := readSvc(t, fake.NewSimpleClientset(webService()))
	if st.Summary() != "0 of 0 pods ready: the Service has no endpoints and no pod matches its selector" || st.PodsTotal != 0 {
		t.Fatalf("%q", st.Summary())
	}
	if got := st.Lines(); got[len(got)-1] != "probe failures: none recorded" {
		t.Fatalf("%q", got)
	}
}

func TestAMissingServiceIsAnError(t *testing.T) {
	if _, err := Read(context.Background(), fake.NewSimpleClientset(), Source{Namespace: nsApps, Target: "svc/none", Remote: "80"}, epoch); err == nil {
		t.Fatal("no Service")
	}
}

func TestAPodTextFromTheClusterIsCleaned(t *testing.T) {
	p := webPod(podOne, false)
	p.Status.Conditions[0].Reason, p.Status.Conditions[0].Message = "Bad\x1b[31mReason", "line one\nline two"
	st := readSvc(t, fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: false}), p))
	if got := strings.Join(st.Lines(), "\n"); strings.ContainsRune(got, 0x1b) || strings.Contains(got, "line one\nline two") {
		t.Fatalf("%q", got)
	}
}

func TestAgoTellsSecondsMinutesHoursAndDays(t *testing.T) {
	cases := map[time.Duration]string{-time.Second: "0s ago", 40 * time.Second: "40s ago", 5 * time.Minute: "5m ago", 3 * time.Hour: "3h ago", 72 * time.Hour: "3d ago"}
	for d, want := range cases {
		if got := ago(d); got != want {
			t.Errorf("%v: got %q want %q", d, got, want)
		}
	}
}

func TestATerminationWithoutAReasonShowsItsExitCode(t *testing.T) {
	got := lastEnd([]corev1.ContainerStatus{{LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 137}}}}, epoch)
	if got != "exit code 137" {
		t.Fatalf("%q", got)
	}
}

func TestEventTimeFallsBackThroughTheEventsTimestamps(t *testing.T) {
	at := epoch.Add(-time.Minute)
	cases := []*corev1.Event{
		{Series: &corev1.EventSeries{LastObservedTime: metav1.NewMicroTime(at)}},
		{EventTime: metav1.NewMicroTime(at)},
		{ObjectMeta: metav1.ObjectMeta{CreationTimestamp: metav1.NewTime(at)}},
	}
	for i, ev := range cases {
		if !eventTime(ev).Equal(at) {
			t.Errorf("case %d: %v", i, eventTime(ev))
		}
	}
}

func TestAWorkloadWithNoPodsSaysNoPodBelongsToIt(t *testing.T) {
	sts := &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: nsApps, Name: svcWeb, UID: stsUID},
		Spec: appsv1.StatefulSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{appLabel: svcWeb}}}}
	st, err := Read(context.Background(), fake.NewSimpleClientset(sts), Source{Namespace: nsApps, Target: "sts/" + svcWeb, Remote: portHTTP}, epoch)
	if err != nil || st.Summary() != "0 of 0 pods ready: no pod belongs to it" {
		t.Fatalf("%q %v", st.Summary(), err)
	}
}

func TestAServiceIsReadOnceAndItsPodsAreNotReadAgain(t *testing.T) {
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: true, podTwo: false}), webPod(podOne, true), webPod(podTwo, false))
	readSvc(t, cs)
	reads := map[string]int{}
	for _, a := range cs.Actions() {
		reads[a.GetVerb()+" "+a.GetResource().Resource]++
	}
	want := map[string]int{"get services": 1, "list endpointslices": 1, "list pods": 1}
	for k, n := range want {
		if reads[k] != n {
			t.Errorf("%s: %d reads, want %d (%v)", k, reads[k], n, reads)
		}
	}
	if reads["get pods"] != 0 {
		t.Errorf("a pod already listed is not read again: %v", reads)
	}
}

func TestEventsAreListedPerShownPodByNameWithALimit(t *testing.T) {
	cs := fake.NewSimpleClientset(webService(), webSlice(map[string]bool{podOne: false, podTwo: false}), webPod(podOne, false), webPod(podTwo, false),
		unhealthy(podTwo, "newer", epoch.Add(-time.Minute)), unhealthy(podOne, "older", epoch.Add(-time.Hour)))
	var selectors []string
	cs.PrependReactor("list", "events", func(a k8stesting.Action) (bool, runtime.Object, error) {
		restrict := a.(k8stesting.ListAction).GetListRestrictions()
		selectors = append(selectors, restrict.Fields.String())
		return false, nil, nil
	})
	st := readSvc(t, cs)
	if len(selectors) != 2 || !strings.Contains(selectors[0], "involvedObject.name="+podOne) || !strings.Contains(selectors[1], "involvedObject.name="+podTwo) {
		t.Fatalf("%q", selectors)
	}
	if st.Event == nil || st.Event.Pod != podTwo {
		t.Fatalf("the newest of the pods wins: %+v", st.Event)
	}
	var limit int64
	for _, a := range cs.Actions() {
		if l, ok := a.(k8stesting.ListActionImpl); ok && l.GetResource().Resource == "events" {
			limit = l.ListOptions.Limit
		}
	}
	if limit != maxEvents {
		t.Fatalf("limit %d", limit)
	}
}

func TestAPodTargetChoosesTheContainerThatExposesTheRemotePort(t *testing.T) {
	p := webPod(podOne, true)
	p.Spec.Containers = []corev1.Container{
		{Name: "metrics", Ports: []corev1.ContainerPort{{Name: "m", ContainerPort: 9090}},
			ReadinessProbe: &corev1.Probe{ProbeHandler: corev1.ProbeHandler{TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(9090)}}}},
		p.Spec.Containers[1],
	}
	st, err := Read(context.Background(), fake.NewSimpleClientset(p), Source{Namespace: nsApps, Target: "pod/" + podOne, Remote: "8080"}, epoch)
	if err != nil || st.Container != "app" || st.Readiness != "GET /healthz :8080 every 10s" {
		t.Fatalf("%+v %v", st, err)
	}
	st, err = Read(context.Background(), fake.NewSimpleClientset(p), Source{Namespace: nsApps, Target: "pod/" + podOne, Remote: "m"}, epoch)
	if err != nil || st.Container != "metrics" {
		t.Fatalf("a named port finds its container too: %+v %v", st, err)
	}
}
