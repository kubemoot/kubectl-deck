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
never a command deck runs. When an entry has no login and the application asks for one, opening it says "no login is configured, so nothing was copied"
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
entry wins and keeps its plain name. An annotated HTTPRoute the cluster does not vouch for (see
[Security](security.md#public-routes)) drops nothing: it is listed as "name (namespace, not used)", disabled, with why. Two different Services of the same app are both listed, as "Grafana (one)" and
"Grafana (two)".

## Public routes to a Service

A Service that deck forwards to often has a public way in as well, set up for everyone: an HTTPRoute, an Ingress, a
LoadBalancer address or an Istio VirtualService. deck finds them for every forward entry (from the catalog, an annotation or
your file) and for `kubectl deck open svc/<name>`, annotated or not. It reads them through the dynamic client with your own
access; a resource the cluster does not have (no Gateway API, no Istio) or that your account may not list is skipped without
a word.

| Route | When it is one | Its address |
|-------|----------------|-------------|
| HTTPRoute (`gateway.networking.k8s.io/v1`) | a `backendRefs` entry names the Service, a Gateway accepted it with its references resolved, and it is in the Service's namespace or a ReferenceGrant allows it | `https://` and the first hostname without a wildcard, then the path of the first match of the rule that names the Service when it is a prefix; the other hostnames are listed in the detail pane |
| Ingress (`networking.k8s.io/v1`) | it is in the Service's namespace and a path's backend service is the Service, or its default backend | the host of that rule, `https` when a `tls` block names the host and `http` otherwise, and the path when it is a prefix |
| LoadBalancer Service | the Service is of type LoadBalancer | its `status.loadBalancer.ingress` IP or hostname on the Service port the entry names (else the first TCP port), `https` for 443, 8443 and a port named like `https`, the same rule as for a forward |
| VirtualService (`networking.istio.io/v1` or `v1beta1`) | it is in the Service's namespace and an http route's destination host is the Service: the short name, `name.namespace` or the full name | `https://` and the first host that is not a wildcard or a name inside the cluster, and the first `uri.prefix` match |

The entry's own `path` is added after the route's path. A route with no usable hostname has no address and is left out. A
LoadBalancer with no address yet is listed with that fact. A route that does not count (see
[public routes](security.md#public-routes)) is listed with why, gets no request and never opens.

deck checks that each route answers before it opens it. The route comes from the cluster your kubeconfig chose, which you
already trust with your access, so it is checked under the default `settings.checkLinks` of `"own"`, as it is with `"all"`.
A link an annotation or the catalog named is not: it needs `"all"` (see [the link check](security.md#the-link-check)). An
entry that reaches its page through the service proxy (`via: proxy`, or `--via proxy` on `open`) keeps that way: a route
that answers never changes it, and `p` in the menu opens it the same way. The checks are one HEAD request (one GET when the server refuses HEAD), no
credential, no redirect followed, at most 64 KiB read and 4 seconds, never a body. A route is **working** when it answers as a
web page: a 2xx or 3xx with `text/html`, a redirect, a 401, a 403 with a `WWW-Authenticate` header or a 403 with `text/html` (a page behind a login). A route that
answers as JSON, plain text or not at all is shown with what it said and is never opened by default. The checks run in the
background after the menu shows, a few at a time, and each row updates as its answer comes in; `r` checks again. `settings.checkLinks: "off"` turns off the routes and their checks, and the
rest of deck works as before.

**Which one opens.** Enter in the text UI, and `kubectl deck open <name>` or `svc/<name>`, open the first route that answered
the check in place of the port-forward and say so. A route opened this way carries no login: nothing is copied or sent,
and you sign in on the page. A route that was not checked never opens by default. `p` in the text UI and `--forward` on `open` force the port-forward. When no route
works, the forward opens, and deck says which routes there are and why each does not work: `open` on standard error, the
menu in its status line and `up` on standard error. An annotated HTTPRoute or Ingress is still its own link entry; an HTTPRoute
opens only when it passes the same checks, and keeps a login its annotation names from its own namespace. `open` with `--port` or `--path` opens the forward, because they name a port of the Service and a path on it.

**What an admin sees.** The detail pane and `list -o wide` and `-o json` give each route with its state and the facts deck can
read about why a page will not load. The facts from object status need no request and always show: pods not ready, a route
not accepted, an Ingress or LoadBalancer with no address, a cert-manager Certificate that is not Ready. The certificate's facts
from the handshake and the login wall come from the request, so they show only for a route that was checked.

- the Service has no ready endpoints (`0 of 2 pods ready`), from its EndpointSlices;
- an HTTPRoute that its Gateway did not accept, or whose references do not resolve, with the reason from `status.parents`;
- an Ingress with no address yet, and a LoadBalancer still pending;
- the certificate of an `https` route, from the TLS handshake: the issuer, `expires in 6 days (renew soon)` under 14 days,
  `expired 3 days ago`, a name that does not match the host, and an issuer this machine does not trust;
- a cert-manager `Certificate` for the route's Secret (the Ingress `tls` block, or the Gateway listener's certificate
  reference) that is not Ready, with its reason; no word when cert-manager is not installed;
- a login wall: a redirect to oauth2-proxy (`/oauth2/`), Dex (`/dex/`, or `/auth` with a `client_id`), Keycloak (`/realms/`),
  Authelia, Cloudflare Access (`cloudflareaccess.com`, `/cdn-cgi/access/`), Okta (`okta.com`, `oktapreview.com`,
  `/oauth2/v1/authorize`), Microsoft Entra ID (`login.microsoftonline.com`), Google (`accounts.google.com`), Auth0
  (`auth0.com`), Authentik (`/application/o/authorize`, `/if/flow/`) or Pomerium (`/.pomerium/`) is shown as
  `behind SSO (Dex)` and still counts as working, since it is the real way in for a person. deck reads only the host and
  the path of the redirect and the names of its query keys. A 401, or a 403 with `WWW-Authenticate`, that names no product
  is shown as `behind a login` and counts as working too.

See [security](security.md#public-routes) for the requests deck makes and the rights it uses.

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
