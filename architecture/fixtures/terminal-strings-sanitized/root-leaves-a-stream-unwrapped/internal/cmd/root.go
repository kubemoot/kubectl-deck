package cmd

import (
	"github.com/docker/cli/cli/streams"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

func wire() {
	root.SetOut(sanitize.NewWriter(streams.Out))
}
