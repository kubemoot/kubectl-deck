package discovery

import (
	"github.com/kubemoot/kubectl-deck/internal/credential"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func f() {
	_ = credential.ParseAnnotation(a)
	_ = entry.Credential{Name: "x"}
}
