<p align="center">
  <a href="https://kubemoot.github.io/kubectl-deck/"><img src="docs/assets/deck-icon-color.svg" alt="kubectl deck documentation" width="120"></a>
</p>

# kubectl deck

[![Build status](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml?query=branch%3Amain) [![License: Apache 2.0](https://img.shields.io/github/license/kubemoot/kubectl-deck)](https://github.com/kubemoot/kubectl-deck/blob/main/LICENSE) [![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18503/badge)](https://www.bestpractices.dev/projects/18503) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/kubemoot/kubectl-deck?label=openssf%20scorecard)](https://scorecard.dev/viewer/?uri=github.com/kubemoot/kubectl-deck)

**Discover and open your web UIs. Never mind the details.**

`kubectl deck` lists the web UIs a cluster already runs (Grafana, Argo CD, Headlamp, Prometheus, your own Services) in
a terminal menu, and opens the one you pick in your browser.

- **Find.** More than 50 well-known apps with no setup, the Services your team annotated for Homepage, and any HTTP
  Service in a namespace when you ask.
- **Open.** Through the cluster's own route (HTTPRoute, Ingress, LoadBalancer) when the cluster has one it trusts and
  it answers, and otherwise through a port-forward on a stable local port that stays up.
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
paste. No cluster to try it on? [Build one on kind in five minutes](https://kubemoot.github.io/kubectl-deck/docs/tutorial/). [Other ways to
install](https://kubemoot.github.io/kubectl-deck/docs/install/).

<details>
<summary>The menu as text</summary>

<!-- BEGIN sample -->
```text
Context kind-deck-tutorial                    enter Open           h Hide               q Quit                   ╥──┐┐┐ ╥──┐┐┐ ╓──┐┐┐ ╥╥┌┌┌
Cluster 127.0.0.1:38443                       ^↵ o Favorite        d Delete                                      ║║║│││ ╟───   ║║║    ╟─┴┐┐┐
User    dev                                   / Filter             s Settings                                    ╨──┘┘┘ ╨──┘┘┘ ╙──┘┘┘ ╨╨╨┴┴┴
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

## Screenshots

The menu, with the details of the selected entry:

![The text UI on a small test cluster. The header shows the context, cluster, user, Kubernetes version and page, the key hints and the deck banner. The menu lists Headlamp, Hello and Grafana in groups with Grafana selected, and the details pane shows its Service, the address it opens, where the login is read from and the state of its pods.](docs/assets/deck-menu.png)

The forwards that are up (`f`):

![The forwards panel over the dimmed menu. It lists the forwards to Grafana and Hello, each with its Service, local port, the terminal that holds it, the time it started and the context, and the keys to select, scroll, stop and close.](docs/assets/deck-forwards.png)

The settings page (`s`):

![The settings page in a browser, on Entries. The categories are on the left, the list of your own entries with the buttons of the selected one is in the middle, and the form of a link entry named Runbooks is on the right, with its address, group, description and hotkey, and the Save changes and Discard changes buttons.](docs/assets/deck-settings.png)

## Why deck, when you have other tools

| Tool | Best at | deck adds |
|---------|----------------|-----------|
| `kubectl port-forward` | one forward, nothing to install | finding the app, a stable port, forwards that survive restarts and sleep, the cluster's own route first |
| k9s | browsing and changing resources | a menu of web UIs, opened in the browser, with the login handled |
| kftray | saved forwards in a tray app | discovery with nothing to set up, routes first, a CLI for scripts and CI |
| Headlamp, Lens | a graphical cluster view | a fast terminal launcher; deck can open Headlamp for you |
| Homepage, Backstage | a team portal in the cluster | nothing to install; deck reads Homepage's annotations |

More in the [comparison](https://kubemoot.github.io/kubectl-deck/docs/comparison/).

## Scripts and CI

```yaml
- uses: kubemoot/kubectl-deck/setup@<commit SHA>   # verifies the checksum and the Sigstore signature
- run: kubectl deck up grafana --context kind-ci -- ./integration-test.sh
```

deck waits until Grafana answers, runs your command with `DECK_GRAFANA_URL` set, stops the forward and exits with the
command's status. See [GitHub Actions](https://kubemoot.github.io/kubectl-deck/docs/install/#github-actions).

![A terminal runs kubectl deck up for Grafana with a curl command after two dashes: deck starts the forward, waits until Grafana answers, and curl prints 200. Then kubectl deck up with the env output prints the Grafana address as DECK_GRAFANA_URL and a ready line, and Ctrl+C stops the forward.](docs/assets/deck-ci.gif)

## How deck finds dashboards

deck builds its menu from three sources, and works before you set up any of them:

1. **A built-in catalog** of more than 50 well-known apps, found by their standard chart labels.
2. **Annotations** on your Services, the ones [Homepage](https://gethomepage.dev) uses, plus deck's own for the login.
3. **Your own settings**: links, commands, renames and pages, just for you.

When a Service has a route the cluster vouches for (an HTTPRoute, Ingress or LoadBalancer), deck opens it. Otherwise it
starts a port-forward that survives pod restarts, sleep and network changes. Details:
[how deck finds dashboards](https://kubemoot.github.io/kubectl-deck/docs/discovery/) and [annotations](https://kubemoot.github.io/kubectl-deck/docs/annotations/).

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
| `kubectl deck doctor grafana` | say why a page does not load, with a fix |
| `kubectl deck up grafana --context <name> -- ./test.sh` | run a command with its forwards, then stop them |
| `kubectl deck stop --all` | stop the forwards |
| `kubectl deck settings` | edit your settings in the browser |

Every command and flag: [commands](https://kubemoot.github.io/kubectl-deck/docs/commands/). The menu, skins and logins: [usage](https://kubemoot.github.io/kubectl-deck/docs/usage/).

## Production clusters

deck opens a cluster's public routes first and never adds access. Mark a context as production to guard people with admin access
against slips: routes only by default, no logins copied, forwards only when asked for. It restricts nobody; RBAC stays the control. See
[docs/production.md](https://kubemoot.github.io/kubectl-deck/docs/production/) and the [permissions](https://kubemoot.github.io/kubectl-deck/docs/permissions/) each feature uses.

![The menu in a context marked as production, with a red PRODUCTION banner over the header. Enter on Grafana is refused, with the reason that it has no public route. Then p starts the port-forward, and no login is copied.](docs/assets/deck-production.gif)

## Security

deck never writes your kubeconfig, forwards listen on loopback only, deck clears the clipboard after a set time, and a
link never carries a login. Releases are signed with Sigstore, carry build provenance and are
[checked after they are published](https://kubemoot.github.io/kubectl-deck/docs/acceptance/). The threat model is in
[security](https://kubemoot.github.io/kubectl-deck/docs/security/); [report vulnerabilities privately](SECURITY.md).

## Feedback and help

deck is new, and your feedback shapes what comes next. Ask a question or share an idea in
[Discussions](https://github.com/kubemoot/kubectl-deck/discussions), report a bug from inside deck (press `!`), and see
the [roadmap](https://kubemoot.github.io/kubectl-deck/docs/roadmap/). To work on deck, read [CONTRIBUTING.md](CONTRIBUTING.md) and [TESTING.md](TESTING.md).

## Documentation

Everything else, from install to troubleshooting, is in the [documentation](https://kubemoot.github.io/kubectl-deck/docs/).

For AI assistants: [llms.txt](https://kubemoot.github.io/kubectl-deck/llms.txt) maps these docs, and [llms-full.txt](https://kubemoot.github.io/kubectl-deck/llms-full.txt) holds them all in one file.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
