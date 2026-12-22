package discovery

type app struct {
	name      string
	category  string
	loginHint string
	secretRef string
}

var catalog = []app{
	{name: "Grafana", category: "Observability", loginHint: "user admin, read the password from the grafana secret"},
	{name: "Kubemoot Dashboard", category: "AI"},
}
