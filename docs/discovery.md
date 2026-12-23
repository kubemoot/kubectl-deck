---
title: "How deck finds dashboards"
linkTitle: "Discovery"
weight: 30
description: "How deck builds its menu from the catalog, annotations and your JSON file."
aliases: ["/discovery.html"]
---

# How deck finds dashboards

deck builds its menu from three sources. All three are optional, and they stack: each later one wins over the ones
before it.

| Order | Source | Who writes it | Where it lives |
|-------|--------|---------------|----------------|
| 1 | **The built-in catalog** | deck | in the binary: a table of well-known dashboards found by their standard labels |
| 2 | **Annotations** | whoever owns the objects | on Services, HTTPRoutes and Ingresses in the cluster |
| 3 | **The JSON file** | you | your settings folder |

A Service the catalog finds and that also carries annotations becomes one entry: the annotation's values win and
the catalog fills in what the annotation leaves out (the port, the path, the group, the description). A discovered
entry from either source can then be overridden field by field in your file.

## When to use which

- **You cannot write to the cluster, or you only visit it** (a shared or production cluster, a read-only role): rely
  on the catalog for what it knows and the JSON file for the rest. Nothing in the cluster changes.
- **A team owns the cluster**: annotate the Services once, so every person who runs deck sees the same menu with the
  same names, groups and credentials, and nobody has to maintain a file.
- **Something is yours alone** (a link to a service outside the cluster, a command, a different local port, a rename,
  a hidden entry): the JSON file.

## 1. The built-in catalog

