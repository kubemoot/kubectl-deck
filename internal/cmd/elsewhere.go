package cmd

import (
	"context"
	"errors"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"

	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/resource"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// maxElsewhere is how many other namespaces a "not found" names.
const maxElsewhere = 3

// elsewhereError is a Service that is not in the namespace asked and is in others.
type elsewhereError struct {
	missing resource.NotFoundError
	hint    string
}

func (e elsewhereError) Error() string { return e.missing.Error() + e.hint }

func (e elsewhereError) Unwrap() error { return e.missing }

// withElsewhere adds to a Service's "not found" the namespaces that do have it.
func withElsewhere(ctx context.Context, c kube.Client, err error) error {
	var missing resource.NotFoundError
	if !errors.As(err, &missing) || missing.Kind != resource.Service {
		return err
	}
	if hint := foundIn(ctx, c, missing); hint != "" {
		return elsewhereError{missing: missing, hint: hint}
	}
	return err
}

// foundIn names the namespaces the Service is in, or "" when there is none or the person may not list across them.
func foundIn(ctx context.Context, c kube.Client, missing resource.NotFoundError) string {
	list, err := c.CoreV1().Services(metav1.NamespaceAll).List(ctx, metav1.ListOptions{FieldSelector: fields.OneTermEqualSelector("metadata.name", missing.Name).String()})
	if err != nil {
		return ""
	}
	var found []string
	for i := range list.Items {
		if s := &list.Items[i]; s.Name == missing.Name && s.Namespace != missing.Namespace {
			found = append(found, sanitize.Line(s.Namespace))
		}
	}
	if len(found) == 0 {
		return ""
	}
	slices.Sort(found)
	found = found[:min(len(found), maxElsewhere)]
	return "; found in: " + strings.Join(found, ", ") + " (use -n " + found[0] + ")"
}
