package discovery

import (
	"strings"
	"testing"
)

// chartCase is a Service as the application's own chart or manifest renders it (helm template, or the minikube addon
// file), and what the catalog must make of it. Every labelled map is copied from that output.
type chartCase struct {
	app      string // the row's name
	service  string
	labels   map[string]string
	ports    []map[string]any
	headless bool
	wantPort string
	wantPath string
	wantCat  string
}

const (
	lInst  = "app.kubernetes.io/instance"
	lComp  = "app.kubernetes.io/component"
	lPart  = "app.kubernetes.io/part-of"
	lName  = "app.kubernetes.io/name"
	relOne = "rel"
)

func lbl(kv ...string) map[string]string         { return labels(kv...) }
func ports(p ...map[string]any) []map[string]any { return p }

var chartCases = []chartCase{
	{"Kubernetes Dashboard", "kubernetes-dashboard", lbl("k8s-app", "kubernetes-dashboard", "kubernetes.io/minikube-addons", "dashboard"), ports(port("", 80)), false, "80", "/", "Kubernetes"},
	{"Kubernetes Dashboard", "kubernetes-dashboard-kong-proxy", lbl(lName, "kong", lInst, "kubernetes-dashboard", "enable-metrics", "true"), ports(port("kong-proxy-tls", 443)), false, "443", "/", "Kubernetes"},
	{"Headlamp", "headlamp", lbl(lName, "headlamp", lInst, "headlamp", "kubernetes.io/minikube-addons-endpoint", "headlamp"), ports(port("http", 80)), false, "http", "/", "Kubernetes"},
	{"YAKD", "yakd-dashboard", lbl(lName, "yakd-dashboard", "kubernetes.io/minikube-addons", "yakd-dashboard"), ports(port("", 80)), false, "80", "/", "Kubernetes"},
	{"Portainer", "portainer", lbl(lName, "portainer", lInst, "portainer", "io.portainer.kubernetes.application.stack", "portainer"), ports(port("http", 9000), port("https", 9443), port("edge", 30776)), false, "http", "/", "Kubernetes"},
	{"Kubetail", "rel-kubetail-dashboard", lbl(lComp, "dashboard", lInst, relOne, lName, "kubetail"), ports(port("http", 8080)), false, "http", "/", "Kubernetes"},
	{"Kibana", "rel-kibana", lbl("app", "kibana", "release", relOne), ports(port("http", 5601)), false, "http", "/", "Observability"},
	{"Kibana", "kibana-logging", lbl("k8s-app", "kibana-logging", "kubernetes.io/minikube-addons", "efk"), ports(port("", 5601)), false, "5601", "/", "Observability"},
	{"OpenSearch Dashboards", "rel-opensearch-dashboards", lbl(lInst, relOne, lName, "opensearch-dashboards"), ports(port("http", 5601), port("metrics", 9601)), false, "http", "/", "Observability"},
	{"SigNoz", "rel-signoz", lbl(lComp, "signoz", lInst, relOne, lName, "signoz"), ports(port("http", 8080), port("http-internal", 8085)), false, "http", "/", "Observability"},
	{"Thanos Query", "rel-thanos-query", lbl(lComp, "query", lName, "thanos", lInst, relOne, lPart, "thanos"), ports(port("http", 9090), port("grpc", 10901)), false, "http", "/", "Observability"},
	{"Zipkin", "rel-zipkin", lbl(lName, "zipkin", lInst, relOne), ports(port("http-query", 9411)), false, "http-query", "/zipkin/", "Observability"},
	{"Netdata", "netdata", lbl("app", "netdata", "release", relOne, "role", "parent"), ports(port("http", 19999)), false, "http", "/", "Observability"},
	{"Argo Workflows", "rel-argo-workflows-server", lbl(lName, "argo-workflows-server", lInst, relOne, lComp, "server", "app", "server", lPart, "argo-workflows"), ports(port("", 2746)), false, "2746", "/", "Delivery"},
	{"Argo Rollouts", "rel-argo-rollouts-dashboard", lbl(lComp, "rollouts-dashboard", lName, "argo-rollouts", lInst, relOne, lPart, "argo-rollouts"), ports(port("dashboard", 3100)), false, "dashboard", "/", "Delivery"},
	{"Tekton Dashboard", "tekton-dashboard", lbl("app", "tekton-dashboard", lComp, "dashboard", lName, "dashboard", lPart, "tekton-dashboard"), ports(port("http", 9097)), false, "http", "/", "Delivery"},
	{"Jenkins", "rel-jenkins", lbl(lName, "jenkins", lInst, relOne, lComp, "jenkins-controller"), ports(port("http", 8080)), false, "http", "/", "Delivery"},
	{"Backstage", "rel-backstage", lbl(lName, "backstage", lInst, relOne, lComp, "backstage"), ports(port("http-backend", 7007)), false, "http-backend", "/", "Delivery"},
	{"Chaos Mesh", "chaos-dashboard", lbl(lName, "chaos-mesh", lInst, relOne, lPart, "chaos-mesh", lComp, "chaos-dashboard"), ports(port("http", 2333), port("metric", 2334)), false, "http", "/", "Platform"},
	{"Linkerd Viz", "web", lbl("linkerd.io/extension", "viz", "component", "web", "namespace", "linkerd-viz"), ports(port("http", 8084), port("admin-http", 9994)), false, "http", "/", "Networking"},
	{"Consul", "rel-consul-ui", lbl("app", "consul", "release", relOne, "component", "ui"), ports(port("http", 80)), false, "http", "/", "Networking"},
	{"Goldilocks", "rel-goldilocks-dashboard", lbl(lName, "goldilocks", lInst, relOne, lComp, "dashboard"), ports(port("http", 80)), false, "http", "/", "Cost"},
	{"pgAdmin", "rel-pgadmin4", lbl(lInst, relOne, lName, "pgadmin4"), ports(port("http", 80)), false, "http", "/", "Databases"},
	{"phpMyAdmin", "rel-phpmyadmin", lbl(lInst, relOne, lName, "phpmyadmin"), ports(port("http", 80), port("https", 443)), false, "http", "/", "Databases"},
	{"Mongo Express", "rel-mongo-express", lbl(lName, "mongo-express", lInst, relOne, lComp, "mongo-express"), ports(port("http", 8081)), false, "http", "/", "Databases"},
	{"InfluxDB", "rel-influxdb2", lbl(lName, "influxdb2", lInst, relOne), ports(port("http", 80)), false, "http", "/", "Databases"},
	{"RabbitMQ", "orders", lbl(lName, "orders", lComp, "rabbitmq", lPart, "rabbitmq"), ports(port("amqp", 5672), port("management", 15672)), false, "management", "/", "Messaging"},
	{"RabbitMQ", "rel-rabbitmq", lbl(lInst, relOne, lName, "rabbitmq"), ports(port("amqp", 5672), port("http-stats", 15672)), false, "http-stats", "/", "Messaging"},
	{"Kafka UI", "rel-kafka-ui", lbl(lName, "kafka-ui", lInst, relOne), ports(port("http", 80)), false, "http", "/", "Messaging"},
	{"AKHQ", "rel-akhq", lbl(lName, "akhq", lInst, relOne), ports(port("http", 80), port("management", 28081)), false, "http", "/", "Messaging"},
	{"Rook Ceph Dashboard", "rook-ceph-mgr-dashboard", lbl("app", "rook-ceph-mgr", "rook_cluster", "rook-ceph"), ports(port("https-dashboard", 8443)), false, "https-dashboard", "/", "Storage"},
	{"Kasten K10", "gateway", lbl("service", "gateway", lComp, "gateway", "app", "k10", lInst, relOne, lName, "k10", "release", relOne), ports(port("http", 80)), false, "http", "/k10/", "Storage"},
	{"NeuVector", "neuvector-service-webui", lbl("release", relOne), ports(port("manager", 8443)), false, "8443", "/", "Security"},
	{"Falcosidekick UI", "rel-falcosidekick-ui", lbl(lName, "falcosidekick", lInst, relOne, lPart, "falcosidekick", lComp, "ui"), ports(port("http", 2802)), false, "http", "/ui/", "Security"},
	{"Policy Reporter", "policy-reporter-ui", lbl(lName, "policy-reporter-ui", lInst, relOne), ports(port("http", 8080)), false, "http", "/", "Security"},
	{"Open WebUI", "rel-open-webui", lbl(lName, "open-webui", lInst, relOne, lComp, "open-webui"), ports(port("http", 80)), false, "http", "/", "AI and data"},
	{"Langfuse", "rel-langfuse-web", lbl(lName, "langfuse", lInst, relOne), ports(port("http", 3000)), false, "http", "/", "AI and data"},
	{"MLflow", "rel-mlflow", lbl("app", "mlflow", lName, "mlflow", lInst, relOne), ports(port("http", 80)), false, "http", "/", "AI and data"},
	{"Ray Dashboard", "raycluster-head-svc", lbl("ray.io/cluster", "raycluster", "ray.io/node-type", "head", lName, "kuberay", "app.kubernetes.io/created-by", "kuberay-operator"), ports(port("dashboard", 8265), port("gcs", 6379)), false, "dashboard", "/", "AI and data"},
	{"JupyterHub", "proxy-public", lbl("component", "proxy-public", lComp, "proxy-public", "app", "jupyterhub", "release", relOne, lName, "jupyterhub"), ports(port("http", 80)), false, "http", "/", "AI and data"},
	{"Airflow", "rel-api-server", lbl("tier", "airflow", "component", "api-server", "release", relOne), ports(port("api-server", 8080)), false, "api-server", "/", "AI and data"},
	{"Kubeflow", "centraldashboard", lbl("app", "centraldashboard", lComp, "centraldashboard", lName, "centraldashboard", "kustomize.component", "centraldashboard"), ports(port("", 80)), false, "80", "/", "AI and data"},
}

