// Package cluster pins the cluster deck works against. The context is resolved once, when deck
// starts; the connection is built from that resolution and nothing uses the kubeconfig's
// current context afterward (the Watcher re-reads it for display only, to show a notice), so a "kubectl config use-context" in another terminal cannot move a
// running deck to a different cluster. The cluster is identified by its API server address and the
// UID of its kube-system namespace, not by the context name, which is only a local label.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/kubemoot/kubectl-deck/internal/kube"
	"github.com/kubemoot/kubectl-deck/internal/kubeerr"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

const (
	identityTimeout = 15 * time.Second
	systemNamespace = "kube-system"
	defaultNS       = "default"
)

// Pinned is the cluster and context deck resolved at start.
type Pinned struct {
	// Context is the kubeconfig context name, fixed at start.
	Context string
	// Server is the API server address.
	Server string
	// Contexts are the names of the kubeconfig's contexts, for the settings page filters.
	Contexts []string
	// Infos describe the same contexts, for the picker that switches between them.
	Infos []ContextInfo
	// ClusterName is the kubeconfig's name for the context's cluster: local to this kubeconfig, so it is shown and never
	// used as an identity. Identity (the server and the kube-system UID) keys the locks and the stable ports.
	ClusterName string
	// User is the kubeconfig user (auth info) the context names, for display.
	User string
	// Namespace is the namespace the context (or -n) names.
	Namespace string
	// Identity identifies the cluster: the server address and the kube-system namespace UID.
	Identity string
	// IdentityNote says why the identity is weaker than usual; empty when the UID was read.
	IdentityNote string
	// Down is why the server could not be reached when this was pinned; nil once it was read. While it is set, Identity is
	// the server address alone and nothing has been asked about it.
	Down error
	// Config and Client are built from the pinned context and never rebuilt.
	Config *rest.Config
	Client kube.Client
	// Watch tells, for display only, when the kubeconfig's current context moved away from this one.
	Watch *Watcher
}

// ContextInfo is what the kubeconfig says about one context: its name and the cluster, user and namespace it names.
type ContextInfo struct {
	Name, Cluster, User, Namespace string
}

// Down is what a Check returns to pin a server that did not answer: nothing more is asked of it.
type Down struct{ Why error }

func (d Down) Error() string { return d.Why.Error() }

// Check looks at the server of a connection before anything else is asked of it; its error ends the pin. It may change
// how every client of the pin connects.
type Check func(ctx context.Context, cfg *rest.Config, server string) error

// Pin resolves the context from the flags and the environment once and connects. The checks run before the cluster is
// read.
func Pin(ctx context.Context, flags *Flags, checks ...Check) (*Pinned, error) {
	raw, err := flags.loader().RawConfig()
	if err != nil {
		return nil, fmt.Errorf("reading the kubeconfig: %w", err)
	}
	name := *flags.Context
	if name == "" {
		name = raw.CurrentContext
	}
	if name == "" {
		return nil, errors.New("no kubernetes context: the kubeconfig has no current context and --context was not given")
	}
	if _, ok := raw.Contexts[name]; !ok {
		return nil, fmt.Errorf("the kubeconfig has no context named %q", name)
	}
	// Bind the flags to the resolved name: from here the connection no longer depends on what the
	// kubeconfig's current context says.
	flags.Context = &name
	cfg, err := flags.loader().ClientConfig()
	if err != nil {
		return nil, fmt.Errorf("connecting with context %s: %w", name, err)
	}
	ns := namespaceOf(flags, raw.Contexts[name])
	down, err := runChecks(ctx, checks, cfg)
	if err != nil {
		return nil, err
	}
	client, err := NewClient(cfg)
	if err != nil {
		return nil, err
	}
	p := pinned(ctx, name, ns, cfg, client, down)
	p.User = raw.Contexts[name].AuthInfo
	p.ClusterName = raw.Contexts[name].Cluster
	for n, c := range raw.Contexts {
		p.Contexts = append(p.Contexts, n)
		p.Infos = append(p.Infos, ContextInfo{Name: n, Cluster: c.Cluster, User: c.AuthInfo, Namespace: c.Namespace})
	}
	sort.Strings(p.Contexts)
	sort.Slice(p.Infos, func(i, j int) bool { return p.Infos[i].Name < p.Infos[j].Name })
	p.Watch = NewWatcher(*flags.KubeConfig, name)
	return p, nil
}

// runChecks runs the checks and returns why the server is down, when one of them said so.
func runChecks(ctx context.Context, checks []Check, cfg *rest.Config) (down, err error) {
	for _, check := range checks {
		err := check(ctx, cfg, normalizeServer(cfg.Host))
		var d Down
		switch {
		case errors.As(err, &d):
			down = d.Why
		case err != nil:
			return nil, err
		}
	}
	return down, nil
}

// pinned is the Pinned of a connection; one that is down is not asked for its identity.
func pinned(ctx context.Context, name, namespace string, cfg *rest.Config, client kube.Client, down error) *Pinned {
	if down == nil {
		return PinWith(ctx, name, namespace, cfg, client)
	}
	server := normalizeServer(cfg.Host)
	return &Pinned{Context: name, Namespace: namespace, Config: cfg, Client: client, Server: server, Identity: server, Down: down}
}

