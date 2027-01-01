package cmd

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/diagnose"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// localLink is a link of the person's own settings to this machine.
func localLink(address string) entry.Entry {
	return entry.Entry{Name: "Local", Kind: entry.KindURL, URL: address, Source: entry.SourceFile, Cluster: fakeIdentity}
}

func TestDoctorLooksAtALinkToThisMachine(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	h := newHarness(t, localLink(srv.URL))
	if r, err := doctorReport(t, h, "Local"); err != nil || !r.Loads {
		t.Fatalf("%v %+v", err, r)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	h = newHarness(t, localLink(dead))
	r, err := doctorReport(t, h, "Local")
	if !errors.Is(err, errDoesNotLoad) || r.Cause == nil || r.Cause.Check != diagnose.CheckPage {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

func TestDoctorDoesNotNeedReplicaSetsTheForwardDoesNotRead(t *testing.T) {
	h := statusHarness(t, reviews(forbid(deploymentCluster(), listVerb, replicaSets), podsRes))
	r, err := doctorReport(t, h, "deploy/grafana", "-n", monNS)
	if err != nil || !r.Loads {
		t.Fatalf("%v %+v %+v", err, r, r.Cause)
	}
}

func TestDoctorTakesTheProxyWhenTheForwardMayNotRead(t *testing.T) {
	viaProxy := sample()[0]
	viaProxy.Via = entry.ViaProxy
	for name, c := range map[string]struct {
		verb, resource string
		entry          entry.Entry
	}{
		"via proxy, no Service":        {getVerb, servicesRes, viaProxy},
		"via proxy, no EndpointSlices": {listVerb, sliceRes, viaProxy},
		"fallback, no EndpointSlices":  {listVerb, sliceRes, sample()[0]},
	} {
		h := routeHarness(t, reviews(forbid(statusCluster(true), c.verb, c.resource), servicesRes), c.entry)
		r, err := doctorReport(t, h, c.entry.Name)
		if err != nil || !r.Loads || r.Way != diagnose.WayProxy {
			t.Errorf("%s: %v %+v %+v", name, err, r, r.Cause)
		}
	}
}

// deploymentCluster is statusCluster with the Deployment whose pod it runs.
func deploymentCluster() *fake.Clientset {
	client := statusCluster(true)
	labels := map[string]string{"app": "g"}
	client.PrependReactor(getVerb, "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, &appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{Name: "grafana", Namespace: monNS, UID: "d"},
			Spec: appsv1.DeploymentSpec{
				Selector: &metav1.LabelSelector{MatchLabels: labels},
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "g", Ports: []corev1.ContainerPort{{ContainerPort: 3000}}}}}},
			},
		}, nil
	})
	return client
}
