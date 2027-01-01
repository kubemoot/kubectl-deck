package cluster

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

func TestTheIdentityNoteNamesTheRightThatWasRefused(t *testing.T) {
	cs := fake.NewSimpleClientset()
	cs.PrependReactor("get", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: "namespaces"}, systemNamespace, errors.New("no"))
	})
	identity, note := Identify(context.Background(), cs, "https://api")
	if identity != "https://api" {
		t.Fatalf("%q", identity)
	}
	for _, want := range []string{"may not get namespaces kube-system", "API server address alone", kubeerr.PermissionsPage + "#the-kube-system-note"} {
		if !strings.Contains(note, want) {
			t.Errorf("lacks %q: %s", want, note)
		}
	}
}
