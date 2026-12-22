package discovery

var sourceRefs = map[string]Source{
	"Grafana": {
		Charts: []ChartRef{
			{Repo: "https://grafana.github.io/helm-charts", Chart: "grafana", Version: "10.5.15"},
		},
	},
}
