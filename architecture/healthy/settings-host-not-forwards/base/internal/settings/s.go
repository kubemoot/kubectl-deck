package settings

import "github.com/kubemoot/kubectl-deck/internal/loopback"

func a() string {
	return loopback.SettingsHost(port)
}
