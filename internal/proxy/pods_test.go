package proxy

import (
	"context"
	"net/http"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/forward"
)

const podsPrefix = "/api/v1/namespaces/mon/pods/http:"

func readyPod(name string, ready bool) *corev1.Pod {
	status := corev1.ConditionFalse
	if ready {
		status = corev1.ConditionTrue
	}
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNS, Name: name, Labels: map[string]string{"app": "g"}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 3000}}}}},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: status}}},
	}
}

func deployment() *appsv1.Deployment {
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNS, Name: "g"},
		Spec:       appsv1.DeploymentSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "g"}}},
	}
}

func workloadSpec() forward.Spec {
	return forward.Spec{Namespace: testNS, Target: "deploy/g", RemotePort: testPort}
}

func TestADeploymentIsServedThroughOneReadyPodsProxy(t *testing.T) {
	api := newFakeAPI(t, nil)
	h := startProxy(t, api, workloadSpec(), deployment(), readyPod("g-1", true), readyPod("g-0", false))
	if st := h.Status(); st.Pod != "g-1" || st.Via != "proxy" {
		t.Fatalf("%+v", st)
	}
	get(t, h, hostOn("localhost", h), "/x", nil)
	if got := api.only(t); got.Path != podsPrefix+"g-1:3000/proxy/x" {
		t.Fatalf("path %s", got.Path)
	}
}

func TestAPodTargetAndASelectorGoThroughThePodProxyToo(t *testing.T) {
	for _, target := range []string{"pod/g-1", "app=g"} {
		api := newFakeAPI(t, nil)
		spec := workloadSpec()
		spec.Target = target
		h := startProxy(t, api, spec, readyPod("g-1", true))
		get(t, h, hostOn("localhost", h), "/", nil)
		if got := api.only(t); got.Path != podsPrefix+"g-1:3000/proxy/" {
			t.Errorf("%s: path %s", target, got.Path)
		}
	}
}

func TestAWorkloadWithNoReadyPodDoesNotStart(t *testing.T) {
	api := newFakeAPI(t, nil)
	c := &Client{Kubernetes: fake.NewSimpleClientset(deployment(), readyPod("g-0", false)), Config: &rest.Config{Host: api.srv.URL}}
	h, err := c.Start(context.Background(), workloadSpec())
	if err == nil {
		h.Stop()
		t.Fatal("started with no Ready pod")
	}
	if n := len(api.all()); n != 0 {
		t.Fatalf("the API server was asked %d times", n)
	}
}

func TestAPodThatStopsAnsweringIsReplacedOnTheNextRequest(t *testing.T) {
	cs := fake.NewSimpleClientset(deployment(), readyPod("g-1", true))
	api := newFakeAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "g-1") && !strings.HasSuffix(r.URL.Path, "/proxy/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte("page"))
	})
	c := &Client{Kubernetes: cs, Config: &rest.Config{Host: api.srv.URL}}
	h, err := c.Start(context.Background(), workloadSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	host := hostOn("localhost", h)
	if resp, _ := get(t, h, host, "/data", nil); resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("status %d", resp.StatusCode)
	}
	// The pod g-1 is gone and g-2 took its place: the failure made the proxy choose again.
	if err := cs.CoreV1().Pods(testNS).Delete(context.Background(), "g-1", metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := cs.CoreV1().Pods(testNS).Create(context.Background(), readyPod("g-2", true), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if resp, body := get(t, h, host, "/data", nil); resp.StatusCode != http.StatusOK || body != "page" {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	if st := h.Status(); st.Pod != "g-2" {
		t.Fatalf("%+v", st)
	}
}

func TestAPodThatIsStillAnsweringIsKeptWhenAnotherJoins(t *testing.T) {
	cs := fake.NewSimpleClientset(deployment(), readyPod("g-1", true))
	api := newFakeAPI(t, nil)
	c := &Client{Kubernetes: cs, Config: &rest.Config{Host: api.srv.URL}}
	h, err := c.Start(context.Background(), workloadSpec())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Stop)
	if _, err := cs.CoreV1().Pods(testNS).Create(context.Background(), readyPod("g-0", true), metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	get(t, h, hostOn("localhost", h), "/", nil)
	if st := h.Status(); st.Pod != "g-1" {
		t.Fatalf("a second Ready pod moved the proxy: %+v", st)
	}
}

func TestAServiceWhosePodWasChosenByThePersonGoesThroughThatPodsProxy(t *testing.T) {
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Namespace: testNS, Name: "grafana"},
		Spec:       corev1.ServiceSpec{Selector: map[string]string{"app": "g"}, Ports: []corev1.ServicePort{{Name: testPort, Port: 80}}},
	}
	port := int32(3000)
	slice := &discoveryv1.EndpointSlice{
		ObjectMeta:  metav1.ObjectMeta{Namespace: testNS, Name: "s1", Labels: map[string]string{"kubernetes.io/service-name": "grafana"}},
		AddressType: discoveryv1.AddressTypeIPv4,
		Ports:       []discoveryv1.EndpointPort{{Name: ptr(testPort), Port: &port}},
		Endpoints: []discoveryv1.Endpoint{
			{Addresses: []string{"10.0.0.1"}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "g-0", Namespace: testNS}},
			{Addresses: []string{"10.0.0.2"}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "g-1", Namespace: testNS}},
		},
	}
	api := newFakeAPI(t, nil)
	spec := svcSpec()
	spec.Pod = "g-0"
	h := startProxy(t, api, spec, svc, slice, readyPod("g-0", true), readyPod("g-1", true))
	get(t, h, hostOn("localhost", h), "/", nil)
	if got := api.only(t); got.Path != podsPrefix+"g-0:3000/proxy/" {
		t.Fatalf("path %s", got.Path)
	}
}

func ptr[T any](v T) *T { return &v }
