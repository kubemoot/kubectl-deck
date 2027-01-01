package kubeerr

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

const refusedUser = "User \"dev\" "

func forbiddenError(resource string) error {
	return apierrors.NewForbidden(schema.GroupResource{Resource: resource}, "x", errors.New("no"))
}

func TestARefusalIsReadFromWhatTheServerSays(t *testing.T) {
	for text, want := range map[string]string{
		`secrets "g" is forbidden: ` + refusedUser + `cannot get resource "secrets" in API group "" in the namespace "monitoring"`:   "get secrets in namespace monitoring",
		`pods "g-1" is forbidden: ` + refusedUser + `cannot create resource "pods/portforward" in API group "" in the namespace "m"`: "create pods/portforward in namespace m",
		`services is forbidden: ` + refusedUser + `cannot list resource "services" in API group "" at the cluster scope`:             "list services at the cluster scope",
	} {
		r, ok := RefusalOf(errors.New(text), Refusal{Verb: VerbGet, Resource: Pods, Namespace: "other"})
		if !ok || r.Right() != want {
			t.Errorf("%q: %q, %v", text, r.Right(), ok)
		}
	}
}

func TestARefusalWithoutTheServersWordsKeepsWhatWasAskedAndTakesItsResource(t *testing.T) {
	r, ok := RefusalOf(forbiddenError(Pods), Refusal{Verb: VerbList, Resource: Services, Namespace: "m"})
	if !ok || r.Right() != "list pods in namespace m" {
		t.Errorf("%q", r.Right())
	}
	sub, _ := RefusalOf(forbiddenError("serviceaccounts"), Refusal{Verb: VerbCreate, Resource: Tokens, Namespace: "m"})
	if sub.Resource != Tokens {
		t.Errorf("the subresource stays: %q", sub.Resource)
	}
}

func TestAnErrorThatIsNoRefusalHasNone(t *testing.T) {
	for _, err := range []error{nil, errors.New("connection refused")} {
		if _, ok := Refused(err, Refusal{}, "do it"); ok {
			t.Errorf("%v", err)
		}
	}
}

func TestTheWordsNameTheRightWhatFailedAndTheRole(t *testing.T) {
	r := Refusal{Verb: VerbGet, Resource: Secrets, Namespace: "monitoring"}
	got := r.Words("read the login")
	want := "your account may not get secrets in namespace monitoring (Forbidden), so deck cannot read the login. The Role for that right: " + PermissionsPage + "#reading-a-login"
	if got != want {
		t.Errorf("%q", got)
	}
	named := Refusal{Verb: VerbGet, Resource: Namespaces, Name: "kube-system"}
	if named.Right() != "get namespaces kube-system" {
		t.Errorf("%q", named.Right())
	}
	// The server puts a namespace in that namespace; its name says it once.
	named.Namespace = "kube-system"
	if named.Right() != "get namespaces kube-system" {
		t.Errorf("%q", named.Right())
	}
}

func TestEveryRoleLinkIsAHeadingOfThePermissionsPage(t *testing.T) {
	page, err := os.ReadFile("../../docs/permissions.md")
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]bool{}
	for _, line := range strings.Split(string(page), "\n") {
		if title, ok := strings.CutPrefix(line, "## "); ok {
			anchors[strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(title, " ", "-"), "'", ""))] = true
		}
	}
	for _, section := range []string{sectionRoutes, sectionForward, sectionLogin, sectionProxy, sectionReasons, sectionCluster} {
		if !anchors[section] {
			t.Errorf("permissions.md has no section for #%s", section)
		}
	}
}

func TestARefusalIsAnErrorACallerCanRead(t *testing.T) {
	asked := Refusal{Verb: VerbList, Resource: Pods, Namespace: "mon"}
	refused, ok := Denied(apierrors.NewForbidden(schema.GroupResource{Resource: Pods}, "", errors.New("no")), asked, "read the pods")
	var got RefusedError
	if !ok || !errors.As(fmt.Errorf("reading: %w", refused), &got) || got.Refusal != asked || got.Error() != asked.Words("read the pods") {
		t.Fatalf("%v %+v", ok, got)
	}
	if _, ok := Denied(errors.New("connection reset"), asked, "read the pods"); ok {
		t.Fatal("no refusal")
	}
}
