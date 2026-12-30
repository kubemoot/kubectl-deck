// Command kubectl-deck is the kubectl plugin deck: a menu of your cluster's web UIs and tools.
package main

import (
	"os"

	// Registers the cloud-provider and OIDC auth plugins a kubeconfig can name, as kubectl itself does, so a plugin
	// run through kubectl reaches clusters whose kubeconfig uses one.
	_ "k8s.io/client-go/plugin/pkg/client/auth"

	"github.com/kubemoot/kubectl-deck/internal/cmd"
	"github.com/kubemoot/kubectl-deck/internal/safego"
)

func main() {
	// A panic value can hold text from a credential path, so it is never printed: safego reports one generic line.
	defer safego.Recover()
	os.Exit(cmd.Execute())
}
