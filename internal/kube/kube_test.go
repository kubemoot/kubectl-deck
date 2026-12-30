package kube

import (
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
)

// The full client set and its fake stay usable wherever deck takes a Client.
func TestAClientSetAndItsFakeAreClients(t *testing.T) {
	for name, c := range map[string]any{"the client set": &kubernetes.Clientset{}, "the fake": fake.NewClientset()} {
		if _, ok := c.(Client); !ok {
			t.Errorf("%s is not a Client", name)
		}
	}
}