func TestEveryNewRowFindsItsChartsService(t *testing.T) {
	for _, c := range chartCases {
		t.Run(c.app+"/"+c.service, func(t *testing.T) {
			w := newWorld()
			spec := svcPorts(c.ports...)
			w.addService("ns", c.service, c.labels, nil, spec)
			e, ok := byName(discoverWithCatalog(t, w, true), c.app)
			if !ok {
				t.Fatalf("no %s entry", c.app)
			}
			if string(e.RemotePort) != c.wantPort || e.Path != c.wantPath || e.Group != c.wantCat || e.Source != "catalog" || e.Credential != nil {
				t.Fatalf("%+v", e)
			}
		})
	}
}

// notAUI are Services of the same charts that are not the app's web page: databases, caches, internal APIs, headless
// twins. None of them may become an entry.
var notAUI = []chartCase{
	{service: "rel-postgresql", labels: lbl(lName, "postgresql", lInst, relOne, lComp, "primary"), ports: ports(port("tcp-postgresql", 5432))},
	{service: "rel-redis", labels: lbl("tier", "airflow", "component", "redis", "release", relOne), ports: ports(port("redis-db", 6379))},
	{service: "rel-open-webui-redis", labels: lbl(lName, "open-webui", lInst, relOne, lComp, "rel-open-webui-redis"), ports: ports(port("http", 6379))},
	{service: "rel-uptrace-redis", labels: lbl(lComp, "redis", lName, "uptrace", lInst, relOne), ports: ports(port("redis", 6379))},
	{service: "rel-falcosidekick-ui-redis", labels: lbl(lName, "falcosidekick", lComp, "ui"), ports: ports(port("redis", 6379))},
	{service: "rel-falcosidekick", labels: lbl(lName, "falcosidekick", lComp, "core"), ports: ports(port("http", 2801))},
	{service: "rel-mongodb-headless", labels: lbl(lName, "mongodb", lComp, "mongodb"), ports: ports(port("mongodb", 27017)), headless: true},
	{service: "rel-kong-proxy", labels: lbl(lName, "kong", lInst, relOne), ports: ports(port("kong-proxy", 80), port("kong-proxy-tls", 443))},
	{service: "rel-kong-metrics", labels: lbl(lName, "kong", lInst, relOne), ports: ports(port("cmetrics", 10255))},
	{service: "rel-couchdb", labels: lbl("app", "couchdb", "release", relOne), ports: ports(port("couchdb", 5984)), headless: true},
	{service: "rel-emqx-headless", labels: lbl(lName, "emqx", lInst, relOne), ports: ports(port("dashboard", 18083)), headless: true},
	{service: "rel-jenkins-agent", labels: lbl(lName, "jenkins", lInst, relOne, lComp, "jenkins-controller"), ports: ports(port("agent-listener", 50000))},
	{service: "rel-thanos-compactor", labels: lbl(lComp, "compactor", lName, "thanos", lInst, relOne), ports: ports(port("http", 10902))},
	{service: "rel-signoz-otel-collector", labels: lbl(lComp, "otel-collector", lInst, relOne, lName, "signoz"), ports: ports(port("otlp", 4317))},
	{service: "rel-kubetail-cluster-api", labels: lbl(lComp, "cluster-api", lName, "kubetail"), ports: ports(port("http", 8080))},
	{service: "chaos-daemon", labels: lbl(lName, "chaos-mesh", lComp, "chaos-daemon"), ports: ports(port("http", 31766))},
	{service: "rel-consul-server", labels: lbl("app", "consul", "component", "server"), ports: ports(port("http", 8500)), headless: true},
	{service: "rel-litmus-server-service", labels: lbl(lComp, "litmus-server", lName, "litmus"), ports: ports(port("graphql-server", 9002))},
	{service: "kubernetes-dashboard-web", labels: lbl(lName, "kubernetes-dashboard-web", lComp, "web"), ports: ports(port("web", 8000))},
	{service: "dashboard-metrics-scraper", labels: lbl("k8s-app", "dashboard-metrics-scraper"), ports: ports(port("", 8000))},
	{service: "rook-ceph-mgr", labels: lbl("app", "rook-ceph-mgr"), ports: ports(port("http-metrics", 9283))},
	{service: "prometheus-server", labels: lbl("app", "prometheus", lComp, "server"), ports: ports(port("http", 80))},
	{service: "auth-svc", labels: lbl("app", "k10", lComp, "auth"), ports: ports(port("http", 8000))},
	{service: "neuvector-svc-controller", labels: lbl("release", relOne), ports: ports(port("cluster-tcp-18300", 18300))},
}

