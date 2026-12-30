package cluster

import (
	appsv1 "k8s.io/client-go/kubernetes/typed/apps/v1"
	authorizationv1 "k8s.io/client-go/kubernetes/typed/authorization/v1"
	corev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	discoveryv1 "k8s.io/client-go/kubernetes/typed/discovery/v1"

	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"

	"github.com/kubemoot/kubectl-deck/internal/kube"
)

// client is a kube.Client with a typed client for each API group deck calls. A client for every group, as client-go's
// full client set builds, is left out of the binary.
type client struct {
	core          *corev1.CoreV1Client
	apps          *appsv1.AppsV1Client
	slices        *discoveryv1.DiscoveryV1Client
	authorization *authorizationv1.AuthorizationV1Client
	discovery     *discovery.DiscoveryClient
}

func (c *client) CoreV1() corev1.CoreV1Interface                { return c.core }
func (c *client) AppsV1() appsv1.AppsV1Interface                { return c.apps }
func (c *client) DiscoveryV1() discoveryv1.DiscoveryV1Interface { return c.slices }
func (c *client) AuthorizationV1() authorizationv1.AuthorizationV1Interface {
	return c.authorization
}
func (c *client) Discovery() discovery.DiscoveryInterfaces { return c.discovery }

// NewClient builds the clients of one connection, sharing one transport, with the user agent and rate limits
// client-go's client set gives them.
func NewClient(cfg *rest.Config) (kube.Client, error) {
	shallow := *cfg
	if shallow.UserAgent == "" {
		shallow.UserAgent = rest.DefaultKubernetesUserAgent()
	}
	hc, err := rest.HTTPClientFor(&shallow)
	if err != nil {
		return nil, err
	}
	c := &client{}
	if c.core, err = corev1.NewForConfigAndClient(&shallow, hc); err != nil {
		return nil, err
	}
	if c.apps, err = appsv1.NewForConfigAndClient(&shallow, hc); err != nil {
		return nil, err
	}
	if c.slices, err = discoveryv1.NewForConfigAndClient(&shallow, hc); err != nil {
		return nil, err
	}
	if c.authorization, err = authorizationv1.NewForConfigAndClient(&shallow, hc); err != nil {
		return nil, err
	}
	if c.discovery, err = discovery.NewDiscoveryClientForConfigAndClient(&shallow, hc); err != nil {
		return nil, err
	}
	return c, nil
}
