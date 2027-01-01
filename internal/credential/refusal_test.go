package credential

import (
	"context"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	clienttesting "k8s.io/client-go/testing"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

func TestARefusedLoginReadNamesTheRightAndTheRole(t *testing.T) {
	cs := newClient()
	for _, resource := range []string{"secrets", "serviceaccounts"} {
		cs.PrependReactor("*", resource, func(clienttesting.Action) (bool, runtime.Object, error) {
			return true, nil, apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "x", errors.New("no"))
		})
	}
	for right, cred := range map[string]entry.Credential{
		"get secrets g in namespace mon":                     {Source: "secret", Name: "g", Key: "password"},
		"create serviceaccounts/token dash in namespace mon": {Source: "token", ServiceAccount: "dash"},
	} {
		_, err := (Resolver{Client: cs}).Resolve(context.Background(), cred, "mon")
		if err == nil || !strings.Contains(err.Error(), "may not "+right) || !strings.Contains(err.Error(), kubeerr.PermissionsPage) {
			t.Errorf("%s: %v", right, err)
		}
	}
}