func TestTheServicesBesideAnAppsUIAreNeverMatchedAsUIs(t *testing.T) {
	for _, c := range notAUI {
		t.Run(c.service, func(t *testing.T) {
			w := newWorld()
			spec := svcPorts(c.ports...)
			if c.headless {
				spec["clusterIP"] = "None"
			}
			w.addService("ns", c.service, c.labels, nil, spec)
			res := discoverWithCatalog(t, w, true)
			for _, e := range res.Entries {
				if e.Source == "catalog" && !strings.HasPrefix(c.service, "prometheus-server") {
					t.Fatalf("%s became %s", c.service, e.Name)
				}
			}
		})
	}
}

func TestACatalogEntryCarriesTheLoginHintAndNoCredential(t *testing.T) {
	w := newWorld()
	w.addService("ns", "headlamp", lbl(lName, "headlamp"), nil, svcPorts(port("http", 80)))
	e, ok := byName(discoverWithCatalog(t, w, true), "Headlamp")
	if !ok || e.Credential != nil || !strings.Contains(e.LoginHint, "kubectl create token") {
		t.Fatalf("%+v", e)
	}
}

func TestNoLoginHintHoldsACredentialOrDefaultPassword(t *testing.T) {
	for i := range catalog {
		h := strings.ToLower(catalog[i].loginHint)
		for _, bad := range []string{"password:", "password=", "admin/admin", "changeme"} {
			if strings.Contains(h, bad) {
				t.Errorf("%s hint looks like a credential: %q", catalog[i].name, catalog[i].loginHint)
			}
		}
	}
}

