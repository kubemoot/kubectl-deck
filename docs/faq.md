---
title: "Questions and answers"
linkTitle: "FAQ"
weight: 13
description: "Short answers to what people ask about kubectl deck."
aliases: ["/faq.html"]
faq: true
---

# Questions and answers

## What is kubectl deck?

kubectl deck is a kubectl plugin with a terminal menu. It lists the web UIs a Kubernetes cluster runs, such as Grafana,
Argo CD, Headlamp and Prometheus, and opens the one you pick in your browser, through the cluster's own route when one
answers or a port-forward when none does.

## How do I install kubectl deck?

Run `kubectl krew install deck`, then `kubectl deck`. Signed release archives for Linux, macOS and Windows on amd64 and
arm64 are on the [releases page](https://github.com/kubemoot/kubectl-deck/releases); see [install](install.md).

## How do I open Grafana in my cluster without writing port-forward commands?

Run `kubectl deck` and pick Grafana. deck finds it from the chart's standard labels, starts the port-forward on a stable
local port, copies or sends the login when it knows it, and opens the browser. `kubectl deck open grafana` does the same
from the command line. A link to a public address never carries the login: logins ride only on deck's own forwards, so
press `p` (or add `--forward`) to forward with it.

## Does kubectl deck install anything in the cluster?

No. deck runs only on your machine and installs no operator, agent, CRD or Pod. It finds dashboards with the access your
kubeconfig already has.

## What access does kubectl deck need?

Only what kubectl would need for the same task: `list` on Services, Ingresses and HTTPRoutes to find dashboards, and
`create` on `pods/portforward` to forward. It reads a Secret only for an entry that names one, in that entry's own
namespace. [Permissions](permissions.md) lists every feature's access and has Roles to copy.

## Is kubectl deck safe to use on production clusters?

deck is exactly as powerful as your kubeconfig, and no more: RBAC and the API server decide what anyone can do. On a
production cluster deck opens the cluster's own routes first, and production mode, set per context, guards people
with admin access against slips: it opens routes only and copies no credentials. It restricts nobody; RBAC does. See [production](production.md).

## Can I stop deck from copying passwords to the clipboard?

Yes. Set `KUBECTL_DECK_NO_CLIPBOARD=1`, or `"settings": {"clipboard": false}` in the settings file. deck then copies no
login and says where each one is read from. It is an opt-out for yourself, not a lock. See
[turning the clipboard off](usage.md#turning-the-clipboard-off).

## How do port-forwards stay up when a pod restarts?

deck watches the pods behind each forward and moves the forward to a ready pod when one is replaced. It also reconnects
after the laptop sleeps or the network changes, on the same local port, so open browser tabs keep working.

## How do I use kubectl deck in CI or a test script?

`kubectl deck up grafana --context my-cluster -- ./test.sh` starts the forward, waits until Grafana answers, runs the
script with `DECK_GRAFANA_URL` set, stops the forward and exits with the script's status. In GitHub Actions, the setup
Action installs a verified deck; see [GitHub Actions](install.md#github-actions).

## How is kubectl deck different from k9s or kubectl port-forward?

k9s browses and changes resources; deck opens web UIs. `kubectl port-forward` makes one forward that ends when a pod
does; deck finds the app, keeps the forward up and uses the cluster's route first. See the
[comparison](comparison.md).

## Which dashboards does kubectl deck find without any setup?

More than 50 well-known apps by their chart labels, among them Grafana, Prometheus, Argo CD, Headlamp, Kiali, Hubble UI,
Longhorn and Keycloak; the full list is in [discovery](discovery.md). Any Service with Homepage's `gethomepage.dev`
annotations is listed too.

## Does kubectl deck work on Windows and WSL?

Yes. deck runs on Linux, macOS and Windows on amd64 and arm64, and in WSL it opens the Windows browser. See
[platforms](platforms.md).
