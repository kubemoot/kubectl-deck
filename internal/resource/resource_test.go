package resource

import (
	"context"
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

const (
	nsFoo    = "foo"
	appLabel = "app"
	appName  = "myapp"
)

func TestParseAcceptsEveryKindAliasInAnyCase(t *testing.T) {
	want := map[string]Kind{
		"svc": Service, "service": Service, "services": Service,
		"deploy": Deployment, "deployment": Deployment, "deployments": Deployment,
		"po": Pod, "pod": Pod, "pods": Pod,
	}
	for alias, kind := range want {
		for _, prefix := range []string{alias, strings.ToUpper(alias), strings.ToUpper(alias[:1]) + alias[1:]} {
			ref, err := Parse(prefix + "/web")
			if err != nil || ref.Kind != kind || ref.Name != "web" {
				t.Errorf("%s/web: %+v %v", prefix, ref, err)
			}
		}
	}
}

func TestParseRefusesWhatIsNotAReference(t *testing.T) {
	cases := []struct{ arg, want string }{
		{"grafana", ""},
		{"", ""},
		{"nope/web", "kinds are"},
		{"CI/CD", "kinds are"},
		{"svc/", "names no object"},
		{"pod/", "names no object"},
		{"svc/a/b", "no slash"},
		{"svc//a", "no slash"},
		{"/web", "kinds are"},
	}
	for _, c := range cases {
		_, err := Parse(c.arg)
		if err == nil {
			t.Errorf("%q: want an error", c.arg)
			continue
		}
		if c.want == "" && !errors.Is(err, ErrNotResource) {
			t.Errorf("%q: %v", c.arg, err)
		}
		if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v", c.arg, err)
		}
	}
}

func TestParseKeepsTheNameAfterTheFirstSlashAsTyped(t *testing.T) {
	ref, err := Parse("SVC/My-Web")
	if err != nil || ref.Name != "My-Web" || ref.String() != "svc/My-Web" {
		t.Fatalf("%+v %v", ref, err)
	}
}

func TestChoosePort(t *testing.T) {
	web := Port{Name: "web", Number: 80}
	metrics := Port{Name: "metrics", Number: 9090}
	httpP := Port{Name: "http", Number: 8080}
	https := Port{Name: "https", Number: 8443}
	ui := Port{Name: "ui", Number: 3000}
	bare := Port{Number: 5000}
	cases := []struct {
		name  string
		ports []Port
		asked string
		want  Port
		fail  string
	}{
		{"the only port", []Port{metrics}, "", metrics, ""},
		{"http beats https", []Port{https, metrics, httpP}, "", httpP, ""},
		{"https beats web", []Port{web, https}, "", https, ""},
		{"web beats ui", []Port{ui, web}, "", web, ""},
		{"ui is a web name", []Port{metrics, ui}, "", ui, ""},
		{"http-web is last", []Port{{Name: "http-web", Number: 1}, ui}, "", ui, ""},
		{"a number", []Port{httpP, metrics}, "9090", metrics, ""},
		{"a name", []Port{httpP, metrics}, "metrics", metrics, ""},
		{"a number of an unnamed port", []Port{bare, metrics}, "5000", bare, ""},
		{"several and none web", []Port{metrics, bare}, "", Port{}, "pass --port: metrics (9090), 5000"},
		{"a port that is not there", []Port{httpP}, "81", Port{}, "has no port \"81\"; the ports are http (8080)"},
		{"a name that is not there", []Port{httpP}, "grpc", Port{}, "has no port \"grpc\""},
		{"no ports", nil, "", Port{}, "declares no port"},
		{"a number when nothing is declared", nil, "8080", Port{Number: 8080}, ""},
		{"a name when nothing is declared", nil, "http", Port{}, "pass a port number"},
		{"a number out of range", nil, "70000", Port{}, "pass a port number"},
	}
	for _, c := range cases {
		got, err := ChoosePort(c.ports, c.asked, "Pod x")
		if c.fail != "" {
			if err == nil || !strings.Contains(err.Error(), c.fail) {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %+v %v", c.name, got, err)
		}
	}
}

func TestPortRefUsesTheNameWhenThereIsOne(t *testing.T) {
	if got := (Port{Name: "https", Number: 8080}).ref(); got != "https" {
		t.Fatal(got)
	}
	if got := (Port{Number: 8080}).ref(); got != "8080" {
		t.Fatal(got)
	}
}

func TestValidatePath(t *testing.T) {
	for _, ok := range []string{"/", "/admin", "/a/b?c=d"} {
		if err := ValidatePath(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "admin", "/a\x1b[2J", "/a\nb", "/a\x00", "/a\u202eb"} {
		if err := ValidatePath(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}

func service(ports ...corev1.ServicePort) *corev1.Service {
	return &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: nsFoo}, Spec: corev1.ServiceSpec{Ports: ports}}
}

func readyPod(name string, labels map[string]string, ports ...corev1.ContainerPort) *corev1.Pod {
	return &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: nsFoo, Labels: labels},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Ports: ports}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{
			{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
	}
}

func deployment(ports ...corev1.ContainerPort) *appsv1.Deployment {
	labels := map[string]string{appLabel: appName}
	return &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: appName, Namespace: nsFoo},
		Spec: appsv1.DeploymentSpec{
			Selector: &metav1.LabelSelector{MatchLabels: labels},
			Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "c", Ports: ports}}}},
		},
	}
}

