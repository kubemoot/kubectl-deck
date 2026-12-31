<p align="center">
  <a href="https://kubemoot.github.io/kubectl-deck/"><img src="docs/assets/deck-icon-color.svg" alt="kubectl deck documentation" width="120"></a>
</p>

# kubectl deck

[![Latest release](https://img.shields.io/github/v/release/kubemoot/kubectl-deck?sort=semver)](https://github.com/kubemoot/kubectl-deck/releases/latest) [![krew](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fraw.githubusercontent.com%2Fkubernetes-sigs%2Fkrew-index%2Fmaster%2Fplugins%2Fdeck.yaml&query=%24.spec.version&label=krew)](https://github.com/kubernetes-sigs/krew-index/blob/master/plugins/deck.yaml) [![Build status](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml?query=branch%3Amain) [![License: Apache 2.0](https://img.shields.io/github/license/kubemoot/kubectl-deck)](https://github.com/kubemoot/kubectl-deck/blob/main/LICENSE) [![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18503/badge)](https://www.bestpractices.dev/projects/18503) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/kubemoot/kubectl-deck?label=openssf%20scorecard)](https://scorecard.dev/viewer/?uri=github.com/kubemoot/kubectl-deck)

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

Pick an entry with the arrows and Enter, and it opens in your browser, signed in through the copied token when deck
knows the login. You annotate and configure nothing: discovery works with zero setup through the built-in catalog,
using only the access kubectl already has. A fresh install on an existing cluster writes no files. No cluster with
dashboards yet? The [tutorial](docs/tutorial.md) builds one on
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
   annotations and adds its own for the login ([docs/annotations.md](docs/annotations.md)):

   ```sh
   kubectl -n monitoring annotate service grafana \
     gethomepage.dev/enabled=true \
     gethomepage.dev/name=Grafana \
     gethomepage.dev/group=Monitoring \
     deck.kubemoot.org/credential=secret:grafana/admin-password \
     deck.kubemoot.org/user=admin
   ```

3. **Your own settings**, for just you: links, commands, renames, pages ([docs/settings.md](docs/settings.md)).

When you choose an entry, deck starts the port-forward, copies its login to the clipboard and clears it after a time (or, if you ask, [sends it for you](docs/usage.md#logging-in-without-the-clipboard)), and opens your browser. It
keeps the forward up when a pod is replaced, reconnects it after sleep or a network change, and it stops when you do. When the cluster refuses port-forwards but allows `get` on `services/proxy`, deck serves the page through the API server proxy instead and says so (see [docs/usage.md](docs/usage.md#when-the-cluster-refuses-a-port-forward)). When the Service also has a public way in (an
HTTPRoute, an Ingress, a LoadBalancer address or an Istio VirtualService, annotated or not) that the cluster vouches for
and that answered the check as a web page, deck opens that in place of the forward, without the login. A route found on the cluster you are talking to is checked by default (`"checkLinks": "off"` checks none); `p` in the menu and `--forward` on `open` force the forward. The detail pane and
`kubectl deck list -o wide` show each route and why a page may not load: pods not ready, a route its Gateway did not accept,
a certificate that ends soon, a login wall in front. See [how deck finds dashboards](docs/discovery.md#public-routes-to-a-service).

On a narrow terminal, a status line under the list says whether the selected forward's pods are ready, and Space opens a
panel with its details. `f` lists every forward that is up, and `s` there stops one, in this terminal or, after a
question, in another (only that forward stops).

Other commands: `kubectl deck list` (an aligned table, `-o wide` for more, `-o name` for scripts), `kubectl deck open grafana`,
`kubectl deck open svc/myservice -n foo` (any Service, workload or Pod),
`kubectl deck routes svc/grafana -n monitoring` (the public routes to a Service),
`kubectl deck stop grafana` or `stop --all` (end forwards, this terminal's or another's),
`kubectl deck annotate svc/grafana -n monitoring` (prints the annotations for a Service, for you to review),
`kubectl deck settings edit`, `kubectl deck completion zsh`. `kubectl deck open -n bar foo` opens the
entry foo in bar if there is one, else the Service foo. Every command has `--help` with examples;
[docs/commands.md](docs/commands.md) lists them all.

## How the menu is organized

Pages are tabs, pages hold groups, and groups hold entries. With no settings there is one page, All, and the groups
come from the catalog (Observability, Kubernetes, Delivery and so on).

- **Favorites.** Press `*` to mark the selected entry as its page's favorite. Press Ctrl+Enter or `o` to open the favorite, whatever is selected.
- **Groups.** Press `M` to move an entry to another group.
- **Settings.** Press `s` for the settings page in your browser: rename, hide, reorder, add your own entries and
  build pages.
- **Skins.** If you use k9s, deck uses your k9s skin. It also ships Dracula, Solarized (dark and light), Nord and Gruvbox: [Skins](docs/usage.md#skins).
- **Contexts.** Press `x` to switch deck's own session to another kubeconfig context. The kubeconfig is never written. While deck connects, `Esc` cancels.
- **Copy and mouse.** Press `y` to copy the selected entry's address, and `m` to turn the mouse off or on. The header says `Mouse on` or `Mouse off`, or `mouse off` beside `? help` where it shows no other key, and `m` leaves the status line as it is. With the mouse off, or with Shift+drag, the terminal selects text.
- **Services.** Press `.` to list every HTTP Service of the namespace, the way an empty menu offers them.
- **Commands.** Press `:` in the menu to type a deck command without leaving it: what you would type after `kubectl deck`, such as `status grafana`.
- **Help.** Press `?` for every key, grouped as Move around, Open, Look, Change, Arrange, and Help and quit. There, `w` opens deck on GitHub and `v` its releases.

## Production clusters

deck opens a cluster's sanctioned routes first and never adds access. For the people who hold admin access,
production mode, set per context, guards against slips: routes only, no credentials copied, forwards only when asked
for. It restricts nobody; RBAC stays the control. See
[docs/production.md](docs/production.md) and the [permissions](docs/permissions.md) each feature uses.

## Security

- deck starts in one context and never follows a later `kubectl config use-context`. Press `x` to switch deck's own
  session to another context; the kubeconfig is never written.
- Forwards bind to loopback only (`127.0.0.1` and `::1`), and each dashboard opens on its own
  `http://<name>.localhost:<port>` host, so dashboards share no
  cookies.
- Credentials stay in memory only long enough to use them, are never logged or written to a file, are cleared from the
  clipboard after a time if it still holds them, and can be sent as a header instead of copied.
- A link never takes a login with it, whether deck found the route or an annotation gave the address; logins ride only on
  deck's own forwards.
- Text from the cluster is untrusted: it is cleaned of terminal escape sequences before it is shown, and a credential
  annotation may name only a Secret or ServiceAccount in the annotated object's own namespace.
- Commands never run through a shell, and a settings file shared by a team can only name, group, order, hide, tag and
  describe entries, never add a command, a credential, an address or a port.

Releases are signed with Sigstore, carry build provenance and build byte for byte the same.
The threat model, what the clipboard cannot protect and what to do about it are in [docs/security.md](docs/security.md); report a vulnerability as [SECURITY.md](SECURITY.md) says.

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
