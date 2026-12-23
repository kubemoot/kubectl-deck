package discovery

import (
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/kubemoot/kubectl-deck/internal/entry"
)

// The labels and port names the catalog uses more than once.
const (
	labelName           = "app.kubernetes.io/name"
	labelApp            = "app"
	labelK8sApp         = "k8s-app"
	labelPartOf         = "app.kubernetes.io/part-of"
	labelRelease        = "release"
	labelComponent      = "app.kubernetes.io/component"
	labelPlainComponent = "component"
	labelInstance       = "app.kubernetes.io/instance"
	port80              = "80"
	port443             = "443"
	portDashboard       = "dashboard"
	descPipelines       = "Data pipelines"
	portHTTP            = "http"
	portHTTPS           = "https"
	portHTTPWeb         = "http-web"
	rootPath            = "/"
	catObserve          = "Observability"
	catPlatform         = "Platform"
	catSecurity         = "Security"
	catStorage          = "Storage"
	catKubernetes       = "Kubernetes"
	catDatabases        = "Databases"
	catMessaging        = "Messaging"
	catDelivery         = "Delivery"
	catNetworking       = "Networking"
	catCost             = "Cost"
	catAI               = "AI and data"
	headlessIP          = "None"
	nameHarbor          = "harbor"
	nameRancher         = "rancher"
)

// rule says what a Service must carry to be an app: every label in labels, and the name when one is given.
type rule struct {
	labels     map[string]string
	nameIs     string // the Service's exact name, for a chart whose Services share their labels
	nameSuffix string // the end of the Service's name, for a chart that names them <release>-<part>
}

// app is one well-known dashboard: how its Service is found and what to open. A catalog entry has no credential.
type app struct {
	name        string
	category    string // the default group of an entry the catalog finds
	description string
	match       []rule   // any rule matching is enough
	ports       []string // the first one a Service has, by name or number
	path        string
	// host is entry.HostLocalhost for an application that pins its origin to http://localhost:<port>, so a sign-in from
	// <name>.localhost would be refused; empty opens the forward on a host of its own.
	host string
	// loginHint says in plain words how the app signs in. It is never a credential and never a command deck runs.
	loginHint string
	// account names the ServiceAccount whose token signs in, with the same placeholders as loginHint; it lets the text UI
	// offer a token login, which only the person's yes saves. Empty when the chart's account is not known.
	account string
	// sources says where the row was confirmed: a chart, a manifest or the application's documentation.
	sources string
}

