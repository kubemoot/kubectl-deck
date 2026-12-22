package discovery

import "github.com/kubemoot/kubectl-deck/internal/weburl"

func link(h string) (string, error) {
	return weburl.Validate(h)
}
