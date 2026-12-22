package cmd

import "github.com/kubemoot/kubectl-deck/internal/sanitize"

func wire() {
	root.SetOut(sanitize.NewWriter(streams.Out))
	root.SetErr(sanitize.NewWriter(streams.Err))
}