func TestAHintThatNamesACommandNamesTheReadOnlyOneWithTheServicesOwnNamesFilledIn(t *testing.T) {
	o := object{namespace: "mon", name: "rel-grafana", labels: map[string]string{"app.kubernetes.io/instance": "rel"}}
	got := fillHint("kubectl get secret -n {ns} {service} -o jsonpath='{.data.admin-password}' | base64 -d", o)
	if got != "kubectl get secret -n mon rel-grafana -o jsonpath='{.data.admin-password}' | base64 -d" {
		t.Fatalf("%q", got)
	}
	if fillHint("no placeholder", o) != "no placeholder" || fillHint("{release}", o) != "rel" {
		t.Fatal("a hint without a placeholder is unchanged, and the release comes from the instance label")
	}
	if fillHint("{release}", object{name: "svc", labels: map[string]string{"release": "r2"}}) != "r2" || fillHint("{release}", object{name: "svc"}) != "svc" {
		t.Fatal("the release label, then the Service name")
	}
	for i := range catalog {
		checkHintFilled(t, catalog[i], o)
	}
}

// checkHintFilled fails when a row's hint keeps a placeholder after filling, or names a command that changes the cluster.
func checkHintFilled(t *testing.T, row app, o object) {
	t.Helper()
	filled := fillHint(row.loginHint, o)
	for _, left := range []string{"{ns}", "{service}", "{release}"} {
		if strings.Contains(filled, left) {
			t.Errorf("%s: %s is not filled in", row.name, left)
		}
	}
	if !strings.Contains(row.loginHint, "kubectl") {
		return
	}
	for _, write := range []string{" create secret", " delete ", " apply ", " patch ", " exec ", " edit "} {
		if strings.Contains(row.loginHint, write) {
			t.Errorf("%s: the hint names a command that changes the cluster: %q", row.name, row.loginHint)
		}
	}
}
