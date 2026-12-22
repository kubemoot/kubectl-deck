package entry

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ResourceKind is a kind of object a forward goes to: the one parser for a forward entry's target and for the resource
// argument of the open command reads these.
type ResourceKind string

// The kinds a reference names.
const (
	ResService     ResourceKind = "Service"
	ResDeployment  ResourceKind = "Deployment"
	ResReplicaSet  ResourceKind = "ReplicaSet"
	ResStatefulSet ResourceKind = "StatefulSet"
	ResDaemonSet   ResourceKind = "DaemonSet"
	ResPod         ResourceKind = "Pod"
)

// kindAliases maps the lower-case prefix a person types to the kind it names.
var kindAliases = map[string]ResourceKind{
	"svc": ResService, "service": ResService, "services": ResService,
	"deploy": ResDeployment, "deployment": ResDeployment, "deployments": ResDeployment,
	"rs": ResReplicaSet, "replicaset": ResReplicaSet, "replicasets": ResReplicaSet,
	"sts": ResStatefulSet, "statefulset": ResStatefulSet, "statefulsets": ResStatefulSet,
	"ds": ResDaemonSet, "daemonset": ResDaemonSet, "daemonsets": ResDaemonSet,
	"po": ResPod, "pod": ResPod, "pods": ResPod,
}

// ErrNotRef says the text is not a kind/name reference: it has no slash, or its name holds a character only a label
// selector has (a target such as app=grafana).
var ErrNotRef = errors.New("not a kind/name reference")

// UnknownKindError says the text before the first slash is not a kind deck forwards to.
type UnknownKindError struct{ Prefix string }

func (e UnknownKindError) Error() string {
	return fmt.Sprintf("%q is not a kind deck opens; the kinds are %s", e.Prefix, KindList())
}

// KindList lists every accepted prefix, for a message.
func KindList() string {
	names := make([]string, 0, len(kindAliases))
	for a := range kindAliases {
		names = append(names, a)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Ref names one object.
type Ref struct {
	Kind ResourceKind
	Name string
}

// String is the reference as kubectl writes it, with the short prefix deck's own targets use (svc, deploy, rs, sts, ds, pod).
func (r Ref) String() string { return canonicalPrefix[r.Kind] + "/" + r.Name }

// canonicalPrefix is the prefix a Ref writes: the one discovery gives a Service entry.
var canonicalPrefix = map[ResourceKind]string{
	ResService: "svc", ResDeployment: "deploy", ResReplicaSet: "rs", ResStatefulSet: "sts", ResDaemonSet: "ds", ResPod: "pod",
}

// IsWorkload says whether the kind runs pods through a label selector: a Deployment, ReplicaSet, StatefulSet or DaemonSet.
func (k ResourceKind) IsWorkload() bool {
	return k == ResDeployment || k == ResReplicaSet || k == ResStatefulSet || k == ResDaemonSet
}

// selectorChars are the characters a label selector has and an object name never has.
const selectorChars = "=!,() \t"

// ParseRef reads kind/name. The kind is matched without regard to case; the name is everything after the first slash
// and may not be empty or hold another slash. Text with no slash, or whose name holds a selector character, is
// ErrNotRef; a prefix that is no kind is an UnknownKindError.
func ParseRef(text string) (Ref, error) {
	prefix, name, ok := strings.Cut(text, "/")
	if !ok || strings.ContainsAny(name, selectorChars) {
		return Ref{}, ErrNotRef
	}
	kind, known := kindAliases[strings.ToLower(prefix)]
	if !known {
		return Ref{}, UnknownKindError{Prefix: prefix}
	}
	switch {
	case name == "":
		return Ref{}, fmt.Errorf("%q names no object: write %s/<name>", text, strings.ToLower(prefix))
	case strings.Contains(name, "/"):
		return Ref{}, fmt.Errorf("%q: an object name has no slash; write %s/<name>", text, strings.ToLower(prefix))
	}
	return Ref{Kind: kind, Name: name}, nil
}

// ServiceName is the Service a forward target names, when it names one.
func ServiceName(target string) (string, bool) {
	ref, err := ParseRef(target)
	return ref.Name, err == nil && ref.Kind == ResService
}
