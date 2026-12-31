<p align="center">
  <a href="https://kubemoot.github.io/kubectl-deck/"><img src="docs/assets/deck-icon-color.svg" alt="kubectl deck documentation" width="120"></a>
</p>

# kubectl deck

[![Latest release](https://img.shields.io/github/v/release/kubemoot/kubectl-deck?sort=semver)](https://github.com/kubemoot/kubectl-deck/releases/latest) [![krew](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fraw.githubusercontent.com%2Fkubernetes-sigs%2Fkrew-index%2Fmaster%2Fplugins%2Fdeck.yaml&query=%24.spec.version&label=krew)](https://github.com/kubernetes-sigs/krew-index/blob/master/plugins/deck.yaml) [![Build status](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml?query=branch%3Amain) [![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18503/badge)](https://www.bestpractices.dev/projects/18503) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/kubemoot/kubectl-deck?label=openssf%20scorecard)](https://scorecard.dev/viewer/?uri=github.com/kubemoot/kubectl-deck)

**Every web UI your cluster runs, one keystroke away.**

`kubectl deck` lists the web UIs a cluster already runs (Grafana, Argo CD, Headlamp, Prometheus, your own Services) in
a terminal menu, and opens the one you pick in your browser.

- **Find.** Zero setup: a built-in catalog of more than 50 well-known apps, Homepage annotations your team may already use, and
  every HTTP Service in a namespace on demand.
- **Open.** Through the cluster's own route (HTTPRoute, Ingress, LoadBalancer) when one answers, or a port-forward on a
  stable local port when none does.
- **Stay up.** Forwards survive pod restarts, sleep and network changes, and `kubectl deck up -- ./test.sh` gives a
  script or a CI job its forwards and stops them when it ends.

deck is exactly as powerful as your kubeconfig, and no more: it uses only the access kubectl already has and installs
nothing in the cluster.

**Documentation: <https://kubemoot.github.io/kubectl-deck/>**

![A terminal runs kubectl deck. The menu lists Grafana and Headlamp in groups. The cursor moves to Headlamp and Enter opens it, and then the Headlamp interface appears in a browser. Back in the terminal, Enter on Grafana opens a Grafana dashboard in the browser.](docs/assets/deck-demo.gif)

## Quickstart

```sh
kubectl krew install deck
kubectl deck
```

Pick an entry with the arrows and Enter. No cluster with dashboards yet? The [tutorial](docs/tutorial.md) builds one on
kind in five minutes. Other ways to install, the signed release binaries among them: [docs/install.md](docs/install.md).

<!-- BEGIN sample -->
```text
Context prod-east                             enter Open           h Hide               q Quit                   ╥──┐┐┐ ╥──┐┐┐ ╓──┐┐┐ ╥╥┌┌┌
Cluster k8s.example.org:6443                  ^↵ o Favorite        d Delete                                      ║║║│││ ╟───   ║║║    ╟─┴┐┐┐
User    admin                                 / Filter             s Settings                                    ╨──┘┘┘ ╨──┘┘┘ ╙──┘┘┘ ╨╨╨┴┴┴
K8s     v1.35.1                               ↑↓ j/k Select        m Mouse on                                    vX.Y.Z
Page    Entries                               J/K ⇧↑↓ Reorder      ? Help
─ Entries [5]  ─────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────────
Observability                                                │ Grafana
> ● Grafana                      forward  up                 │ Dashboards and alerts
  ○ Prometheus                   forward                     │ kind    forward monitoring/svc/grafana
  ○ Alertmanager                 forward                     │ ports   local 3000, remote service
Platform                                                     │ opens   grafana.localhost:3000/
  ○ Argo CD                      url                         │ login   admin, password from monitoring/grafana
  ○ Headlamp                     forward                     │ from    annotation on Service grafana
                                                             │ state   ● answering
```
<!-- END sample -->

## Why deck, when you have kubectl and k9s

| You use | It is great at | deck adds |
|---------|----------------|-----------|
| `kubectl port-forward` | one forward, anywhere | finding the app, a stable port, forwards that survive restarts and sleep, the cluster's own route first |
| k9s | browsing and changing resources | a menu of web UIs, opened in the browser, with the login handled |
| kftray | saved forwards in a tray app | discovery with nothing to set up, routes first, a CLI for scripts and CI |
| Headlamp, Lens | a graphical cluster view | a fast terminal launcher; deck can open Headlamp for you |
| Homepage, Backstage | a team portal in the cluster | nothing to install; deck reads Homepage's annotations |

More in [docs/comparison.md](docs/comparison.md).

## In CI

```yaml
- uses: kubemoot/kubectl-deck/setup@<commit SHA>   # verifies the checksum and the Sigstore signature
- run: kubectl deck up grafana --context kind-ci -- ./integration-test.sh
```

The command gets `DECK_GRAFANA_URL`, waits until Grafana answers, and exits with the test's status. See
[GitHub Actions](docs/install.md#github-actions).

## How deck finds dashboards

1. **The built-in catalog**, by the standard chart labels of these apps:

<!-- BEGIN catalog -->
- **Observability**: Grafana, Prometheus, Alertmanager, Kibana, OpenSearch Dashboards, SigNoz, Thanos Query, Jaeger, Zipkin, Netdata
- **Kubernetes**: Kubernetes Dashboard, Headlamp, YAKD, Portainer, Kubetail
- **Delivery**: Argo CD, Flux Operator, Argo Workflows, Argo Rollouts, Tekton Dashboard, Jenkins, Backstage
- **Platform**: Harbor, SonarQube, Rancher, Chaos Mesh, Kubemoot Dashboard
- **Networking**: Kiali, Hubble UI, Linkerd Viz, Consul
- **Cost**: OpenCost, Goldilocks
- **Databases**: pgAdmin, phpMyAdmin, Mongo Express, InfluxDB
- **Messaging**: RabbitMQ, Kafka UI, AKHQ
- **Storage**: Longhorn, MinIO Console, Rook Ceph Dashboard, Kasten K10
- **Security**: Keycloak, Vault, NeuVector, Falcosidekick UI, Policy Reporter
- **AI and data**: Open WebUI, Langfuse, MLflow, Ray Dashboard, JupyterHub, Airflow, Kubeflow
<!-- END catalog -->

2. **Annotations on your Services**, for the whole team: deck reads [Homepage](https://gethomepage.dev)'s
   annotations and adds its own for the login ([docs/annotations.md](docs/annotations.md)).
3. **Your own settings**, for just you: links, commands, renames, pages ([docs/settings.md](docs/settings.md)).

How the menu works, every key and every command: [docs/usage.md](docs/usage.md) and [docs/commands.md](docs/commands.md).

## Production clusters

deck opens a cluster's sanctioned routes first and never adds access. For the people who hold admin access,
production mode, set per context, guards against slips: routes only, no credentials copied, forwards only when asked
for. It restricts nobody; RBAC stays the control. See
[docs/production.md](docs/production.md) and the [permissions](docs/permissions.md) each feature uses.

## Security

- deck starts in one context and never follows a later `kubectl config use-context`; the kubeconfig is never written.
- Forwards bind to loopback only, and each dashboard opens on its own `<name>.localhost` host, so dashboards share no
  cookies.
- Credentials stay in memory, are never logged or written, and can be sent as a header instead of copied.
- A link never takes a login with it, whether deck found the route or an annotation gave the address; logins ride only on
  deck's own forwards.
- Text from the cluster is untrusted: it is cleaned of terminal escape sequences before it is shown, and a credential
  annotation may name only a Secret or ServiceAccount in the annotated object's own namespace.
- Commands never run through a shell, and a settings file shared by a team can only name, group, order, hide, tag and
  describe entries, never add a command, a credential, an address or a port.

Releases are signed with Sigstore, carry build provenance and build byte for byte the same.
The threat model is in [docs/security.md](docs/security.md); report a vulnerability as [SECURITY.md](SECURITY.md) says.

## Feedback and help

deck is new, and your feedback shapes what comes next. Ask a question or share an idea in
[Discussions](https://github.com/kubemoot/kubectl-deck/discussions), report a bug from inside deck (press `!`, then `b`: deck shows what it fills in, never your cluster or settings, and
opens the issue form for you to submit), and see
the [roadmap](docs/roadmap.md). To work on deck: [CONTRIBUTING.md](CONTRIBUTING.md).

## Documentation

[Install](docs/install.md), [tutorial](docs/tutorial.md), [questions and answers](docs/faq.md),
[deck and other tools](docs/comparison.md), [usage](docs/usage.md), [how deck finds dashboards](docs/discovery.md),
[commands](docs/commands.md), [settings](docs/settings.md), [permissions](docs/permissions.md),
[production clusters](docs/production.md), [annotations](docs/annotations.md), [platforms](docs/platforms.md),
[direnv](docs/direnv.md), [troubleshooting](docs/troubleshooting.md), [security](docs/security.md),
[roadmap](docs/roadmap.md). To work on deck: [CONTRIBUTING.md](CONTRIBUTING.md) and [TESTING.md](TESTING.md).

## Why the name

A deck is the set of screens an operator watches, and deck is a menu of your cluster's web UIs and tools. It is also short
to type: `kubectl deck`.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
