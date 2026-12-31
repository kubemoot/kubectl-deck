---
title: "deck and other tools"
linkTitle: "Comparison"
weight: 15
description: "When deck helps, and when kubectl, k9s, kftray, Headlamp, Homepage or Tilt is the better tool."
aliases: ["/comparison.html"]
---

# deck and other tools

deck does one job: it finds the web UIs a cluster runs and opens the one you pick. Most people who try it already use
some of the tools below, and deck is meant to sit beside them, not replace them.

| Tool | Best at | Where deck helps | Where the other tool is the better choice |
|------|---------|------------------|-------------------------------------------|
| `kubectl port-forward` | one forward, with nothing to install | finding the app and its port, a stable local port, forwards that survive pod restarts, sleep and network changes, the cluster's own route first, `up -- command` for scripts instead of `port-forward &` and `trap` | a machine where you may not install a plugin |
| k9s | browsing, inspecting and changing resources | a menu of web UIs opened in the browser, with the login handled; deck even wears your k9s skin | everything about resources: logs, events, exec, edits |
| kftray and kftui | a set of saved forwards in a tray app | discovery with nothing saved or set up, routes before forwards, a CLI for scripts and CI | an always-on desktop tray, UDP forwards, forwards to any host |
| Headlamp, Lens | a graphical view of the cluster | a fast terminal launcher; deck can open Headlamp for you | people who prefer a graphical client for the whole cluster |
| Homepage, Backstage | a team portal that runs in the cluster | nothing to install or run; deck reads Homepage's annotations, so one set of annotations serves both | a shared web page for people with no kubeconfig |
| Tilt, Skaffold | the whole build, deploy and reload loop | no project file, any existing cluster, the dashboards beside your own app | your inner loop, where they own the forwards they need |
| Bookmarks and wiki pages | nothing to learn | addresses that follow the cluster as it changes, and the dashboards nobody wrote down | dashboards outside any cluster |

## What deck is not

- **A portal.** deck runs on your machine for you; it serves no page to a team.
- **A cluster browser.** Listing and changing resources stays with kubectl, k9s and Headlamp.
- **An access control.** deck is exactly as powerful as your kubeconfig, and no more. RBAC decides what anyone can do;
  see [permissions](permissions.md).
