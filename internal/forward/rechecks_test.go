package forward

import (
	"testing"

	"k8s.io/client-go/kubernetes/fake"
)

func TestAForwardWithNoReadyPodSaysEachTimeItLooks(t *testing.T) {
	cs := fake.NewSimpleClientset(service(httpPort()), slice("s1", "http", 8080, endpoint{"pod-a", no(), nil}))
	h := start(t, cs, newFakeBackend(), svcSpec())
	r, ok := h.(interface{ Rechecks() <-chan struct{} })
	if !ok {
		t.Fatal("a forward says when it looked again")
	}
	<-r.Rechecks()
}