func request(kind Kind, name string) Request {
	return Request{Ref: Ref{Kind: kind, Name: name}, Namespace: nsFoo, Identity: "id"}
}

func TestBuildAServiceForwardsToItsOnlyPort(t *testing.T) {
	cs := fake.NewSimpleClientset(service(corev1.ServicePort{Name: "https", Port: 8080}))
	e, _, err := Build(context.Background(), cs, request(Service, "web"))
	if err != nil {
		t.Fatal(err)
	}
	if e.Target != "svc/web" || e.RemotePort != "https" || e.Path != "/" || e.Namespace != nsFoo || e.Cluster != "id" || e.Kind != "forward" {
		t.Fatalf("%+v", e)
	}
	if e.RemotePort.Scheme() != "https" {
		t.Fatal("the scheme follows the port name")
	}
}

func TestBuildAServiceSkipsUDPAndHonorsPortAndPath(t *testing.T) {
	cs := fake.NewSimpleClientset(service(
		corev1.ServicePort{Name: "dns", Port: 53, Protocol: corev1.ProtocolUDP},
		corev1.ServicePort{Name: "admin", Port: 9000}, corev1.ServicePort{Name: "http", Port: 80}))
	req := request(Service, "web")
	req.Port, req.Path = "9000", "/admin"
	e, _, err := Build(context.Background(), cs, req)
	if err != nil || e.RemotePort != "admin" || e.Path != "/admin" {
		t.Fatalf("%+v %v", e, err)
	}
	req.Port = "53"
	if _, _, err := Build(context.Background(), cs, req); err == nil || !strings.Contains(err.Error(), "has no port") {
		t.Fatalf("a UDP port is not offered: %v", err)
	}
}

func TestBuildRefusesABadPathBeforeReadingTheCluster(t *testing.T) {
	cs := fake.NewSimpleClientset()
	req := request(Service, "web")
	req.Path = "admin"
	if _, _, err := Build(context.Background(), cs, req); err == nil || !strings.Contains(err.Error(), "must start with /") {
		t.Fatal(err)
	}
	if len(cs.Actions()) != 0 {
		t.Fatalf("the cluster was read: %v", cs.Actions())
	}
}

func TestBuildListsThePortsWhenTheChoiceIsOpen(t *testing.T) {
	cs := fake.NewSimpleClientset(service(corev1.ServicePort{Name: "a", Port: 1}, corev1.ServicePort{Name: "b", Port: 2}))
	_, _, err := Build(context.Background(), cs, request(Service, "web"))
	if err == nil || !strings.Contains(err.Error(), "pass --port: a (1), b (2)") {
		t.Fatal(err)
	}
}

