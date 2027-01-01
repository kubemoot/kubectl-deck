package credential

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	authv1 "k8s.io/api/authentication/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/kubemoot/kubectl-deck/internal/entry"
	"github.com/kubemoot/kubectl-deck/internal/execx"
	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
)

// MinTokenTTL is the shortest lifetime the API server grants a ServiceAccount token.
const MinTokenTTL = 10 * time.Minute

// MaxTokenTTL is the longest lifetime deck asks for. A minted token cannot be revoked before it expires, so the
// longest one deck will make is a day.
const MaxTokenTTL = 24 * time.Hour

// ErrNone is returned for a credential source of none, which has nothing to read.
var ErrNone = errors.New("the entry has no credential")

// Resolver reads credentials with the person's own access.
type Resolver struct {
	Client kube.Client
	Runner execx.Runner
	Getenv func(string) string
}

// Resolve reads the credential c names. defaultNamespace stands in for a namespace the
// credential leaves out (the entry's own namespace). Reading a Secret appears in the cluster's
// audit log under the person's identity; docs/security.md says so.
func (r Resolver) Resolve(ctx context.Context, c entry.Credential, defaultNamespace string) (Secret, error) {
	ns := c.Namespace
	if ns == "" {
		ns = defaultNamespace
	}
	switch c.Source {
	case entry.CredSecret:
		return r.fromSecret(ctx, ns, c)
	case entry.CredToken:
		return r.fromToken(ctx, ns, c)
	case entry.CredCommand:
		return r.fromCommand(ctx, c)
	case entry.CredEnv:
		return r.fromEnv(c)
	case entry.CredNone, "":
		return Secret{}, ErrNone
	default:
		return Secret{}, fmt.Errorf("unknown credential source %q", c.Source)
	}
}

func (r Resolver) fromSecret(ctx context.Context, ns string, c entry.Credential) (Secret, error) {
	if r.Client == nil {
		return Secret{}, errors.New("no cluster connection")
	}
	sec, err := r.Client.CoreV1().Secrets(ns).Get(ctx, c.Name, metav1.GetOptions{})
	if err != nil {
		asked := kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: kubeerr.Secrets, Namespace: ns, Name: c.Name}
		if words, ok := kubeerr.Refused(err, asked, "read the login in Secret "+ns+"/"+c.Name); ok {
			return Secret{}, errors.New(words)
		}
		return Secret{}, fmt.Errorf("reading Secret %s/%s: %w", ns, c.Name, err)
	}
	v, ok := sec.Data[c.Key]
	if !ok || len(v) == 0 {
		return Secret{}, fmt.Errorf("Secret %s/%s has no key %q", ns, c.Name, c.Key)
	}
	return NewSecret(string(v)), nil
}

func (r Resolver) fromToken(ctx context.Context, ns string, c entry.Credential) (Secret, error) {
	if r.Client == nil {
		return Secret{}, errors.New("no cluster connection")
	}
	ttl, err := time.ParseDuration(strOr(c.TTL, entry.DefaultTokenTTL))
	if err != nil || ttl < MinTokenTTL || ttl > MaxTokenTTL {
		return Secret{}, fmt.Errorf("the token lifetime must be a duration from %s to %s", MinTokenTTL, MaxTokenTTL)
	}
	secs := int64(ttl.Seconds())
	req := &authv1.TokenRequest{Spec: authv1.TokenRequestSpec{ExpirationSeconds: &secs}}
	got, err := r.Client.CoreV1().ServiceAccounts(ns).CreateToken(ctx, c.ServiceAccount, req, metav1.CreateOptions{})
	if err != nil {
		asked := kubeerr.Refusal{Verb: kubeerr.VerbCreate, Resource: kubeerr.Tokens, Namespace: ns, Name: c.ServiceAccount}
		if words, ok := kubeerr.Refused(err, asked, "create a token for ServiceAccount "+ns+"/"+c.ServiceAccount); ok {
			return Secret{}, errors.New(words)
		}
		return Secret{}, fmt.Errorf("creating a token for ServiceAccount %s/%s: %w", ns, c.ServiceAccount, err)
	}
	if got.Status.Token == "" {
		return Secret{}, errors.New("the API server returned no token")
	}
	return NewSecret(got.Status.Token), nil
}

func (r Resolver) fromCommand(ctx context.Context, c entry.Credential) (Secret, error) {
	if r.Runner == nil {
		return Secret{}, errors.New("no program runner")
	}
	out, err := r.Runner.Output(ctx, c.Command, "")
	if err != nil {
		return Secret{}, fmt.Errorf("the credential command failed: %w", err)
	}
	v := strings.TrimRight(string(out), "\r\n")
	if v == "" {
		return Secret{}, errors.New("the credential command printed nothing")
	}
	return NewSecret(v), nil
}

func (r Resolver) fromEnv(c entry.Credential) (Secret, error) {
	if r.Getenv == nil {
		return Secret{}, errors.New("no environment")
	}
	v := r.Getenv(c.Variable)
	if v == "" {
		return Secret{}, fmt.Errorf("the environment variable %s is not set or is empty", c.Variable)
	}
	return NewSecret(v), nil
}

func strOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
