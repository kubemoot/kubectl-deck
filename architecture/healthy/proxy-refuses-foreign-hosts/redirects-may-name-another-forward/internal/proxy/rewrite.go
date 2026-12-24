package proxy

import "github.com/kubemoot/kubectl-deck/internal/loopback"

func staysHere(host string, port int) bool {
	return loopback.AnyOwnHost(host, port)
}