func TestBuildADeploymentNeedsAReadyPodAndUsesItsSelector(t *testing.T) {
	port := corev1.ContainerPort{Name: "http", ContainerPort: 8080}
	dep := deployment(port)
	cs := fake.NewSimpleClientset(dep)
	if _, _, err := Build(context.Background(), cs, request(Deployment, appName)); err == nil || !strings.Contains(err.Error(), "no ready pod") {
		t.Fatalf("no pod yet: %v", err)
	}
	pending := readyPod("p0", map[string]string{appLabel: appName})
	pending.Status.Phase = corev1.PodPending
	cs = fake.NewSimpleClientset(dep, pending)
	if _, _, err := Build(context.Background(), cs, request(Deployment, appName)); err == nil || !strings.Contains(err.Error(), "no ready pod") {
		t.Fatalf("a pending pod is not ready: %v", err)
	}
	cs = fake.NewSimpleClientset(dep, readyPod("p1", map[string]string{appLabel: appName}, port))
	e, _, err := Build(context.Background(), cs, request(Deployment, appName))
	if err != nil || e.Target != "app=myapp" || e.RemotePort != "http" {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestBuildADeploymentWithoutASelectorIsRefused(t *testing.T) {
	dep := deployment()
	dep.Spec.Selector = nil
	cs := fake.NewSimpleClientset(dep)
	if _, _, err := Build(context.Background(), cs, request(Deployment, appName)); err == nil || !strings.Contains(err.Error(), "no pod selector") {
		t.Fatal(err)
	}
}

func TestBuildAPodMustBeRunningAndReady(t *testing.T) {
	port := corev1.ContainerPort{ContainerPort: 8080}
	cs := fake.NewSimpleClientset(readyPod("p", nil, port))
	e, _, err := Build(context.Background(), cs, request(Pod, "p"))
	if err != nil || e.Target != "pod/p" || e.RemotePort != "8080" {
		t.Fatalf("%+v %v", e, err)
	}
	notReady := readyPod("q", nil, port)
	notReady.Status.Conditions = nil
	crashed := readyPod("r", nil, port)
	crashed.Status.Phase = corev1.PodFailed
	deleting := readyPod("s", nil, port)
	deleting.DeletionTimestamp = &metav1.Time{}
	cs = fake.NewSimpleClientset(notReady, crashed, deleting)
	for _, name := range []string{"q", "r", "s"} {
		if _, _, err := Build(context.Background(), cs, request(Pod, name)); err == nil || !strings.Contains(err.Error(), "not running and ready") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestBuildSaysNotFoundAndForbiddenInWords(t *testing.T) {
	cs := fake.NewSimpleClientset()
	for kind, resource := range map[Kind]string{Service: "services", Deployment: "deployments", Pod: "pods"} {
		_, _, err := Build(context.Background(), cs, request(kind, "gone"))
		if err == nil || !strings.Contains(err.Error(), string(kind)+" gone in namespace foo was not found") {
			t.Errorf("%s: %v", kind, err)
		}
		denied := fake.NewSimpleClientset()
		denied.PrependReactor("*", "*", func(k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "gone", errors.New("no"))
		})
		_, _, err = Build(context.Background(), denied, request(kind, "gone"))
		if err == nil || !strings.Contains(err.Error(), "cannot get "+resource+" in namespace foo") || !strings.Contains(err.Error(), "Forbidden") {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestBuildNamesTheListVerbWhenListingPodsIsForbidden(t *testing.T) {
	cs := fake.NewSimpleClientset(deployment())
	cs.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "pods"}, "", errors.New("no"))
	})
	_, _, err := Build(context.Background(), cs, request(Deployment, appName))
	if err == nil || !strings.Contains(err.Error(), "cannot list pods in namespace foo") || !strings.Contains(err.Error(), "ask for get and list rights") {
		t.Fatal(err)
	}
}

func TestBuildCleansWhatTheClusterSaysInMessages(t *testing.T) {
	cs := fake.NewSimpleClientset(service(corev1.ServicePort{Name: "a\x1b[2J", Port: 1}, corev1.ServicePort{Name: "b", Port: 2}))
	_, _, err := Build(context.Background(), cs, request(Service, "web"))
	if err == nil || strings.ContainsAny(err.Error(), "\x1b") {
		t.Fatalf("%q", err)
	}
}

func TestContainerPortsListsEachTCPPortOnce(t *testing.T) {
	got := containerPorts([]corev1.Container{
		{Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 80}, {Name: "dns", ContainerPort: 53, Protocol: corev1.ProtocolUDP}}},
		{Ports: []corev1.ContainerPort{{Name: "http", ContainerPort: 80}, {ContainerPort: 81}}},
	})
	if len(got) != 2 || got[0].Number != 80 || got[1].Number != 81 {
		t.Fatalf("%+v", got)
	}
}

func TestDeclaredProtocolComesFromAppProtocolThenFromTheNamePrefix(t *testing.T) {
	cases := []struct {
		port Port
		want string
	}{
		{Port{Name: "tcp-postgres"}, "tcp"},
		{Port{Name: "postgres"}, "postgres"},
		{Port{Name: "grpc-web"}, "grpc"},
		{Port{Name: "HTTP2-api"}, "http2"},
		{Port{Name: "metrics"}, ""},
		{Port{}, ""},
		{Port{Name: "http", AppProtocol: "grpc"}, "grpc"},
		{Port{Name: "web", AppProtocol: "kubernetes.io/h2c"}, "http2"},
		{Port{Name: "tcp-db", AppProtocol: "mysql"}, "mysql"},
		{Port{Name: "http", AppProtocol: "something-new"}, "http"},
	}
	for _, c := range cases {
		if got := c.port.Declared(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.port, got, c.want)
		}
	}
}

func TestBuildReturnsTheDeclaredProtocolOfTheChosenPort(t *testing.T) {
	grpc := "grpc"
	cs := fake.NewSimpleClientset(service(corev1.ServicePort{Name: "api", Port: 9000, AppProtocol: &grpc}))
	_, declared, err := Build(context.Background(), cs, request(Service, "web"))
	if err != nil || declared != "grpc" {
		t.Fatalf("%q %v", declared, err)
	}
	cs = fake.NewSimpleClientset(deployment(corev1.ContainerPort{Name: "tcp-redis", ContainerPort: 6379}), readyPod("p", map[string]string{appLabel: appName}))
	if _, declared, err = Build(context.Background(), cs, request(Deployment, appName)); err != nil || declared != "tcp" {
		t.Fatalf("%q %v", declared, err)
	}
}
