package settings

import "github.com/kubemoot/kubectl-deck/internal/loopback"

var h = "localhost"

func a() string {
	return loopback.SettingsHost(port)
}
