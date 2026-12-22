package menu

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWithRoutesCleansEveryFieldAndKeepsTheFirstAddressThatWorks(t *testing.T) {
	var r Row
	r.WithRoutes([]RouteRow{
		{Kind: "HTTPRoute", Object: "mon/g\x1b[31m", URL: "https://a.example\n", State: "no answer"},
		{Kind: "Ingress", Object: "mon/g", URL: "https://b.example", State: "working", Working: true, Hosts: []string{"c.example\x07"}, Notes: []string{"note\x1b]52;c;x\x07"}},
		{Kind: "LoadBalancer", Object: "mon/g", URL: "http://10.0.0.1", State: "working", Working: true},
	})
	if r.Public != "https://b.example" || len(r.Routes) != 3 {
		t.Fatalf("%+v", r)
	}
	if strings.ContainsAny(r.Routes[0].Object+r.Routes[0].URL+r.Routes[1].Hosts[0]+r.Routes[1].Notes[0], "\x1b\x07\n") {
		t.Fatalf("a control character was kept: %+v", r.Routes)
	}
	r.WithRoutes(nil)
	if r.Public != "" || r.Routes != nil {
		t.Fatalf("no routes clears them: %+v", r)
	}
}

func TestRoutesAreInTheJSONOnlyWhenThereAreSome(t *testing.T) {
	var plain Row
	b, err := json.Marshal(plain)
	if err != nil || strings.Contains(string(b), "routes") {
		t.Fatalf("%s %v", b, err)
	}
	var with Row
	with.WithRoutes([]RouteRow{{Kind: "Ingress", Object: "a/b", State: "working", Working: true, URL: "https://x.example"}})
	b, _ = json.Marshal(with)
	if !strings.Contains(string(b), `"routes":[{"kind":"Ingress","object":"a/b","url":"https://x.example","state":"working","working":true}]`) || strings.Contains(string(b), "Public") {
		t.Fatalf("%s", b)
	}
}
