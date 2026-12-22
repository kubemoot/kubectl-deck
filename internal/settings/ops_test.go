package settings

import (
	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/entry"
)

func nilFile() *config.File { return &config.File{} }

func withOverride(_ string, o entry.Override) *config.File {
	return &config.File{Overrides: []entry.Override{o}}
}
