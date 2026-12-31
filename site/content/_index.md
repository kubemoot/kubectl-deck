---
title: kubectl deck
description: "kubectl deck is a kubectl plugin with a terminal UI that lists the web UIs a cluster runs and opens them in your browser."
---

<!-- The tagline and the intro below repeat README.md word for word: change README.md first, then
     here and docs/index.md. -->

{{< blocks/cover image_anchor="top" height="med" color="table" >}}
<div class="mx-auto">
  <h1 class="deck-hero-title">{{< deck-logo >}}<span class="deck-hero-name">kubectl deck</span></h1>
  <p class="h4 mb-3">Every web UI and tool for your cluster, one keystroke away.</p>
  <p class="lead mt-3">
    kubectl deck is a kubectl plugin with a terminal UI. Run <code>kubectl deck</code> and it lists the web
    UIs your cluster already runs (Grafana, Headlamp, Argo CD, Prometheus and more), grouped into a menu.
    The aim of the project is to make a cluster's web UIs as easy to reach as its resources. Pick one and deck
    opens it in your browser, through a port-forward or its public address, with the login token copied when deck
    knows the login. It uses only the access kubectl already has and installs nothing in the cluster.
  </p>
  <a class="btn btn-lg btn-drop me-3 mb-4" href="{{< relref "docs/install.md" >}}">
    Install <i class="fas fa-arrow-alt-circle-right ms-2"></i>
  </a>
  <a class="btn btn-lg btn-outline-hero me-3 mb-4" href="{{< relref "docs/_index.md" >}}#quickstart">
    Quickstart <i class="fas fa-terminal ms-2"></i>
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

{{% blocks/feature icon="fa-terminal" title="Scripts and CI" url="docs/commands/" url_text="Commands" %}}
`kubectl deck up names -- command` starts the forwards, waits until they are ready, runs your command with their
addresses in `DECK_<NAME>_URL`, and stops them when it exits.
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

{{% blocks/feature icon="fa-shield-halved" title="Security" url="docs/security/" url_text="What deck defends" %}}
Releases carry a keyless Sigstore signature and SLSA build provenance. Programs start with no shell, and every
string from the cluster passes one sanitizer before it is drawn.
{{% /blocks/feature %}}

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
