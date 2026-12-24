package entry

import (
	"slices"
	"testing"
)

func TestByNameTakesTheFirstRuleThatKeepsAnything(t *testing.T) {
	items := []Names{{Name: "Grafana"}, {Name: "grafana"}, {Name: "Loki (mon)", Base: "Loki"}, {Name: "Metrics", Former: "Prometheus"}}
	same := func(n Names) Names { return n }
	for name, want := range map[string][]string{
		"grafana": {"grafana"}, "GRAFANA": {"Grafana", "grafana"}, "loki": {"Loki (mon)"},
		"prometheus": {"Metrics"}, "Tempo": nil, "": nil,
	} {
		var got []string
		for _, n := range ByName(items, name, same) {
			got = append(got, n.Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v", name, got)
		}
	}
}
