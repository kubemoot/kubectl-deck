package discovery

type app struct {
	name      string
	category  string
	loginHint string
}

var catalog = []app{
	{name: "Grafana", category: "Observability", credential: "secret/grafana", loginHint: "user admin, read the password from the grafana secret"},
	{name: "Kubemoot Dashboard", category: "AI"},
}
