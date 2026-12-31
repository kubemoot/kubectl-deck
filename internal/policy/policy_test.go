package policy

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	clienttesting "k8s.io/client-go/testing"
	"sigs.k8s.io/yaml"
)

const (
	nameProd = "prod-eu-west"
	envPCI   = "PCI"
	words    = "prod-eu-west (PCI)"
)

func configMap(text string) *corev1.ConfigMap {
	return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: Name, Namespace: Namespace}, Data: map[string]string{Key: text}}
}

func TestParse(t *testing.T) {
	long := strings.Repeat("x", MaxValue+10)
	for name, c := range map[string]struct {
		text, words, note string
	}{
		"both":          {"version: 1\ncluster:\n  displayName: prod-eu-west\n  environment: PCI\n", words, ""},
		"name only":     {"version: 1\ncluster:\n  displayName: prod-eu-west\n", nameProd, ""},
		"environment":   {"version: 1\ncluster:\n  environment: PCI\n", envPCI, ""},
		"unknown keys":  {"version: 1\nextra: 1\ncluster:\n  environment: PCI\n  enforce: true\n", envPCI, "cluster.enforce, extra"},
		"other version": {"version: 2\ncluster:\n  environment: PCI\n", "", "not version 1"},
		"not YAML":      {"version: [", "", "not YAML"},
		"wrong kind":    {"version: 1\ncluster: text\n", "", "wrong kind"},
		"empty":         {"", "", "not version 1"},
		"long":          {"version: 1\ncluster:\n  environment: " + long + "\n", long[:MaxValue], ""},
		"escapes":       {"version: 1\ncluster:\n  environment: \"a\\x1b[31mb\\nc\"\n", "", ""},
	} {
		got := Parse(c.text)
		if name == "escapes" {
			if strings.ContainsAny(got.Words(), "\x1b\n") {
				t.Errorf("%s: %q", name, got.Words())
			}
			continue
		}
		if got.Words() != c.words || !strings.Contains(got.Note, c.note) || (c.note == "" && got.Note != "") {
			t.Errorf("%s: %q %q", name, got.Words(), got.Note)
		}
	}
}

func TestReadTreatsNotFoundAndForbiddenAsNoLabel(t *testing.T) {
	res := schema.GroupResource{Resource: "configmaps"}
	for name, c := range map[string]struct {
		err  error
		note bool
	}{
		"not found": {apierrors.NewNotFound(res, Name), false},
		"forbidden": {apierrors.NewForbidden(res, Name, errors.New("no")), false},
		"other":     {apierrors.NewInternalError(errors.New("down")), true},
	} {
		client := fake.NewSimpleClientset()
		client.PrependReactor("get", "configmaps", func(clienttesting.Action) (bool, runtime.Object, error) { return true, nil, c.err })
		got := Read(context.Background(), client)
		if got.Words() != "" || (got.Note != "") != c.note {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := Read(context.Background(), nil); got != (Label{}) {
		t.Errorf("no client: %+v", got)
	}
	client := fake.NewSimpleClientset(configMap("version: 1\ncluster:\n  displayName: prod-eu-west\n  environment: PCI\n"))
	if got := Read(context.Background(), client).Words(); got != words {
		t.Errorf("%q", got)
	}
}

// manifestObjects parses the three documents of the manifest.
func manifestObjects(t *testing.T) (cm corev1.ConfigMap, role rbacv1.Role, binding rbacv1.RoleBinding) {
	t.Helper()
	out, err := Manifest(nameProd, envPCI)
	if err != nil {
		t.Fatal(err)
	}
	docs := strings.Split(string(out), "---\n")
	if len(docs) != 3 {
		t.Fatalf("%s", out)
	}
	for i, into := range []any{&cm, &role, &binding} {
		if err := yaml.UnmarshalStrict([]byte(docs[i]), into); err != nil {
			t.Fatalf("%d: %v\n%s", i, err, docs[i])
		}
	}
	return cm, role, binding
}

func TestTheManifestHoldsTheLabel(t *testing.T) {
	cm, _, _ := manifestObjects(t)
	if cm.Name != Name || cm.Namespace != Namespace || Parse(cm.Data[Key]).Words() != words {
		t.Errorf("%+v", cm)
	}
}

func TestTheManifestRoleGetsOnlyTheOneConfigMap(t *testing.T) {
	_, role, _ := manifestObjects(t)
	want := []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"configmaps"}, ResourceNames: []string{Name}, Verbs: []string{"get"}}}
	if role.Name != ReaderName || !reflect.DeepEqual(role.Rules, want) {
		t.Errorf("%+v", role)
	}
}

func TestTheManifestBindsEveryAuthenticatedAccount(t *testing.T) {
	_, _, binding := manifestObjects(t)
	want := []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.GroupKind, Name: everyone}}
	if binding.Name != ReaderName || binding.RoleRef.Name != ReaderName || !reflect.DeepEqual(binding.Subjects, want) {
		t.Errorf("%+v", binding)
	}
}

func TestTheManifestRefusesAValueThatIsTooLongOrNotOneLine(t *testing.T) {
	for _, bad := range []string{strings.Repeat("x", MaxValue+1), "a\nb", "a\x1b[31m"} {
		if _, err := Manifest(bad, ""); err == nil {
			t.Errorf("%q was taken", bad)
		}
		if _, err := Manifest("", bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
}
