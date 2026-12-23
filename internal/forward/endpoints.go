package forward

import (
	discoveryv1 "k8s.io/api/discovery/v1"
)

// Endpoints counts the pod endpoints behind one port of a Service, as its EndpointSlices record them: all of them, those
// Ready, those Serving (able to take traffic, which a terminating pod may still be) and those Terminating.
type Endpoints struct {
	Total, Ready, Serving, Terminating int
}

// countEndpoints counts the endpoints of the slices for the named port. An endpoint that names no condition counts as Ready
// and Serving, as the API defines it; one that names a pod of another namespace is left out, as in the forward itself.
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
