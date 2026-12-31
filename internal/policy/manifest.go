package policy

import (
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// ReaderName is the name of the Role and the RoleBinding that let every authenticated account read the label.
const ReaderName = "kubectl-deck-policy-reader"

// everyone is the group every authenticated account is in.
const everyone = "system:authenticated"

// Manifest is the YAML of the ConfigMap with the label, and the Role and RoleBinding that let any authenticated account
// get it and nothing else. It is for the person to apply; deck applies nothing.
func Manifest(displayName, environment string) ([]byte, error) {
	for _, v := range []string{displayName, environment} {
		if sanitize.Line(v) != v || utf8.RuneCountInString(v) > MaxValue {
			return nil, fmt.Errorf("a value is one line of at most %d characters", MaxValue)
		}
	}
	doc, err := yaml.Marshal(map[string]any{"version": Version, keyCluster: map[string]string{
		"displayName": displayName, "environment": environment}})
	if err != nil {
		return nil, err
	}
	objects := []any{
		&corev1.ConfigMap{
			TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
			ObjectMeta: metav1.ObjectMeta{Name: Name, Namespace: Namespace},
			Data:       map[string]string{Key: string(doc)},
		},
		&rbacv1.Role{
			TypeMeta:   metav1.TypeMeta{APIVersion: rbacv1.SchemeGroupVersion.String(), Kind: "Role"},
			ObjectMeta: metav1.ObjectMeta{Name: ReaderName, Namespace: Namespace},
			Rules: []rbacv1.PolicyRule{{APIGroups: []string{""}, Resources: []string{"configmaps"},
				ResourceNames: []string{Name}, Verbs: []string{"get"}}},
		},
		&rbacv1.RoleBinding{
			TypeMeta:   metav1.TypeMeta{APIVersion: rbacv1.SchemeGroupVersion.String(), Kind: "RoleBinding"},
			ObjectMeta: metav1.ObjectMeta{Name: ReaderName, Namespace: Namespace},
			Subjects:   []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.GroupKind, Name: everyone}},
			RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: ReaderName},
		},
	}
	return documents(objects)
}

// documents writes the objects as one YAML stream.
func documents(objects []any) ([]byte, error) {
	var out bytes.Buffer
	for i, o := range objects {
		data, err := yaml.Marshal(o)
		if err != nil {
			return nil, errors.New("the manifest could not be written: " + err.Error())
		}
		if i > 0 {
			out.WriteString("---\n")
		}
		out.Write(data)
	}
	return out.Bytes(), nil
}
