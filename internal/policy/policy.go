// Package policy reads the cluster's label for the deck menu: the ConfigMap kube-public/kubectl-deck-policy, which names
// the cluster and its environment. It is only a label. deck enforces nothing from it: the seatbelt of a production context
// is set in the person's own settings, and access is RBAC.
package policy

import (
	"context"
	"fmt"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/yaml"

	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The ConfigMap deck reads, and the key in it.
const (
	Namespace = "kube-public"
	Name      = "kubectl-deck-policy"
	Key       = "policy.yaml"
)

// Version is the one version of the policy document deck reads.
const Version = 1

// keyCluster is the key of the document that holds the label.
const keyCluster = "cluster"

// MaxValue is the most characters a value of the label has.
const MaxValue = 64

// Label is what the cluster says it is. The zero value says nothing.
type Label struct {
	DisplayName string
	Environment string
	// Note says why there is no label, when that is worth saying, or what in the document was ignored.
	Note string
}

// Words are the label as one line, such as "prod-eu-west (PCI)", or "" when there is none.
func (l Label) Words() string {
	switch {
	case l.DisplayName == "":
		return l.Environment
	case l.Environment == "":
		return l.DisplayName
	}
	return l.DisplayName + " (" + l.Environment + ")"
}

// Read reads the label with the person's own credentials. A ConfigMap that is not there or may not be read is no label;
// any other failure is no label with a note.
func Read(ctx context.Context, client kube.Client) Label {
	if client == nil {
		return Label{}
	}
	cm, err := client.CoreV1().ConfigMaps(Namespace).Get(ctx, Name, metav1.GetOptions{})
	switch {
	case apierrors.IsNotFound(err) || apierrors.IsForbidden(err):
		return Label{}
	case err != nil:
		_, words := kubeerr.Explain(err)
		return Label{Note: "the cluster's policy label was not read: " + sanitize.Line(words)}
	}
	return Parse(cm.Data[Key])
}

// document is the policy document; unknown keys are found apart from it.
type document struct {
	Version int `json:"version"`
	Cluster struct {
		DisplayName string `json:"displayName"`
		Environment string `json:"environment"`
	} `json:"cluster"`
}

// Parse reads the policy document. One that is not version 1 or not YAML gives no label and a note; unknown keys are
// ignored with one warning.
func Parse(text string) Label {
	var doc document
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(text), &raw); err != nil {
		return Label{Note: "the cluster's policy label is not YAML, so it is ignored"}
	}
	if err := yaml.Unmarshal([]byte(text), &doc); err != nil {
		return Label{Note: "the cluster's policy label has a value of the wrong kind, so it is ignored"}
	}
	if doc.Version != Version {
		return Label{Note: fmt.Sprintf("the cluster's policy label is not version %d, so it is ignored", Version)}
	}
	l := Label{DisplayName: value(doc.Cluster.DisplayName), Environment: value(doc.Cluster.Environment)}
	if unknown := unknownKeys(raw); len(unknown) > 0 {
		l.Note = "unknown keys of the cluster's policy label are ignored: " + value(strings.Join(unknown, ", "))
	}
	return l
}

// value cleans a value for the screen and cuts it to MaxValue characters.
func value(s string) string {
	s = strings.TrimSpace(sanitize.Line(s))
	if r := []rune(s); len(r) > MaxValue {
		return string(r[:MaxValue])
	}
	return s
}

// known are the keys of the document, by the key that holds them.
var known = map[string][]string{"": {"version", keyCluster}, keyCluster: {"displayName", "environment"}}

func unknownKeys(raw map[string]any) []string {
	out := unknownIn("", raw)
	if cluster, ok := raw[keyCluster].(map[string]any); ok {
		out = append(out, unknownIn(keyCluster, cluster)...)
	}
	sort.Strings(out)
	return out
}

func unknownIn(prefix string, m map[string]any) []string {
	var out []string
	for key := range m {
		if !contains(known[prefix], key) {
			out = append(out, strings.TrimPrefix(prefix+"."+key, "."))
		}
	}
	return out
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