deck lists Services (metadata only) and recognizes the well-known dashboards below by their standard labels. A
catalog entry is a port-forward to the Service, with the app's usual port and path, a group and a description. It
has no credential: deck does not know where an application keeps its password, and you add one with an
[override](#3-the-json-file) or an annotation.

Some rows carry a login hint: plain text on how the application signs in (for example that Headlamp asks for a service
account token). The detail pane shows it as "login" while the entry has no credential, and it is never a credential and
never a command deck runs. When an entry has no login, opening it says "no login is configured, so nothing was copied"
and leaves your clipboard alone. Each row below names where it was confirmed: the application's Helm chart rendered with
`helm template`, its official manifests, or the minikube addon manifests.

A Service must carry the labels in the table (and, where the table says so, have the name). A Service with no
cluster address (a headless Service) or without the app's port is skipped, so a chart that makes a second Service
for the same app does not show it twice.

<!-- BEGIN catalog -->
| App | Category | Found by | Port, first that exists | Path | Confirmed from |
|-----|----------|----------|-------------------------|------|----------------|
| Grafana | Observability | `app.kubernetes.io/name=grafana` | `service`, `http-web` | `/` | grafana chart |
| Prometheus | Observability | `app.kubernetes.io/component=server` and `app.kubernetes.io/name=prometheus`; or `app.kubernetes.io/part-of=kube-prometheus-stack` and a Service named `*-prometheus` | `http`, `http-web` | `/` | prometheus and kube-prometheus-stack charts |
| Alertmanager | Observability | `app.kubernetes.io/name=alertmanager`; or `app.kubernetes.io/part-of=kube-prometheus-stack` and a Service named `*-alertmanager` | `http`, `http-web` | `/` | alertmanager and kube-prometheus-stack charts |
| Kibana | Observability | `app=kibana`; or `k8s-app=kibana-logging` | `http`, `5601` | `/` | elastic kibana chart; minikube efk addon (kibana-svc.yaml) |
| OpenSearch Dashboards | Observability | `app.kubernetes.io/name=opensearch-dashboards` | `http` | `/` | opensearch-dashboards chart |
| SigNoz | Observability | `app.kubernetes.io/component=signoz` and `app.kubernetes.io/name=signoz` | `http` | `/` | signoz chart |
| Thanos Query | Observability | `app.kubernetes.io/component=query` and `app.kubernetes.io/name=thanos` | `http` | `/` | thanos chart |
| Jaeger | Observability | `app.kubernetes.io/name=jaeger` | `http-query`, `16686` | `/` | jaeger chart |
| Zipkin | Observability | `app.kubernetes.io/name=zipkin` | `http-query` | `/zipkin/` | zipkin chart |
| Netdata | Observability | `app=netdata` and `role=parent` | `http` | `/` | netdata chart (the parent Service) |
| Kubernetes Dashboard | Kubernetes | `k8s-app=kubernetes-dashboard`; or `app.kubernetes.io/instance=kubernetes-dashboard` and `app.kubernetes.io/name=kong` | `80`, `443` | `/` | minikube dashboard addon (dashboard-svc.yaml); upstream v2 manifest; kubernetes-dashboard v7 chart (kong-proxy) |
| Headlamp | Kubernetes | `app.kubernetes.io/name=headlamp` | `http` | `/` | headlamp chart; minikube headlamp addon (headlamp-service.yaml) |
| YAKD | Kubernetes | `app.kubernetes.io/name=yakd-dashboard` | `80` | `/` | minikube yakd addon (yakd-svc.yaml) |
| Portainer | Kubernetes | `app.kubernetes.io/name=portainer` | `http` | `/` | portainer chart; minikube portainer addon |
| Kubetail | Kubernetes | `app.kubernetes.io/component=dashboard` and `app.kubernetes.io/name=kubetail` | `http` | `/` | kubetail chart; minikube kubetail addon (kubetail-dashboard.yaml.tmpl) |
| Argo CD | Delivery | `app.kubernetes.io/name=argocd-server` | `https`, `http` | `/` | argo-cd chart |
| Flux Operator | Delivery | `app.kubernetes.io/name=flux-operator` | `http-web` | `/` | flux-operator chart |
| Argo Workflows | Delivery | `app.kubernetes.io/name=argo-workflows-server` | `2746` | `/` | argo-workflows chart (server runs plain HTTP with --secure=false) |
| Argo Rollouts | Delivery | `app.kubernetes.io/component=rollouts-dashboard` and `app.kubernetes.io/name=argo-rollouts` | `dashboard` | `/` | argo-rollouts chart with dashboard.enabled |
| Tekton Dashboard | Delivery | `app=tekton-dashboard` and `app.kubernetes.io/component=dashboard` | `http` | `/` | tekton dashboard release.yaml |
| Jenkins | Delivery | `app.kubernetes.io/component=jenkins-controller` and `app.kubernetes.io/name=jenkins` | `http` | `/` | jenkins chart |
| Backstage | Delivery | `app.kubernetes.io/component=backstage` and `app.kubernetes.io/name=backstage` | `http-backend`, `7007` | `/` | backstage chart |
| Harbor | Platform | `app.kubernetes.io/name=harbor` and the Service named `harbor` | `http` | `/` | harbor chart |
| SonarQube | Platform | `app=sonarqube` | `http` | `/` | sonarqube chart |
| Rancher | Platform | `app=rancher` and `release=rancher` and the Service named `rancher` | `https`, `http` | `/` | rancher chart |
| Chaos Mesh | Platform | `app.kubernetes.io/component=chaos-dashboard` and `app.kubernetes.io/name=chaos-mesh` | `http` | `/` | chaos-mesh chart |
| Kubemoot Dashboard | Platform | `app.kubernetes.io/name=dashboard` and `app.kubernetes.io/part-of=kubemoot` | `http` | `/dashboard` | the kubemoot chart |
| Kiali | Networking | `app.kubernetes.io/name=kiali` | `http` | `/kiali` | kiali-server chart |
| Hubble UI | Networking | `k8s-app=hubble-ui` | `http` | `/` | cilium chart |
| Linkerd Viz | Networking | `component=web` and `linkerd.io/extension=viz` | `http` | `/` | linkerd-viz chart |
| Consul | Networking | `app=consul` and `component=ui` | `http` | `/` | consul chart (the ui Service) |
| OpenCost | Cost | `app.kubernetes.io/name=opencost` | `http-ui`, `9090` | `/` | opencost chart |
| Goldilocks | Cost | `app.kubernetes.io/component=dashboard` and `app.kubernetes.io/name=goldilocks` | `http` | `/` | goldilocks chart |
| pgAdmin | Databases | `app.kubernetes.io/name=pgadmin4` | `http` | `/` | runix pgadmin4 chart |
| phpMyAdmin | Databases | `app.kubernetes.io/name=phpmyadmin` | `http` | `/` | bitnami phpmyadmin chart |
| Mongo Express | Databases | `app.kubernetes.io/component=mongo-express` and `app.kubernetes.io/name=mongo-express` | `http` | `/` | cowboysysop mongo-express chart |
| InfluxDB | Databases | `app.kubernetes.io/name=influxdb2` | `http` | `/` | influxdata influxdb2 chart |
| RabbitMQ | Messaging | `app.kubernetes.io/component=rabbitmq` and `app.kubernetes.io/part-of=rabbitmq`; or `app.kubernetes.io/name=rabbitmq` | `management`, `http-stats` | `/` | rabbitmq cluster-operator source (service.go, label.go); bitnami rabbitmq chart |
| Kafka UI | Messaging | `app.kubernetes.io/name=kafka-ui` | `http` | `/` | kafbat and provectus kafka-ui charts |
| AKHQ | Messaging | `app.kubernetes.io/name=akhq` | `http` | `/` | akhq chart |
| Longhorn | Storage | `app=longhorn-ui` | `http` | `/` | longhorn chart |
| MinIO Console | Storage | `app=minio` and a Service named `*-console` | `http` | `/` | minio chart |
| Rook Ceph Dashboard | Storage | `app=rook-ceph-mgr` and a Service named `*-dashboard` | `https-dashboard`, `http-dashboard` | `/` | rook source (pkg/operator/ceph/cluster/mgr/spec.go makeDashboardService) |
| Kasten K10 | Storage | `app=k10` and `app.kubernetes.io/component=gateway` | `http` | `/k10/` | k10 chart (the gateway Service) |
| Keycloak | Security | `app.kubernetes.io/component=http` and `app.kubernetes.io/name=keycloakx` | `http` | `/auth/admin` | codecentric keycloakx chart |
| Vault | Security | `app.kubernetes.io/name=vault` | `http`, `https` | `/ui/` | vault chart |
| NeuVector | Security | the Service named `neuvector-service-webui` | `8443` | `/` | neuvector core chart (the webui Service has a fixed name) |
| Falcosidekick UI | Security | `app.kubernetes.io/component=ui` and `app.kubernetes.io/name=falcosidekick` | `http` | `/ui/` | falcosidekick chart with webui enabled |
| Policy Reporter | Security | `app.kubernetes.io/name=policy-reporter-ui` | `http` | `/` | policy-reporter chart with ui enabled |
| Open WebUI | AI and data | `app.kubernetes.io/component=open-webui` and `app.kubernetes.io/name=open-webui` | `http` | `/` | open-webui chart |
| Langfuse | AI and data | `app.kubernetes.io/name=langfuse` | `http` | `/` | langfuse chart (the web Service) |
| MLflow | AI and data | `app=mlflow` and `app.kubernetes.io/name=mlflow` | `http` | `/` | community-charts mlflow chart |
| Ray Dashboard | AI and data | `app.kubernetes.io/name=kuberay` and `ray.io/node-type=head` | `dashboard`, `8265` | `/` | kuberay source (common/service.go, utils/constant.go) |
| JupyterHub | AI and data | `app=jupyterhub` and `app.kubernetes.io/component=proxy-public` | `http` | `/` | jupyterhub chart (proxy-public) |
| Airflow | AI and data | `component=api-server` and `tier=airflow` | `api-server` | `/` | apache airflow chart 1.x (Airflow 3 api-server) |
| Kubeflow | AI and data | `app=centraldashboard` and `app.kubernetes.io/name=centraldashboard` | `80` | `/` | minikube kubeflow addon (kubeflow.yaml) |
<!-- END catalog -->

Each row comes from the application's upstream Helm chart, rendered and read, or from its documentation. An
installation that changes the labels or the Service names needs an annotation or an override. Kubernetes Dashboard is
not listed: its chart could not be confirmed, so add it yourself with an annotation or an entry in your file.

To turn the catalog off, set it in the [settings file](settings.md):

```json
{ "settings": { "catalog": false } }
```

Annotated objects and your file entries still work.

### How the catalog is kept current

Each row records where it was confirmed: the Helm chart (repository, name and the version it was confirmed at, with the values the row needs) or the manifest, in `internal/discovery/sources.go`. A weekly workflow renders every chart at its latest version with `helm template` and checks that the row still finds a Service by its labels and has one of its ports; it fails and opens one issue listing the rows that drifted, with the old and new values. Run `make catalog-drift` to do the same on your machine (it needs helm and network access). The path of a row cannot be known from a render and is not checked.

## 2. Annotations

Annotate a Service, an HTTPRoute or an Ingress. deck follows [Homepage](https://gethomepage.dev)'s names and adds its
own. The full list is in the [annotations reference](annotations.md).

```yaml
apiVersion: v1
kind: Service
metadata:
  name: grafana
  namespace: monitoring
  annotations:
    gethomepage.dev/enabled: "true"
    gethomepage.dev/name: "Team Grafana"
    gethomepage.dev/group: "Monitoring"
    deck.kubemoot.org/target-port: "3000"
    deck.kubemoot.org/local-port: "3000"
    deck.kubemoot.org/path: "/d/home"
    deck.kubemoot.org/user: "admin"
    deck.kubemoot.org/credential: "secret:grafana-admin/admin-password"
```

An annotation is untrusted input: deck validates every value, and a credential may name only a Secret or
ServiceAccount in the object's own namespace. See [security](security.md).

### One dashboard, one entry

When a catalog match is also published by an annotated route, deck lists it once. A catalog entry is dropped when its
Service is a backend (an HTTPRoute `backendRefs` entry, or an Ingress backend service) of any route or ingress deck
lists from annotations, or when an annotated or configured entry already forwards to the same Service. The annotated
entry wins and keeps its plain name. Two different Services of the same app are both listed, as "Grafana (one)" and
"Grafana (two)".

## 3. The JSON file

Every field an entry has can be overridden for a discovered entry, whether the catalog or an annotation found it. The
override is matched by the name the entry was discovered under. The same Grafana as above, from the file:

```json
{
  "$schema": "https://kubemoot.github.io/kubectl-deck/settings.schema.json",
  "overrides": [
    {
      "name": "Grafana",
      "rename": "Team Grafana",
      "group": "Monitoring",
      "remotePort": 3000,
      "localPort": 3000,
      "path": "/d/home",
      "user": "admin",
      "credential": { "source": "secret", "name": "grafana-admin", "key": "admin-password" }
    }
  ]
}
```

| Annotation | Override field |
|------------|----------------|
| `gethomepage.dev/name` | `rename` |
| `gethomepage.dev/group`, `gethomepage.dev/description` | `group`, `description` |
| `deck.kubemoot.org/target-port` | `remotePort` |
| `deck.kubemoot.org/local-port` | `localPort` |
| `deck.kubemoot.org/path` | `path` |
| `deck.kubemoot.org/host` | `host` |
| `deck.kubemoot.org/user` | `user` |
| `deck.kubemoot.org/credential` | `credential` (a file may also use `token` with a lifetime, `command` and `env`, which an annotation cannot) |
| `gethomepage.dev/href` | `kind: "url"` with `url` |

An override can also set `kind`, `namespace`, `target`, `command`, `context` and `hide`. A change of kind drops
the fields of the old kind. This turns a catalog forward into a link to where the application is published:

```json
{ "overrides": [ { "name": "Argo CD", "kind": "url", "url": "https://argocd.example.org/" } ] }
```

And this adds a dashboard the catalog does not know, as an entry of your own:

```json
{ "entries": [ { "name": "Team wiki", "kind": "forward", "namespace": "docs", "target": "svc/wiki", "remotePort": "http" } ] }
```

Overrides follow the rules entries and annotations follow: a target is `svc/<name>`, `deploy/<name>`, `rs/<name>`, `sts/<name>`, `ds/<name>`, `pod/<name>` or a label
selector, a `url` is an `http` or `https` address, a `path` starts with one slash, and a value that breaks a rule is
an error when the file is validated (`kubectl deck settings validate`). A kind change that leaves out what the new
kind needs shows the entry as disabled, with the reason.

## Why the menu may be shorter than you expect

The menu notes say what deck could not read (a namespace your account cannot list) and whether the catalog was on.
A catalog row matches by label, so a chart that renames its labels or Services needs an annotation or an override.
Run `kubectl deck list --output wide` to see where each entry came from (`catalog`, `annotation`, `settings` or
`override`; the detail pane adds the object, such as "annotation on HTTPRoute grafana"), or `--output json` for its finer
`source`: `catalog`, `service`, `ingress`, `httproute`, `file` or `override`. deck lists a route or an ingress only when
it carries the annotation, so both read as `annotation`.
