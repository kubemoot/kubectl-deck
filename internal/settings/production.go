package settings

import (
	"net/url"
	"slices"

	"github.com/kubemoot/kubectl-deck/internal/config"
	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// The fields of the production boxes: fieldProductionContext names every context the form showed, so an unchecked box is
// told from a context the form did not have, and fieldProduction the ones checked.
const (
	fieldProductionContext = "productionContext"
	fieldProduction        = "production"
)

func (s *Server) productionChoices(f *config.File) []option {
	out := make([]option, len(s.opts.Contexts))
	for i, c := range s.opts.Contexts {
		out[i] = option{Value: c, Label: sanitize.Clean(c), Selected: f.Production(c)}
	}
	return out
}

// applyProduction marks the contexts the form showed as production or not. A context the kubeconfig does not have is left
// as it is, so settings for another machine's contexts are kept.
func (s *Server) applyProduction(form url.Values, f *config.File) {
	for _, c := range form[fieldProductionContext] {
		if slices.Contains(s.opts.Contexts, c) {
			f.SetProduction(c, slices.Contains(form[fieldProduction], c))
		}
	}
}
