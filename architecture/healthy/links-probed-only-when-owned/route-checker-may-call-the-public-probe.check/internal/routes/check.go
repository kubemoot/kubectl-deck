package routes

import "github.com/kubemoot/kubectl-deck/internal/portcheck"

func (c Checker) probe(ctx context.Context, address string) portcheck.Public {
	return portcheck.Inspector{}.InspectPublic(ctx, address)
}
