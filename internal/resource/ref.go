// Package resource turns a kubectl style reference (svc/name, deploy/name, pod/name) into a forward entry: it reads the
// object, picks the port to forward to, and checks that a pod is ready. The entry it returns is the same plain data
// every other entry is, so the session opens it the way it opens one from the menu. The reference grammar is the one
// of a forward entry's target, parsed in the entry package.
package resource

import "github.com/kubemoot/kubectl-deck/internal/entry"

// The names this package uses for the shared reference types.
type (
	// Kind is the kind of object a reference names.
	Kind = entry.ResourceKind
	// Ref names one object.
	Ref = entry.Ref
	// UnknownKindError says the prefix is no kind deck opens.
	UnknownKindError = entry.UnknownKindError
)

// The kinds deck can open.
const (
	Service     = entry.ResService
	Deployment  = entry.ResDeployment
	ReplicaSet  = entry.ResReplicaSet
	StatefulSet = entry.ResStatefulSet
	DaemonSet   = entry.ResDaemonSet
	Pod         = entry.ResPod
)

// ErrNotResource says the argument is not a kind/name reference.
var ErrNotResource = entry.ErrNotRef

// Parse reads kind/name, the same way a forward entry's target is read.
func Parse(arg string) (Ref, error) { return entry.ParseRef(arg) }

// KindList lists every accepted prefix, for a message.
func KindList() string { return entry.KindList() }
