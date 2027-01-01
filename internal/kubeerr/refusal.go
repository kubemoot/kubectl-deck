package kubeerr

import (
	"errors"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// PermissionsPage is the page of the documentation that holds a Role for every right deck uses.
const PermissionsPage = "https://kubemoot.github.io/kubectl-deck/docs/permissions/"

// The sections of PermissionsPage that hold the Roles.
const (
	sectionRoutes  = "a-role-for-opening-routes-only"
	sectionForward = "forwarding-without-credentials"
	sectionLogin   = "reading-a-login"
	sectionProxy   = "opening-through-the-api-server-proxy"
	sectionReasons = "why-a-pod-is-not-ready"
	sectionCluster = "the-kube-system-note"
)

// The resources and verbs a Refusal is written with.
const (
	VerbGet    = "get"
	VerbList   = "list"
	VerbCreate = "create"

	Pods         = "pods"
	Services     = "services"
	Secrets      = "secrets"
	Events       = "events"
	Namespaces   = "namespaces"
	PortForwards = "pods/portforward"
	ServiceProxy = "services/proxy"
	PodProxy     = "pods/proxy"
	Tokens       = "serviceaccounts/token"
)

// roleSections says which section grants a right on a resource; any other is a right of opening routes.
var roleSections = map[string]string{
	Secrets: sectionLogin, Tokens: sectionLogin,
	Pods: sectionForward, PortForwards: sectionForward, "endpointslices": sectionForward, "replicasets": sectionForward,
	"deployments": sectionForward, "statefulsets": sectionForward, "daemonsets": sectionForward,
	ServiceProxy: sectionProxy, PodProxy: sectionProxy,
	Events: sectionReasons, Namespaces: sectionCluster,
}

// Refusal is what the API server refused the account: a verb on a resource, in a namespace or, with none, at the cluster
// scope. Name is set when the right is on one object.
type Refusal struct {
	Verb, Resource, Namespace, Name string
}

// RefusalOf reads the refusal of a Forbidden error. What the server says wins over the fallback, which is what the caller
// asked for. ok is false when the error is not a refusal.
func RefusalOf(err error, fallback Refusal) (Refusal, bool) {
	if !IsForbidden(err) {
		return Refusal{}, false
	}
	r := fallback
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		if d := status.Status().Details; d != nil && d.Kind != "" && !strings.HasPrefix(r.Resource, d.Kind+"/") {
			r.Resource = d.Kind
		}
	}
	return said(r, err.Error()), true
}

// said takes the verb, the resource and the namespace from the words the API server uses:
// cannot list resource "pods" in API group "" in the namespace "x".
func said(r Refusal, text string) Refusal {
	_, rest, found := strings.Cut(text, "cannot ")
	if !found {
		return r
	}
	verb, rest, found := strings.Cut(rest, ` resource "`)
	resource, rest, closed := strings.Cut(rest, `"`)
	if !found || !closed {
		return r
	}
	r.Verb, r.Resource = verb, resource
	if _, named, in := strings.Cut(rest, `in the namespace "`); in {
		r.Namespace, _, _ = strings.Cut(named, `"`)
	} else if strings.Contains(rest, "at the cluster scope") {
		r.Namespace = ""
	}
	return r
}

// Right is the refused right in words: "get secrets in namespace monitoring".
func (r Refusal) Right() string {
	text := r.Verb + " " + r.Resource
	if r.Name != "" {
		text += " " + r.Name
	}
	switch {
	case r.Resource == Namespaces && r.Name != "":
		return text // a namespace is named by itself
	case r.Namespace != "":
		return text + " in namespace " + r.Namespace
	case r.Name != "":
		return text
	}
	return text + " at the cluster scope"
}

// RoleLink is the address of the Role that grants the right.
func (r Refusal) RoleLink() string {
	section, ok := roleSections[r.Resource]
	if !ok {
		section = sectionRoutes
	}
	return PermissionsPage + "#" + section
}

// Words is the one wording of a refusal: the right, what deck could not do without it, and the Role that grants it. It
// starts with a lower-case letter and ends without a full stop, so it reads after a colon. couldNot continues "so deck
// cannot", as "read the pods of Service grafana".
func (r Refusal) Words(couldNot string) string {
	return sanitize.Line("your account may not " + r.Right() + " " + forbiddenWord + ", so deck cannot " + couldNot + ". The Role for that right: " + r.RoleLink())
}

// RefusedError is a refusal as an error: errors.As gives a caller the right that was refused, and its text is Words.
type RefusedError struct {
	Refusal  Refusal
	CouldNot string
}

func (e RefusedError) Error() string { return e.Refusal.Words(e.CouldNot) }

// Denied is the refusal of the error as a RefusedError; ok is false when the error is not one.
func Denied(err error, fallback Refusal, couldNot string) (RefusedError, bool) {
	r, ok := RefusalOf(err, fallback)
	return RefusedError{Refusal: r, CouldNot: couldNot}, ok
}

// Refused is Words for the refusal of the error; ok is false when the error is not one.
func Refused(err error, fallback Refusal, couldNot string) (string, bool) {
	r, ok := RefusalOf(err, fallback)
	if !ok {
		return "", false
	}
	return r.Words(couldNot), true
}

// forbiddenWord marks a refusal in the words of Refusal.Words.
const forbiddenWord = "(Forbidden)"

// SaysForbidden says the error is a refusal, as the API server gives it or as deck words it.
func SaysForbidden(err error) bool {
	return err != nil && (IsForbidden(err) || strings.Contains(err.Error(), forbiddenWord))
}