func labels(kv ...string) map[string]string {
	m := make(map[string]string, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

// catalog is the table of well-known dashboards. It is data: a new app is a new row. Each row's labels, ports and
// path come from the application's upstream Helm chart (rendered with helm template) or its documentation; an app
// whose Services share one set of labels with its other parts is matched by Service name as well.
var catalog = []app{
	// Observability
	{name: "Grafana", category: catObserve, description: "Dashboards and alerts",
		match: []rule{{labels: labels(labelName, "grafana")}},
		ports: []string{"service", portHTTPWeb}, path: rootPath,
		loginHint: "user admin, read the password with kubectl get secret --context {context} -n {ns} {service} -o jsonpath='{.data.admin-password}' | base64 -d",
		sources:   "grafana chart"},
	{name: "Prometheus", category: catObserve, description: "Metrics and queries",
		match: []rule{
			{labels: labels(labelName, "prometheus", labelComponent, "server")},
			{labels: labels(labelPartOf, "kube-prometheus-stack"), nameSuffix: "-prometheus"},
		},
		ports: []string{portHTTP, portHTTPWeb}, path: rootPath,
		sources: "prometheus and kube-prometheus-stack charts"},
	{name: "Alertmanager", category: catObserve, description: "Alert routing",
		match: []rule{
			{labels: labels(labelName, "alertmanager")},
			{labels: labels(labelPartOf, "kube-prometheus-stack"), nameSuffix: "-alertmanager"},
		},
		ports: []string{portHTTP, portHTTPWeb}, path: rootPath,
		sources: "alertmanager and kube-prometheus-stack charts"},
	{name: "Kibana", category: catObserve, description: "Logs and search",
		match: []rule{{labels: labels(labelApp, "kibana")}, {labels: labels(labelK8sApp, "kibana-logging")}},
		ports: []string{portHTTP, "5601"}, path: rootPath,
		sources: "elastic kibana chart; minikube efk addon (kibana-svc.yaml)"},
	{name: "OpenSearch Dashboards", category: catObserve, description: "Logs and search",
		match: []rule{{labels: labels(labelName, "opensearch-dashboards")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "opensearch-dashboards chart"},
	{name: "SigNoz", category: catObserve, description: "Traces, metrics and logs",
		match: []rule{{labels: labels(labelName, "signoz", labelComponent, "signoz")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "signoz chart"},
	{name: "Thanos Query", category: catObserve, description: "Metrics across clusters",
		match: []rule{{labels: labels(labelName, "thanos", labelComponent, "query")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "thanos chart"},
	{name: "Jaeger", category: catObserve, description: "Distributed traces",
		match: []rule{{labels: labels(labelName, "jaeger")}},
		ports: []string{"http-query", "16686"}, path: rootPath,
		sources: "jaeger chart"},
	{name: "Zipkin", category: catObserve, description: "Distributed traces",
		match: []rule{{labels: labels(labelName, "zipkin")}},
		ports: []string{"http-query"}, path: "/zipkin/",
		sources: "zipkin chart"},
	{name: "Netdata", category: catObserve, description: "Live node and pod metrics",
		match: []rule{{labels: labels(labelApp, "netdata", "role", "parent")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "netdata chart (the parent Service)"},
	// Kubernetes
	{name: "Kubernetes Dashboard", category: catKubernetes, description: "Kubernetes web UI",
		match: []rule{
			{labels: labels(labelK8sApp, "kubernetes-dashboard")},
			{labels: labels(labelName, "kong", labelInstance, "kubernetes-dashboard")},
		},
		ports: []string{port80, port443}, path: rootPath,
		loginHint: "asks for a bearer token: kubectl create token <service-account> -n {ns} --context {context}",
		sources:   "minikube dashboard addon (dashboard-svc.yaml); upstream v2 manifest; kubernetes-dashboard v7 chart (kong-proxy)"},
	{name: "Headlamp", category: catKubernetes, description: "Kubernetes web UI",
		match: []rule{{labels: labels(labelName, "headlamp")}},
		ports: []string{portHTTP}, path: rootPath,
		loginHint: "asks for a service account token: kubectl create token {service} -n {ns} --context {context}, or press c to set a token credential",
		account:   "{service}",
		sources:   "headlamp chart; minikube headlamp addon (headlamp-service.yaml)"},
	{name: "YAKD", category: catKubernetes, description: "Kubernetes resources",
		match: []rule{{labels: labels(labelName, "yakd-dashboard")}},
		ports: []string{port80}, path: rootPath,
		sources: "minikube yakd addon (yakd-svc.yaml)"},
	{name: "Portainer", category: catKubernetes, description: "Container management",
		match: []rule{{labels: labels(labelName, "portainer")}},
		ports: []string{portHTTP}, path: rootPath,
		loginHint: "creates the admin user on the first visit",
		sources:   "portainer chart; minikube portainer addon"},
	{name: "Kubetail", category: catKubernetes, description: "Live logs",
		match: []rule{{labels: labels(labelName, "kubetail", labelComponent, "dashboard")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "kubetail chart; minikube kubetail addon (kubetail-dashboard.yaml.tmpl)"},
	// Delivery
	{name: "Argo CD", category: catDelivery, description: "GitOps delivery",
		match: []rule{{labels: labels(labelName, "argocd-server")}},
		ports: []string{portHTTPS, portHTTP}, path: rootPath,
		loginHint: "user admin, read the password with kubectl get secret --context {context} -n {ns} argocd-initial-admin-secret -o jsonpath='{.data.password}' | base64 -d",
		sources:   "argo-cd chart"},
	{name: "Flux Operator", category: catDelivery, description: "Flux web UI",
		match: []rule{{labels: labels(labelName, "flux-operator")}},
		ports: []string{portHTTPWeb}, path: rootPath,
		sources: "flux-operator chart"},
	{name: "Argo Workflows", category: catDelivery, description: "Workflow runs",
		match: []rule{{labels: labels(labelName, "argo-workflows-server")}},
		ports: []string{"2746"}, path: rootPath,
		sources: "argo-workflows chart (server runs plain HTTP with --secure=false)"},
	{name: "Argo Rollouts", category: catDelivery, description: "Progressive delivery",
		match: []rule{{labels: labels(labelName, "argo-rollouts", labelComponent, "rollouts-dashboard")}},
		ports: []string{portDashboard}, path: rootPath,
		sources: "argo-rollouts chart with dashboard.enabled"},
	{name: "Tekton Dashboard", category: catDelivery, description: "Pipeline runs",
		match: []rule{{labels: labels(labelApp, "tekton-dashboard", labelComponent, "dashboard")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "tekton dashboard release.yaml"},
	{name: "Jenkins", category: catDelivery, description: "Build server",
		match: []rule{{labels: labels(labelName, "jenkins", labelComponent, "jenkins-controller")}},
		ports: []string{portHTTP}, path: rootPath,
		loginHint: "user admin, read the password with kubectl get secret --context {context} -n {ns} {service} -o jsonpath='{.data.jenkins-admin-password}' | base64 -d",
		sources:   "jenkins chart"},
	{name: "Backstage", category: catDelivery, description: "Developer portal",
		match: []rule{{labels: labels(labelName, "backstage", labelComponent, "backstage")}},
		ports: []string{"http-backend", "7007"}, path: rootPath,
		sources: "backstage chart"},
	// Platform
	{name: "Harbor", category: catPlatform, description: "Container registry",
		match: []rule{{labels: labels(labelName, nameHarbor), nameIs: nameHarbor}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "harbor chart"},
	{name: "SonarQube", category: catPlatform, description: "Code quality",
		match: []rule{{labels: labels(labelApp, "sonarqube")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "sonarqube chart"},
	{name: "Rancher", category: catPlatform, description: "Cluster management",
		match: []rule{{labels: labels(labelApp, nameRancher, labelRelease, nameRancher), nameIs: nameRancher}},
		ports: []string{portHTTPS, portHTTP}, path: rootPath,
		loginHint: "asks for the bootstrap password, read with kubectl get secret --context {context} -n {ns} bootstrap-secret -o jsonpath='{.data.bootstrapPassword}' | base64 -d",
		sources:   "rancher chart"},
	{name: "Chaos Mesh", category: catPlatform, description: "Chaos experiments",
		match: []rule{{labels: labels(labelName, "chaos-mesh", labelComponent, "chaos-dashboard")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "chaos-mesh chart"},
	{name: "Kubemoot Dashboard", category: catPlatform, description: "Crews and moots",
		match: []rule{{labels: labels(labelName, "dashboard", labelPartOf, "kubemoot")}},
		ports: []string{portHTTP}, path: "/dashboard", host: entry.HostLocalhost, // pins its origin to http://localhost:<port>
		sources: "the kubemoot chart"},
	// Networking
	{name: "Kiali", category: catNetworking, description: "Service mesh view",
		match: []rule{{labels: labels(labelName, "kiali")}},
		ports: []string{portHTTP}, path: "/kiali",
		sources: "kiali-server chart"},
	{name: "Hubble UI", category: catNetworking, description: "Network flows",
		match: []rule{{labels: labels(labelK8sApp, "hubble-ui")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "cilium chart"},
	{name: "Linkerd Viz", category: catNetworking, description: "Mesh traffic",
		match: []rule{{labels: labels("linkerd.io/extension", "viz", labelPlainComponent, "web")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "linkerd-viz chart"},
	{name: "Consul", category: catNetworking, description: "Service catalog",
		match: []rule{{labels: labels(labelApp, "consul", labelPlainComponent, "ui")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "consul chart (the ui Service)"},
	// Cost
	{name: "OpenCost", category: catCost, description: "Cost allocation",
		match: []rule{{labels: labels(labelName, "opencost")}},
		ports: []string{"http-ui", "9090"}, path: rootPath,
		sources: "opencost chart"},
	{name: "Goldilocks", category: catCost, description: "Resource recommendations",
		match: []rule{{labels: labels(labelName, "goldilocks", labelComponent, "dashboard")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "goldilocks chart"},
	// Databases
	{name: "pgAdmin", category: catDatabases, description: "PostgreSQL admin",
		match: []rule{{labels: labels(labelName, "pgadmin4")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "runix pgadmin4 chart"},
	{name: "phpMyAdmin", category: catDatabases, description: "MySQL admin",
		match: []rule{{labels: labels(labelName, "phpmyadmin")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "bitnami phpmyadmin chart"},
	{name: "Mongo Express", category: catDatabases, description: "MongoDB admin",
		match: []rule{{labels: labels(labelName, "mongo-express", labelComponent, "mongo-express")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "cowboysysop mongo-express chart"},
	{name: "InfluxDB", category: catDatabases, description: "Time series UI",
		match: []rule{{labels: labels(labelName, "influxdb2")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "influxdata influxdb2 chart"},
	// Messaging
	{name: "RabbitMQ", category: catMessaging, description: "Management console",
		match: []rule{
			{labels: labels(labelComponent, "rabbitmq", labelPartOf, "rabbitmq")},
			{labels: labels(labelName, "rabbitmq")},
		},
		ports: []string{"management", "http-stats"}, path: rootPath,
		loginHint: "user and password, read with kubectl get secret --context {context} -n {ns} {service}-default-user -o jsonpath='{.data.password}' | base64 -d (the user is in the key username)",
		sources:   "rabbitmq cluster-operator source (service.go, label.go); bitnami rabbitmq chart"},
	{name: "Kafka UI", category: catMessaging, description: "Kafka clusters",
		match: []rule{{labels: labels(labelName, "kafka-ui")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "kafbat and provectus kafka-ui charts"},
	{name: "AKHQ", category: catMessaging, description: "Kafka clusters",
		match: []rule{{labels: labels(labelName, "akhq")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "akhq chart"},
	// Storage
	{name: "Longhorn", category: catStorage, description: "Volumes and backups",
		match: []rule{{labels: labels(labelApp, "longhorn-ui")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "longhorn chart"},
	{name: "MinIO Console", category: catStorage, description: "Object storage",
		match: []rule{{labels: labels(labelApp, "minio"), nameSuffix: "-console"}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "minio chart"},
	{name: "Rook Ceph Dashboard", category: catStorage, description: "Ceph storage",
		match: []rule{{labels: labels(labelApp, "rook-ceph-mgr"), nameSuffix: "-dashboard"}},
		ports: []string{"https-dashboard", "http-dashboard"}, path: rootPath,
		sources: "rook source (pkg/operator/ceph/cluster/mgr/spec.go makeDashboardService)"},
	{name: "Kasten K10", category: catStorage, description: "Backup and restore",
		match: []rule{{labels: labels(labelApp, "k10", labelComponent, "gateway")}},
		ports: []string{portHTTP}, path: "/k10/",
		loginHint: "asks for a token: kubectl create token k10-k10 -n {ns} --duration=24h --context {context}",
		account:   "k10-k10",
		sources:   "k10 chart (the gateway Service)"},
	// Security
	{name: "Keycloak", category: catSecurity, description: "Identity and access",
		match: []rule{{labels: labels(labelName, "keycloakx", labelComponent, portHTTP)}},
		ports: []string{portHTTP}, path: "/auth/admin",
		sources: "codecentric keycloakx chart"},
	{name: "Vault", category: catSecurity, description: "Secrets",
		match: []rule{{labels: labels(labelName, "vault")}},
		ports: []string{portHTTP, portHTTPS}, path: "/ui/",
		loginHint: "asks for a token (the root token from vault operator init) or the auth method you set up",
		sources:   "vault chart"},
	{name: "NeuVector", category: catSecurity, description: "Container security",
		match: []rule{{nameIs: "neuvector-service-webui"}},
		ports: []string{"8443"}, path: rootPath,
		sources: "neuvector core chart (the webui Service has a fixed name)"},
	{name: "Falcosidekick UI", category: catSecurity, description: "Falco events",
		match: []rule{{labels: labels(labelName, "falcosidekick", labelComponent, "ui")}},
		ports: []string{portHTTP}, path: "/ui/",
		sources: "falcosidekick chart with webui enabled"},
	{name: "Policy Reporter", category: catSecurity, description: "Kyverno policy results",
		match: []rule{{labels: labels(labelName, "policy-reporter-ui")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "policy-reporter chart with ui enabled"},
	// AI and data
	{name: "Open WebUI", category: catAI, description: "Chat with models",
		match: []rule{{labels: labels(labelName, "open-webui", labelComponent, "open-webui")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "open-webui chart"},
	{name: "Langfuse", category: catAI, description: "LLM traces",
		match: []rule{{labels: labels(labelName, "langfuse")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "langfuse chart (the web Service)"},
	{name: "MLflow", category: catAI, description: "Experiments and models",
		match: []rule{{labels: labels(labelApp, "mlflow", labelName, "mlflow")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "community-charts mlflow chart"},
	{name: "Ray Dashboard", category: catAI, description: "Ray cluster",
		match: []rule{{labels: labels("ray.io/node-type", "head", labelName, "kuberay")}},
		ports: []string{portDashboard, "8265"}, path: rootPath,
		sources: "kuberay source (common/service.go, utils/constant.go)"},
	{name: "JupyterHub", category: catAI, description: "Notebooks",
		match: []rule{{labels: labels(labelApp, "jupyterhub", labelComponent, "proxy-public")}},
		ports: []string{portHTTP}, path: rootPath,
		sources: "jupyterhub chart (proxy-public)"},
	{name: "Airflow", category: catAI, description: descPipelines,
		match: []rule{{labels: labels("tier", "airflow", labelPlainComponent, "api-server")}},
		ports: []string{"api-server"}, path: rootPath,
		sources: "apache airflow chart 1.x (Airflow 3 api-server)"},
	{name: "Kubeflow", category: catAI, description: "Central dashboard",
		match: []rule{{labels: labels(labelApp, "centraldashboard", labelName, "centraldashboard")}},
		ports: []string{port80}, path: rootPath,
		sources: "minikube kubeflow addon (kubeflow.yaml)"},
}

// Catalog returns the names of the apps the catalog knows, in table order, for the documentation and the tests.
func Catalog() []string {
	out := make([]string, 0, len(catalog))
	for i := range catalog {
		out = append(out, catalog[i].name)
	}
	return out
}

// Entry is one row of the catalog as documentation lists it.
type Entry struct {
	Name, Category, Description, Sources string
	// FoundBy, Ports and Path say how the row matches and what it opens.
	FoundBy, Ports, Path string
}

// foundBy describes the rules of a row in words, one alternative per rule.
func foundBy(rules []rule) string {
	var alts []string
	for _, r := range rules {
		var parts []string
		keys := make([]string, 0, len(r.labels))
		for k := range r.labels {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			parts = append(parts, "`"+k+"="+r.labels[k]+"`")
		}
		if r.nameIs != "" {
			parts = append(parts, "the Service named `"+r.nameIs+"`")
		}
		if r.nameSuffix != "" {
			parts = append(parts, "a Service named `*"+r.nameSuffix+"`")
		}
		alts = append(alts, strings.Join(parts, " and "))
	}
	return strings.Join(alts, "; or ")
}

// Rows returns the catalog's rows in table order, for the documentation and the tests.
func Rows() []Entry {
	out := make([]Entry, 0, len(catalog))
	for i := range catalog {
		a := &catalog[i]
		out = append(out, Entry{Name: a.name, Category: a.category, Description: a.description, Sources: a.sources,
			FoundBy: foundBy(a.match), Ports: strings.Join(a.ports, ", "), Path: a.path})
	}
	return out
}

// matches reports whether a Service called name with these labels is this rule's app.
func (r rule) matches(name string, have map[string]string) bool {
	for k, v := range r.labels {
		if have[k] != v {
			return false
		}
	}
	if r.nameIs != "" && name != r.nameIs {
		return false
	}
	return r.nameSuffix == "" || strings.HasSuffix(name, r.nameSuffix)
}

// appFor returns the catalog row a Service matches, or nil.
func appFor(name string, have map[string]string) *app {
	for i := range catalog {
		for _, r := range catalog[i].match {
			if r.matches(name, have) {
				return &catalog[i]
			}
		}
	}
	return nil
}

// port returns the first port of the app that the Service has, by name or number, in the form to forward: the name
// when the Service port has one, so a named target port resolves per pod. Empty when the Service has none of them.
func (a *app) port(u *unstructured.Unstructured) entry.PortRef {
	ports, _, _ := unstructured.NestedSlice(u.Object, "spec", "ports")
	for _, want := range a.ports {
		for _, p := range ports {
			m, _ := p.(map[string]any)
			if name, _ := m["name"].(string); name == want {
				return entry.PortRef(name)
			}
			if portNumber(m["port"]) == want {
				return entry.PortRef(want)
			}
		}
	}
	return ""
}

// headless reports whether the Service has no cluster address: it cannot be a dashboard's front door, and a chart
// that makes one beside the real Service would show the app twice.
func headless(u *unstructured.Unstructured) bool {
	ip, _, _ := unstructured.NestedString(u.Object, "spec", "clusterIP")
	return ip == headlessIP
}
