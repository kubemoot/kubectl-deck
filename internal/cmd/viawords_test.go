package cmd

import (
	"strings"
	"testing"

	"github.com/kubemoot/kubectl-deck/internal/session"
)

const proxyWords = "through the service proxy"

func TestAnOpenThroughTheProxySaysSo(t *testing.T) {
	for name, res := range map[string]session.Opened{
		"opened":     {URL: "http://x", Proxied: true},
		"no browser": {Proxied: true},
	} {
		var b strings.Builder
		reportOpen(&b, res)
		if !strings.Contains(b.String(), proxyWords) {
			t.Errorf("%s: %q", name, b.String())
		}
	}
}

func TestAForwardOpenAndAProbeLineSayTheProxyOnce(t *testing.T) {
	var b strings.Builder
	reportOpen(&b, session.Opened{URL: "http://x"})
	if strings.Contains(b.String(), proxyWords) {
		t.Fatalf("%q", b.String())
	}
	b.Reset()
	reportOpen(&b, session.Opened{URL: "http://x", Probe: "HTTP 200, " + proxyWords, Proxied: true})
	if strings.Count(b.String(), proxyWords) != 1 {
		t.Fatalf("%q", b.String())
	}
}
