package menu

import "github.com/kubemoot/kubectl-deck/internal/portcheck"

func Lookup(ctx context.Context, a string) bool {
	return portcheck.Inspector{}.InspectPublic(ctx, a).Page
}
