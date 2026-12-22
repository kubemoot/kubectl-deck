package entry

import (
	"errors"
	"strings"
	"testing"
)

func TestParseRefReadsEveryKindAliasInAnyCase(t *testing.T) {
	want := map[string]ResourceKind{
		"svc": ResService, "service": ResService, "services": ResService,
		"deploy": ResDeployment, "deployment": ResDeployment, "deployments": ResDeployment,
		"po": ResPod, "pod": ResPod, "pods": ResPod,
		"rs": ResReplicaSet, "replicaset": ResReplicaSet, "replicasets": ResReplicaSet,
		"sts": ResStatefulSet, "statefulset": ResStatefulSet, "statefulsets": ResStatefulSet,
		"ds": ResDaemonSet, "daemonset": ResDaemonSet, "daemonsets": ResDaemonSet,
	}
	for alias, kind := range want {
		for _, prefix := range []string{alias, strings.ToUpper(alias), strings.ToUpper(alias[:1]) + alias[1:]} {
			ref, err := ParseRef(prefix + "/web")
			if err != nil || ref.Kind != kind || ref.Name != "web" {
				t.Errorf("%s/web: %+v %v", prefix, ref, err)
			}
		}
	}
}

func TestParseRefSeparatesSelectorsFromReferences(t *testing.T) {
	for _, selector := range []string{"app=grafana", "app=a,tier!=b", "example.com/app=x", "svc/x=y", "app in (a,b)", "plain", ""} {
		if _, err := ParseRef(selector); err == nil {
			t.Errorf("%q: want an error", selector)
		}
	}
	if _, err := ParseRef("app=grafana"); !errors.Is(err, ErrNotRef) {
		t.Errorf("a selector is ErrNotRef: %v", err)
	}
}

func TestParseRefRefusesBadReferencesInWords(t *testing.T) {
	cases := map[string]string{
		"cronjob/x": "the kinds are", "/x": "the kinds are", "svc/": "names no object", "pod/": "names no object",
		"svc/a/b": "no slash", "svc//a": "no slash",
	}
	for text, want := range cases {
		if _, err := ParseRef(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}

func TestRefStringIsTheShortTarget(t *testing.T) {
	for in, want := range map[string]string{"Services/a": "svc/a", "DEPLOYMENTS/b": "deploy/b", "po/c": "pod/c", "ReplicaSets/d": "rs/d", "STS/e": "sts/e", "daemonset/f": "ds/f"} {
		ref, err := ParseRef(in)
		if err != nil || ref.String() != want {
			t.Errorf("%s: %q %v", in, ref, err)
		}
	}
}

func TestIsWorkloadIsTheKindsThatRunPodsThroughASelector(t *testing.T) {
	for kind, want := range map[ResourceKind]bool{ResDeployment: true, ResReplicaSet: true, ResStatefulSet: true, ResDaemonSet: true, ResService: false, ResPod: false} {
		if kind.IsWorkload() != want {
			t.Errorf("%s", kind)
		}
	}
}

func TestServiceNameOnlyForAService(t *testing.T) {
	if n, ok := ServiceName("service/grafana"); !ok || n != "grafana" {
		t.Fatal(n, ok)
	}
	for _, not := range []string{"pod/x", "deploy/x", "app=x", ""} {
		if _, ok := ServiceName(not); ok {
			t.Errorf("%q", not)
		}
	}
}

func FuzzParseRefNeverPanicsAndKeepsTheName(f *testing.F) {
	for _, s := range []string{"svc/a", "POD/", "a/b/c", "app=x", "", "/", "deploy/\x00", "service/\u202e"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		ref, err := ParseRef(text)
		if err != nil {
			return
		}
		if ref.Name == "" || strings.ContainsAny(ref.Name, "/=") || !strings.HasSuffix(text, "/"+ref.Name) {
			t.Fatalf("%q parsed to %+v", text, ref)
		}
	})
}
