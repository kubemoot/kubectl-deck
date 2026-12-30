// Package kube names the part of the Kubernetes API deck calls through typed clients: core, apps, discovery and
// authorization, and the server version. Gateway API routes are read with the dynamic client and annotated objects with
// the metadata client. internal/cluster builds the Client.
package kube

import (
	"k8s.io/client-go/discovery"
	appsv1 "k8s.io/client-go/kubernetes/typed/apps/v1"
	authorizationv1 "k8s.io/client-go/kubernetes/typed/authorization/v1"
	corev1 "k8s.io/client-go/kubernetes/typed/core/v1"
	discoveryv1 "k8s.io/client-go/kubernetes/typed/discovery/v1"
)

// Client is the part of client-go's client set that deck calls, so a client set, and its fake, is one.
type Client interface {
	CoreV1() corev1.CoreV1Interface
	AppsV1() appsv1.AppsV1Interface
	DiscoveryV1() discoveryv1.DiscoveryV1Interface
	AuthorizationV1() authorizationv1.AuthorizationV1Interface
	Discovery() discovery.DiscoveryInterfaces
}
