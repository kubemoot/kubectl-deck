---
title: kubectl deck
description: "kubectl deck is a kubectl plugin with a terminal UI that lists the web UIs a cluster runs and opens them in your browser."
---

<!-- The tagline repeats README.md and docs/index.md word for word (site/scripts/check-site.sh checks it); the intro
     here is the site's own. -->

{{< blocks/cover image_anchor="top" height="med" color="table" >}}
<div class="mx-auto">
  <h1 class="deck-hero-title">{{< deck-logo >}}<span class="deck-hero-name">kubectl deck</span></h1>
  <p class="h4 mb-3">Every web UI your cluster runs, one keystroke away.</p>
  <p class="lead mt-3">
    <code>kubectl deck</code> lists the web UIs a cluster already runs (Grafana, Argo CD, Headlamp, Prometheus, your
    own Services) in a terminal menu, and opens the one you pick: through the cluster's own route when one answers, or a
    port-forward that stays up when none does. deck is exactly as powerful as your kubeconfig, and no more.
  </p>
  <a class="btn btn-lg btn-drop me-3 mb-4" href="{{< relref "docs/install.md" >}}">
    Install <i class="fas fa-arrow-alt-circle-right ms-2"></i>
  </a>
  <a class="btn btn-lg btn-outline-hero me-3 mb-4" href="{{< relref "docs/tutorial.md" >}}">
    Five-minute tutorial <i class="fas fa-terminal ms-2"></i>
  </a>
  <a class="btn btn-lg btn-outline-hero me-3 mb-4" href="https://github.com/kubemoot/kubectl-deck">
    View on GitHub <i class="fab fa-github ms-2"></i>
  </a>
</div>
{{< /blocks/cover >}}

{{% blocks/lead color="light" %}}
[![Latest release](https://img.shields.io/github/v/release/kubemoot/kubectl-deck?sort=semver)](https://github.com/kubemoot/kubectl-deck/releases/latest) [![Build status](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml?query=branch%3Amain) [![License: Apache 2.0](https://img.shields.io/github/license/kubemoot/kubectl-deck)](https://github.com/kubemoot/kubectl-deck/blob/main/LICENSE) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/kubemoot/kubectl-deck?label=openssf%20scorecard)](https://scorecard.dev/viewer/?uri=github.com/kubemoot/kubectl-deck) [![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18503/badge)](https://www.bestpractices.dev/projects/18503)

![A terminal runs kubectl deck. The menu lists Grafana and Headlamp in groups. The cursor moves to Headlamp and Enter opens it, and then the Headlamp interface appears in a browser. Back in the terminal, Enter on Grafana opens a Grafana dashboard in the browser.](assets/deck-demo.gif)
{{% /blocks/lead %}}

{{% blocks/section color="white" type="row" %}}

{{% blocks/feature icon="fa-compass" title="Zero setup" url="docs/discovery/" url_text="How deck finds dashboards" %}}
Discovery works with a built-in catalog of well-known dashboards, and with the Homepage and deck annotations on
your Services, HTTPRoutes and Ingresses. You annotate and configure nothing to start.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-plug" title="Forwards that stay up" url="docs/usage/" url_text="Usage" %}}
Forwards you started keep running when you switch context, until you quit. A forward lost to sleep, a wake or a
network change comes back on the same local port, and a forward can wait to start until its first connection. A
forward with no chosen port gets the same local address every day while that port is free.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-key" title="Logins, copied or sent" url="docs/usage/#logging-in-without-the-clipboard" url_text="Logging in" %}}
When deck knows the login, it copies the credential and clears the clipboard after the clear time (45 seconds by
default), only if the clipboard still holds the same content. With `login: header`, deck instead adds the
credential to each request through a local proxy, and nothing is copied.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-terminal" title="Scripts and CI" url="docs/install/#github-actions" url_text="GitHub Actions" %}}
`kubectl deck up names -- command` starts the forwards, waits until the apps answer, runs your command with their
addresses in `DECK_<NAME>_URL`, and stops them when it exits. A setup Action installs a verified deck in CI.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-sliders" title="Your own pages and groups" url="docs/settings/" url_text="Settings reference" %}}
Pages hold groups, and groups hold entries. Add your own, mark favorites, and edit it all in the settings page
that `kubectl deck settings` opens in your browser.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-palette" title="Your k9s skin" url="docs/usage/#skins" url_text="Skins" %}}
If you use k9s, deck uses your k9s skin. It also ships Dracula, Solarized (dark and light), Nord and Gruvbox.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-desktop" title="Linux, macOS, Windows and WSL" url="docs/platforms/" url_text="Platform notes" %}}
deck runs on amd64 and arm64. The short test tier runs on all three operating systems on every change.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-shield-halved" title="Production clusters" url="docs/production/" url_text="Production use" %}}
deck opens a cluster's sanctioned routes first and never adds access. Production mode, set per context, guards people
with admin access against slips: routes only, no credentials copied, forwards only when asked for. RBAC stays the
control.
{{% /blocks/feature %}}

{{% blocks/feature icon="fa-lock" title="Security" url="docs/security/" url_text="What deck defends" %}}
Releases carry a keyless Sigstore signature and SLSA build provenance. Programs start with no shell, and every
string from the cluster passes one sanitizer before it is drawn.
{{% /blocks/feature %}}

{{% /blocks/section %}}

{{% blocks/section color="light" %}}

## Why deck, when you have kubectl and k9s

deck sits beside the tools you use. `kubectl port-forward` does one forward; deck finds the app, keeps the forward up
through restarts and sleep, and uses the cluster's route first. k9s browses resources; deck opens web UIs with the login
handled. Homepage and Backstage run a portal in the cluster; deck installs nothing and reads Homepage's annotations.
See the [comparison](docs/comparison.md).

{{% /blocks/section %}}

{{% blocks/section color="light" %}}

## Install

```sh
kubectl krew install deck
kubectl deck
```

You can also install from the signed release binaries or from source. See the
[documentation](docs/), starting with [Install](docs/install.md).
{{% /blocks/section %}}
