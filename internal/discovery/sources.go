package discovery

// Chart repositories the table below uses more than once.
const (
	repoArgo       = "https://argoproj.github.io/argo-helm"
	repoPromComm   = "https://prometheus-community.github.io/helm-charts"
	repoHashicorp  = "https://helm.releases.hashicorp.com"
	repoBitnamiOCI = "oci://registry-1.docker.io/bitnamicharts/"
	minikubeAddons = "https://raw.githubusercontent.com/kubernetes/minikube/master/deploy/addons/"
)

// sourceRefs is where each catalog row was confirmed, by row name: the chart (repository, name and the version it was
// confirmed at, with the values the row needs) and the manifests. The weekly drift check (make catalog-drift) renders
// each at its latest version and reports a row that no longer finds its Service. A row whose Service is made by code
// says so in Note.
var sourceRefs = map[string]Source{
	"Grafana": {
		Charts: []ChartRef{
			{Repo: "https://grafana.github.io/helm-charts", Chart: "grafana", Version: "10.5.15"},
		},
	},
	"Prometheus": {
		Charts: []ChartRef{
			{Repo: repoPromComm, Chart: "prometheus", Version: "31.3.1"},
			{Repo: repoPromComm, Chart: "kube-prometheus-stack", Version: "96.9.1"},
		},
	},
	"Alertmanager": {
		Charts: []ChartRef{
			{Repo: repoPromComm, Chart: "alertmanager", Version: "2.6.0"},
			{Repo: repoPromComm, Chart: "kube-prometheus-stack", Version: "96.9.1"},
		},
	},
	"Kibana": {
		Charts: []ChartRef{
			{Repo: "https://helm.elastic.co", Chart: "kibana", Version: "8.5.1"},
		},
		Manifests: []string{minikubeAddons + "efk/kibana-svc.yaml"},
	},
	"OpenSearch Dashboards": {
		Charts: []ChartRef{
			{Repo: "https://opensearch-project.github.io/helm-charts", Chart: "opensearch-dashboards", Version: "3.10.0"},
		},
	},
	"SigNoz": {
		Charts: []ChartRef{
			{Repo: "https://charts.signoz.io", Chart: "signoz", Version: "1.1.2"},
		},
	},
	"Thanos Query": {
		Charts: []ChartRef{
			{Repo: "oci://registry-1.docker.io/bitnamicharts/thanos", Chart: "thanos", Version: "17.3.1"},
		},
	},
	"Jaeger": {
		Charts: []ChartRef{
			{Repo: "https://jaegertracing.github.io/helm-charts", Chart: "jaeger", Version: "4.21.0"},
		},
	},
	"Zipkin": {
		Charts: []ChartRef{
			{Repo: "https://openzipkin.github.io/zipkin", Chart: "zipkin", Version: "0.7.0"},
		},
	},
	"Netdata": {
		Charts: []ChartRef{
			{Repo: "https://netdata.github.io/helmchart", Chart: "netdata", Version: "3.7.185"},
		},
	},
	"Kubernetes Dashboard": {
		Charts: []ChartRef{
			{Repo: "https://kubernetes-retired.github.io/dashboard", Chart: "kubernetes-dashboard", Version: "7.14.0", Release: "kubernetes-dashboard"},
		},
		Manifests: []string{minikubeAddons + "dashboard/dashboard-svc.yaml", "https://raw.githubusercontent.com/kubernetes/dashboard/v2.7.0/aio/deploy/recommended.yaml"},
	},
	"Headlamp": {
		Charts: []ChartRef{
			{Repo: "https://kubernetes-sigs.github.io/headlamp", Chart: "headlamp", Version: "0.46.0"},
		},
		Manifests: []string{minikubeAddons + "headlamp/headlamp-service.yaml"},
	},
	"YAKD": {
		Manifests: []string{minikubeAddons + "yakd/yakd-svc.yaml"},
	},
	"Portainer": {
		Charts: []ChartRef{
			{Repo: "https://portainer.github.io/k8s", Chart: "portainer", Version: "245.6.0"},
		},
		Manifests: []string{minikubeAddons + "portainer/portainer.yaml.tmpl"},
	},
	"Kubetail": {
		Charts: []ChartRef{
			{Repo: "https://kubetail-org.github.io/helm-charts", Chart: "kubetail", Version: "0.26.0"},
		},
		Manifests: []string{minikubeAddons + "kubetail/kubetail-dashboard.yaml.tmpl"},
	},
	"Argo CD": {
		Charts: []ChartRef{
			{Repo: repoArgo, Chart: "argo-cd", Version: "10.20.12"},
		},
	},
	"Flux Operator": {
		Charts: []ChartRef{
			{Repo: "oci://ghcr.io/controlplaneio-fluxcd/charts/flux-operator", Chart: "flux-operator", Version: "0.65.0"},
		},
	},
	"Argo Workflows": {
		Charts: []ChartRef{
			{Repo: repoArgo, Chart: "argo-workflows", Version: "2.0.22"},
		},
	},
	"Argo Rollouts": {
		Charts: []ChartRef{
			{Repo: repoArgo, Chart: "argo-rollouts", Version: "2.44.1", Set: []string{"dashboard.enabled=true"}},
		},
	},
	"Tekton Dashboard": {
		Manifests: []string{"https://storage.googleapis.com/tekton-releases/dashboard/latest/release.yaml"},
	},
	"Jenkins": {
		Charts: []ChartRef{
			{Repo: "https://charts.jenkins.io", Chart: "jenkins", Version: "5.15.20"},
		},
	},
	"Backstage": {
		Charts: []ChartRef{
			{Repo: "https://backstage.github.io/charts", Chart: "backstage", Version: "2.13.0"},
		},
	},
	"Harbor": {
		Charts: []ChartRef{
			{Repo: "https://helm.goharbor.io", Chart: nameHarbor, Version: "1.20.0", Set: []string{"expose.type=clusterIP", "expose.tls.auto.commonName=harbor.example.org"}, Release: nameHarbor},
		},
	},
	"SonarQube": {
		Charts: []ChartRef{
			{Repo: "https://SonarSource.github.io/helm-chart-sonarqube", Chart: "sonarqube", Version: "2026.6.1000", Set: []string{"community.enabled=true", "monitoringPasscode=x"}},
		},
	},
	"Rancher": {
		Charts: []ChartRef{
			{Repo: "https://releases.rancher.com/server-charts/latest", Chart: nameRancher, Version: "2.16.0", Set: []string{"hostname=rancher.example.org"}, Release: nameRancher},
		},
	},
	"Chaos Mesh": {
		Charts: []ChartRef{
			{Repo: "https://charts.chaos-mesh.org", Chart: "chaos-mesh", Version: "2.8.10"},
		},
	},
	"Kubemoot Dashboard": {
		Note: "its own chart, checked in the kubemoot repository",
	},
	"Kiali": {
		Charts: []ChartRef{
			{Repo: "https://kiali.org/helm-charts", Chart: "kiali-server", Version: "2.36.1"},
		},
	},
	"Hubble UI": {
		Charts: []ChartRef{
			{Repo: "https://helm.cilium.io", Chart: "cilium", Version: "1.20.6", Set: []string{"hubble.ui.enabled=true", "hubble.relay.enabled=true"}},
		},
	},
	"Linkerd Viz": {
		Charts: []ChartRef{
			{Repo: "https://helm.linkerd.io/stable", Chart: "linkerd-viz", Version: "30.12.11"},
		},
	},
	"Consul": {
		Charts: []ChartRef{
			{Repo: repoHashicorp, Chart: "consul", Version: "2.1.1"},
		},
	},
	"OpenCost": {
		Charts: []ChartRef{
			{Repo: "https://opencost.github.io/opencost-helm-chart", Chart: "opencost", Version: "2.5.37"},
		},
	},
	"Goldilocks": {
		Charts: []ChartRef{
			{Repo: "https://charts.fairwinds.com/stable", Chart: "goldilocks", Version: "11.3.3"},
		},
	},
	"pgAdmin": {
		Charts: []ChartRef{
			{Repo: "https://helm.runix.net", Chart: "pgadmin4", Version: "1.72.0"},
		},
	},
	"phpMyAdmin": {
		Charts: []ChartRef{
			{Repo: "oci://registry-1.docker.io/bitnamicharts/phpmyadmin", Chart: "phpmyadmin", Version: "20.0.0"},
		},
	},
	"Mongo Express": {
		Charts: []ChartRef{
			{Repo: "https://cowboysysop.github.io/charts", Chart: "mongo-express", Version: "7.0.0"},
		},
	},
	"InfluxDB": {
		Charts: []ChartRef{
			{Repo: "https://helm.influxdata.com", Chart: "influxdb2", Version: "2.1.2"},
		},
	},
	"RabbitMQ": {
		Charts: []ChartRef{
			{Repo: "oci://registry-1.docker.io/bitnamicharts/rabbitmq", Chart: "rabbitmq", Version: "16.0.14"},
		},
	},
	"Kafka UI": {
		Charts: []ChartRef{
			{Repo: "https://kafbat.github.io/helm-charts", Chart: "kafka-ui", Version: "1.6.6"},
			{Repo: "https://provectus.github.io/kafka-ui-charts", Chart: "kafka-ui", Version: "0.7.6"},
		},
	},
	"AKHQ": {
		Charts: []ChartRef{
			{Repo: "https://akhq.io", Chart: "akhq", Version: "0.29.2"},
		},
	},
	"Longhorn": {
		Charts: []ChartRef{
			{Repo: "https://charts.longhorn.io", Chart: "longhorn", Version: "1.13.1"},
		},
	},
	"MinIO Console": {
		Charts: []ChartRef{
			{Repo: "https://charts.min.io", Chart: "minio", Version: "5.4.0"},
		},
	},
	"Rook Ceph Dashboard": {
		Note: "the Service is made by the operator code (pkg/operator/ceph/cluster/mgr/spec.go), not by a chart",
	},
	"Kasten K10": {
		Charts: []ChartRef{
			{Repo: "https://charts.kasten.io", Chart: "k10", Version: "9.0.13"},
		},
	},
	"Keycloak": {
		Charts: []ChartRef{
			{Repo: "https://codecentric.github.io/helm-charts", Chart: "keycloakx", Version: "7.4.1"},
		},
	},
	"Vault": {
		Charts: []ChartRef{
			{Repo: repoHashicorp, Chart: "vault", Version: "0.35.0", Set: []string{"ui.enabled=true"}},
		},
	},
	"NeuVector": {
		Charts: []ChartRef{
			{Repo: "https://neuvector.github.io/neuvector-helm", Chart: "core", Version: "2.12.0"},
		},
	},
	"Falcosidekick UI": {
		Charts: []ChartRef{
			{Repo: "https://falcosecurity.github.io/charts", Chart: "falcosidekick", Version: "0.14.3", Set: []string{"webui.enabled=true"}},
		},
	},
	"Policy Reporter": {
		Charts: []ChartRef{
			{Repo: "https://kyverno.github.io/policy-reporter", Chart: "policy-reporter", Version: "3.11.2", Set: []string{"ui.enabled=true"}},
		},
	},
	"Open WebUI": {
		Charts: []ChartRef{
			{Repo: "https://helm.openwebui.com", Chart: "open-webui", Version: "19.3.0"},
		},
	},
	"Langfuse": {
		Charts: []ChartRef{
			{Repo: "https://langfuse.github.io/langfuse-k8s", Chart: "langfuse", Version: "2.4.1", Set: []string{"clickhouse.deploy=false", "clickhouse.host=x"}},
			{Repo: "https://langfuse.github.io/langfuse-k8s", Chart: "langfuse", Version: "2.4.1", Set: []string{"clickhouse.deploy=false", "clickhouse.host=x"}},
		},
	},
	"MLflow": {
		Charts: []ChartRef{
			{Repo: "https://community-charts.github.io/helm-charts", Chart: "mlflow", Version: "1.11.7"},
		},
	},
	"Ray Dashboard": {
		Note: "the Service is made by the KubeRay operator code, not by a chart",
	},
	"JupyterHub": {
		Charts: []ChartRef{
			{Repo: "https://hub.jupyter.org/helm-chart", Chart: "jupyterhub", Version: "4.5.0"},
		},
	},
	"Airflow": {
		Charts: []ChartRef{
			{Repo: "https://airflow.apache.org", Chart: "airflow", Version: "1.22.0"},
		},
	},
	"Kubeflow": {
		Manifests: []string{minikubeAddons + "kubeflow/kubeflow.yaml"},
	},
}