// PinWith builds a Pinned from an existing connection and reads the cluster's identity. Tests use it
// with a fake clientset.
func PinWith(ctx context.Context, contextName, namespace string, cfg *rest.Config, client kube.Client) *Pinned {
	p := &Pinned{Context: contextName, Namespace: namespace, Config: cfg, Client: client}
	if cfg != nil {
		p.Server = normalizeServer(cfg.Host)
	}
	p.Identity, p.IdentityNote = Identify(ctx, client, p.Server)
	return p
}

// ServerVersion asks the API server for its version, once, for display. It returns "" when the server does not answer
// within the identity timeout.
func ServerVersion(ctx context.Context, client kube.Client) string {
	v, _ := CheckServer(ctx, client)
	return v
}

// CheckServer is ServerVersion that also says why the server did not answer: the error its call returned, or the
// timeout.
func CheckServer(ctx context.Context, client kube.Client) (string, error) {
	return checkServer(ctx, client, identityTimeout)
}

// Reach asks the API server for its version in one attempt. client-go asks again, a second apart, when a connection is
// dropped; a refused or dropped connection is the answer here, so it is returned at once.
func Reach(ctx context.Context, client kube.Client) error {
	_, err := answerWithin(ctx, identityTimeout, func(ctx context.Context) (string, error) {
		return "", client.Discovery().RESTClient().Get().AbsPath("/version").MaxRetries(0).Do(ctx).Error()
	})
	return err
}

// checkServer is CheckServer with the time to wait for any answer. An answer that arrives, even a refusal, is returned
// as it came; only silence for the whole time is the context's deadline.
func checkServer(ctx context.Context, client kube.Client, wait time.Duration) (string, error) {
	return answerWithin(ctx, wait, func(context.Context) (string, error) {
		info, err := client.Discovery().ServerVersion()
		if err != nil {
			return "", err
		}
		return info.GitVersion, nil
	})
}

// answerWithin returns what ask answers, or the context's error when it is cancelled or the wait ends first, whether or
// not ask heeds the context.
func answerWithin(ctx context.Context, wait time.Duration, ask func(context.Context) (string, error)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	type result struct {
		v   string
		err error
	}
	done := make(chan result, 1)
	safego.Go(func() {
		v, err := ask(ctx)
		done <- result{v: v, err: err}
	})
	select {
	case r := <-done:
		return r.v, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// Identify returns the cluster's identity: server#uid, or the server alone with a note when the
// kube-system namespace cannot be read.
func Identify(ctx context.Context, client kube.Client, server string) (identity, note string) {
	identity, note, _ = identify(ctx, client, server)
	return identity, note
}

func identify(ctx context.Context, client kube.Client, server string) (identity, note string, err error) {
	ctx, cancel := context.WithTimeout(ctx, identityTimeout)
	defer cancel()
	ns, err := client.CoreV1().Namespaces().Get(ctx, systemNamespace, metav1.GetOptions{})
	if err != nil || ns.UID == "" {
		return server, identityNote(err), err
	}
	return server + "#" + string(ns.UID), "", nil
}

// identityNote says why the cluster is identified by its address alone.
func identityNote(err error) string {
	asked := kubeerr.Refusal{Verb: kubeerr.VerbGet, Resource: kubeerr.Namespaces, Name: systemNamespace}
	if words, ok := kubeerr.Refused(err, asked, "tell this cluster by its "+systemNamespace+" UID, and identifies it by its API server address alone"); ok {
		return words
	}
	return "the " + systemNamespace + " namespace could not be read, so the cluster is identified by its API server address alone"
}

// Identified is the pin with the cluster's identity read, for a pin made while the server was down: the same identity a
// deck that started with the cluster up has. While the server still does not answer the error is Down's reason, and
// any other failure to reach it is the error itself.
func (p *Pinned) Identified(ctx context.Context) (*Pinned, error) {
	if p.Down == nil {
		return p, nil
	}
	identity, note, err := identify(ctx, p.Client, p.Server)
	switch kubeerr.Reachability(err) {
	case kubeerr.NoAnswer:
		return nil, p.Down
	case kubeerr.Broken:
		return nil, err
	}
	now := *p
	now.Identity, now.IdentityNote, now.Down = identity, note, nil
	return &now, nil
}

func normalizeServer(host string) string {
	return strings.ToLower(strings.TrimRight(host, "/"))
}

// LoaderFor is used by tests to build flags that read a kubeconfig file at a path.
func LoaderFor(path string) *Flags {
	flags := NewFlags()
	flags.KubeConfig = &path
	return flags
}

// namespaceOf is the namespace -n names, else the context's own, else "default". It does not ask client-go's
// Namespace(), which falls back to the service account namespace of the pod deck runs in (or POD_NAMESPACE) when the
// context has none, and would pin a different namespace than the kubeconfig says.
func namespaceOf(flags *Flags, ctx *clientcmdapi.Context) string {
	if ns := *flags.Namespace; ns != "" {
		return ns
	}
	if ctx != nil && ctx.Namespace != "" {
		return ctx.Namespace
	}
	return defaultNS
}

// ClusterLabel is what to call the cluster to a person: the kubeconfig's name for it, or, when there is none (an
// in-cluster configuration, a --server override), the server's host marked "(server)".
func (p *Pinned) ClusterLabel() string {
	if p.ClusterName != "" {
		return p.ClusterName
	}
	host := p.Server
	if u, err := url.Parse(p.Server); err == nil && u.Host != "" {
		host = u.Host
	}
	if host == "" {
		return ""
	}
	return host + " (server)"
}
