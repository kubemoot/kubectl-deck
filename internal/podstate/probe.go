package podstate

import (
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/intstr"

	"github.com/kubemoot/kubectl-deck/internal/sanitize"
)

// none is the text of a probe the container does not define.
const none = "none"

// defaultPeriod is the kubelet's period for a probe that sets none.
const defaultPeriod = 10

// probeText tells what a probe checks and how often: "GET /healthz :8080 every 10s", "tcp :5432 every 10s", "exec every
// 10s" (the command is not shown), "grpc :9090 every 10s". A missing probe is "none".
func probeText(p *corev1.Probe) string {
	if p == nil {
		return none
	}
	period := int(p.PeriodSeconds)
	if period <= 0 {
		period = defaultPeriod
	}
	return fmt.Sprintf("%s every %ds", probeAction(p), period)
}

func probeAction(p *corev1.Probe) string {
	switch {
	case p.HTTPGet != nil:
		return httpAction(p.HTTPGet)
	case p.TCPSocket != nil:
		return "tcp :" + portText(p.TCPSocket.Port)
	case p.GRPC != nil:
		return fmt.Sprintf("grpc :%d", p.GRPC.Port)
	case p.Exec != nil:
		return "exec"
	}
	return "unknown action"
}

func httpAction(g *corev1.HTTPGetAction) string {
	path := sanitize.Line(g.Path)
	if path == "" {
		path = "/"
	}
	text := "GET " + path + " :" + portText(g.Port)
	if g.Scheme == corev1.URISchemeHTTPS {
		text += " https"
	}
	return text
}

func portText(p intstr.IntOrString) string { return sanitize.Line(p.String()) }
