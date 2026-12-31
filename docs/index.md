---
title: "Documentation"
---

<p align="center">
  <a href="https://github.com/kubemoot/kubectl-deck"><img src="assets/deck-icon-color.svg" alt="kubectl deck on GitHub" width="120"></a>
</p>

# kubectl deck

[![Latest release](https://img.shields.io/github/v/release/kubemoot/kubectl-deck?sort=semver)](https://github.com/kubemoot/kubectl-deck/releases/latest) [![Build status](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml/badge.svg?branch=main)](https://github.com/kubemoot/kubectl-deck/actions/workflows/ci.yaml?query=branch%3Amain) [![License: Apache 2.0](https://img.shields.io/github/license/kubemoot/kubectl-deck)](https://github.com/kubemoot/kubectl-deck/blob/main/LICENSE) [![OpenSSF Scorecard](https://img.shields.io/ossf-scorecard/github.com/kubemoot/kubectl-deck?label=openssf%20scorecard)](https://scorecard.dev/viewer/?uri=github.com/kubemoot/kubectl-deck)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/18503/badge)](https://www.bestpractices.dev/projects/18503)
[![krew](https://img.shields.io/badge/dynamic/yaml?url=https%3A%2F%2Fraw.githubusercontent.com%2Fkubernetes-sigs%2Fkrew-index%2Fmaster%2Fplugins%2Fdeck.yaml&query=%24.spec.version&label=krew)](https://github.com/kubernetes-sigs/krew-index/blob/master/plugins/deck.yaml)

**Every web UI your cluster runs, one keystroke away.**

kubectl deck is a kubectl plugin with a terminal UI. Run `kubectl deck` and it lists the web UIs your cluster
already runs (Grafana, Headlamp, Argo CD, Prometheus and more), grouped into a menu. The aim of the project is to make a
cluster's web UIs as easy to reach as its resources. Pick one and deck opens it in your browser, through a port-forward
or its public address, with the login token copied when deck knows the login. It uses only the access kubectl already
has and installs nothing in the cluster.

![A terminal runs kubectl deck. The menu lists Grafana and Headlamp in groups. The cursor moves to Headlamp and Enter opens it, and then the Headlamp interface appears in a browser. Back in the terminal, Enter on Grafana opens a Grafana dashboard in the browser.](assets/deck-demo.gif)

## Quickstart

```sh
kubectl krew install deck
kubectl deck
```

Pick an entry with the arrows and Enter, and it opens in your browser, signed in through the copied token
when deck knows the login. You annotate and configure nothing: discovery works with zero setup through the
built-in catalog, using only the access kubectl already has. A fresh install on an existing cluster writes no files.

You can also install from the signed release binaries or from source: see [Install](install.md).

## How the menu is organized

Pages are tabs, pages hold groups, and groups hold entries. With no settings there is one page, All, and the groups
come from the catalog.

- **Favorites.** `*` marks the page's favorite. Ctrl+Enter or `o` opens it, whatever is selected.
- **Settings.** `s` opens the settings page in your browser.
- **Skins.** If you use k9s, deck uses your k9s skin. It also ships [built-in skins](usage.md#skins).
- **Contexts.** `x` switches deck's own session to another kubeconfig context.

More in [Usage](usage.md) and the [Settings reference](settings.md).

## Documentation

- [Install](install.md)
- [Tutorial](tutorial.md): a kind cluster with a full menu in five minutes
- [deck and other tools](comparison.md)
- [Questions and answers](faq.md)
- [Usage](usage.md)
- [How deck finds dashboards](discovery.md): the catalog, annotations and your own entries
- [Commands](commands.md)
- [Settings reference](settings.md), with the [JSON Schema](settings.schema.json)
- [Permissions](permissions.md): the access each feature uses, and Roles to copy
- [Production](production.md): deck on clusters that matter
- [Annotations reference](annotations.md)
- [Platform notes](platforms.md)
- [The direnv pattern](direnv.md)
- [Troubleshooting](troubleshooting.md)
- [Security](security.md)
- [Production clusters](production.md)
- [Roadmap](roadmap.md)

## Why the name

A deck is the set of screens an operator watches, and deck is a menu of your cluster's web UIs and tools. It is also short
to type: `kubectl deck`.
