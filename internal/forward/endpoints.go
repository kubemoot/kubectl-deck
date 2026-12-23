package forward

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"

	discoveryv1 "k8s.io/api/discovery/v1"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// Endpoints counts the pod endpoints behind one port of a Service, as its EndpointSlices record them: all of them, those
// Ready, those Serving (able to take traffic, which a terminating pod may still be) and those Terminating.
type Endpoints struct {
	Total, Ready, Serving, Terminating int
}

// ServiceEndpoints counts the endpoints of the Service for the port the forward would go to. An endpoint that names no
// condition counts as Ready and Serving, as the API defines it; one that names a pod of another namespace is left out,
// as in the forward itself.
func ServiceEndpoints(ctx context.Context, c kubernetes.Interface, namespace, name string, remote entry.PortRef) (Endpoints, error) {
	svc, err := c.CoreV1().Services(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return Endpoints{}, classify(err, "Service "+name)
	}
	slices, err := c.DiscoveryV1().EndpointSlices(namespace).List(ctx, metav1.ListOptions{LabelSelector: serviceNameLabel + "=" + name})
	if err != nil {
		return Endpoints{}, classify(err, "the EndpointSlices of Service "+name)
	}
	portName := ""
	if port, ok := servicePort(svc, remote); ok {
		portName = port.Name
	}
	return countEndpoints(slices.Items, portName, namespace), nil
}

func countEndpoints(slices []discoveryv1.EndpointSlice, portName, namespace string) Endpoints {
	var n Endpoints
	for _, s := range slices {
		if _, ok := sliceTargetPort(s, portName); !ok {
			continue
		}
		for _, ep := range s.Endpoints {
			if member(ep, namespace) {
				n.add(ep.Conditions)
			}
		}
	}
	return n
}

func (n *Endpoints) add(c discoveryv1.EndpointConditions) {
	ready := c.Ready == nil || *c.Ready
	n.Total++
	if ready {
		n.Ready++
	}
	if (c.Serving == nil && ready) || (c.Serving != nil && *c.Serving) {
		n.Serving++
	}
	if c.Terminating != nil && *c.Terminating {
		n.Terminating++
	}
}
