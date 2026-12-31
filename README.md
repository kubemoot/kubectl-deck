<p align="center">
  <a href="https://kubemoot.github.io/kubectl-deck/"><img src="docs/assets/deck-icon-color.svg" alt="kubectl deck documentation" width="120"></a>
</p>

# kubectl deck

[![Latest release](https://img.shields.io/github/v/release/kubemoot/kubectl-deck?sort=semver)](https://github.com/kubemoot/kubectl-deck/releases/latest) [![krew](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fraw.githubusercontent.com%2Fkubernetes-sigs%2Fkrew-index%2Fmaster%2Fplugins%2Fdeck.yaml&query=%24.spec.version&label=krew)](https://github.com/kubernetes-sigs/krew-index/blob/master/plugins/deck.yaml) [![Build status](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml?query=branch%3Amain) [![License: Apache 2.0](https://img.shields.io/github/license/kubemoot/kubectl-deck)](https://github.com/kubemoot/kubectl-deck/blob/main/LICENSE) [![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18503/badge)](https://www.bestpractices.dev/projects/18503) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/kubemoot/kubectl-deck?label=openssf%20scorecard)](https://scorecard.dev/viewer/?uri=github.com/kubemoot/kubectl-deck)

**Every web UI your cluster runs, one keystroke away.**

`kubectl deck` lists the web UIs a cluster already runs (Grafana, Argo CD, Headlamp, Prometheus, your own Services) in
a terminal menu, and opens the one you pick in your browser.

- **Find.** More than 50 well-known apps with no setup, the Services your team annotated for Homepage, and any HTTP
  Service in a namespace when you ask.
- **Open.** Through the cluster's own route (HTTPRoute, Ingress, LoadBalancer) when one answers, or a port-forward on a
  stable local port when none does.
- **Stay up.** Forwards reconnect after pod restarts, sleep and network changes.

deck uses your kubeconfig's access, adds none, and installs nothing in the cluster.
[Documentation](https://kubemoot.github.io/kubectl-deck/docs/)

![A terminal runs kubectl deck. The menu lists Grafana and Headlamp in groups. The cursor moves to Headlamp and Enter opens it, and then the Headlamp interface appears in a browser. Back in the terminal, Enter on Grafana opens a Grafana dashboard in the browser.](docs/assets/deck-demo.gif)

## Quickstart

```sh
kubectl krew install deck
kubectl deck
```

Pick an entry and press Enter: it opens in your browser. If deck knows the login, it copies the password for you to
paste. No cluster to try it on? [Build one on kind in five minutes](docs/tutorial.md). [Other ways to
install](docs/install.md).

<details>
<summary>The menu as text</summary>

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

</details>

## Why deck, when you have other tools

| Tool | Best at | deck adds |
|---------|----------------|-----------|
| `kubectl port-forward` | one forward, nothing to install | finding the app, a stable port, forwards that survive restarts and sleep, the cluster's own route first |
| k9s | browsing and changing resources | a menu of web UIs, opened in the browser, with the login handled |
| kftray | saved forwards in a tray app | discovery with nothing to set up, routes first, a CLI for scripts and CI |
| Headlamp, Lens | a graphical cluster view | a fast terminal launcher; deck can open Headlamp for you |
| Homepage, Backstage | a team portal in the cluster | nothing to install; deck reads Homepage's annotations |

More in the [comparison](docs/comparison.md).

## Scripts and CI

```yaml
- uses: kubemoot/kubectl-deck/setup@<commit SHA>   # verifies the checksum and the Sigstore signature
- run: kubectl deck up grafana --context kind-ci -- ./integration-test.sh
```

deck waits until Grafana answers, runs your command with `DECK_GRAFANA_URL` set, stops the forward and exits with the
command's status. See [GitHub Actions](docs/install.md#github-actions).

## How deck finds dashboards

deck builds its menu from three sources, and works before you set up any of them:

1. **A built-in catalog** of more than 50 well-known apps, found by their standard chart labels.
2. **Annotations** on your Services, the ones [Homepage](https://gethomepage.dev) uses, plus deck's own for the login.
3. **Your own settings**: links, commands, renames and pages, just for you.

When a Service has a route the cluster vouches for (an HTTPRoute, Ingress or LoadBalancer), deck opens it. Otherwise it
starts a port-forward that survives pod restarts, sleep and network changes. Details:
[how deck finds dashboards](docs/discovery.md) and [annotations](docs/annotations.md).

<details>
<summary>The apps in the catalog</summary>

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

</details>

## Using deck

The menu starts as one list. Tabs are optional: add your own in the settings to arrange the apps the way you work.

| In the menu | Key |
|-------------|-----|
| Open the selected entry | `Enter` |
| Open by port-forward instead of its route | `p` |
| Filter the list | `/` |
| Show the forwards that are up | `f` |
| List every HTTP Service of the namespace | `.` |
| Switch to another context | `x` |
| Copy the entry's address | `y` |
| Settings, in your browser | `s` |
| Every key | `?` |
| Quit | `q` |

| Command | What it does |
|---------|--------------|
| `kubectl deck` | open the menu |
| `kubectl deck list` | list what deck found (`-o wide` for routes and states) |
| `kubectl deck open grafana` | open an entry, or any Service as `svc/<name> -n <namespace>` |
| `kubectl deck up grafana --context <name> -- ./test.sh` | run a command with its forwards, then stop them |
| `kubectl deck stop --all` | stop the forwards |
| `kubectl deck settings` | edit your settings in the browser |

Every command and flag: [commands](docs/commands.md). The menu, skins and logins: [usage](docs/usage.md).

## Production clusters

deck opens a cluster's public routes first and never adds access. Mark a context as production to guard people with admin access
against slips: routes only by default, no logins copied, forwards only when asked for. It restricts nobody; RBAC stays the control. See
[docs/production.md](docs/production.md) and the [permissions](docs/permissions.md) each feature uses.

## Security

deck never writes your kubeconfig, forwards listen on loopback only, deck clears the clipboard after a set time, and a
link never carries a login. Releases are signed with Sigstore and carry build provenance. The threat model is in
[security](docs/security.md); [report vulnerabilities privately](SECURITY.md).

## Feedback and help

deck is new, and your feedback shapes what comes next. Ask a question or share an idea in
[Discussions](https://github.com/kubemoot/kubectl-deck/discussions), report a bug from inside deck (press `!`), and see
the [roadmap](docs/roadmap.md). To work on deck, read [CONTRIBUTING.md](CONTRIBUTING.md) and [TESTING.md](TESTING.md).

## Documentation

Everything else, from install to troubleshooting, is in the [documentation](https://kubemoot.github.io/kubectl-deck/docs/).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
