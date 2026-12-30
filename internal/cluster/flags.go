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
