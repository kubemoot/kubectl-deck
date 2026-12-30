package cluster

import "k8s.io/client-go/tools/clientcmd"

// Flags are the kubectl flags deck honors: --kubeconfig, --context and -n. Each points at the value the flag set fills;
// none is nil.
type Flags struct {
	KubeConfig, Context, Namespace *string
}

// NewFlags is Flags with nothing chosen.
func NewFlags() *Flags {
	return &Flags{KubeConfig: new(string), Context: new(string), Namespace: new(string)}
}

// loader reads the kubeconfig as kubectl does: --kubeconfig alone, else the files of KUBECONFIG merged, else
// ~/.kube/config, with the in-cluster configuration when none of them names a cluster. It never prompts. Each loader
// reads the files anew.
func (f *Flags) loader() clientcmd.ClientConfig {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.DefaultClientConfig = &clientcmd.DefaultClientConfig
	rules.ExplicitPath = *f.KubeConfig
	overrides := &clientcmd.ConfigOverrides{ClusterDefaults: clientcmd.ClusterDefaults, CurrentContext: *f.Context}
	overrides.Context.Namespace = *f.Namespace
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides)
}

// Names are the context the flags and the kubeconfig choose and its cluster, read from the files with no request, for
// a command that reports and pins nothing. Both are "" when the kubeconfig cannot be read; the cluster is "" when the
// context is not in it.
func (f *Flags) Names() (clusterName, context string) {
	raw, err := f.loader().RawConfig()
	if err != nil {
		return "", ""
	}
	context = raw.CurrentContext
	if *f.Context != "" {
		context = *f.Context
	}
	if c := raw.Contexts[context]; c != nil {
		clusterName = c.Cluster
	}
	return clusterName, context
}
