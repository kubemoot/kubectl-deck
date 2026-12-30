---
title: "Roadmap"
linkTitle: "Roadmap"
weight: 110
description: "What may come next, with no dates."
aliases: ["/roadmap.html"]
---

# Roadmap

What may come next, with no dates. An item moves when someone needs it.

## Next

- **k9s skins.** Read a k9s skin YAML and use it for the body mapping, the header labels, the key hints, the selected row, the tab rule and the banner. deck looks in the k9s skins folder, or takes a path from the settings file. deck's own theme stays the default, and a skin whose text falls under 4.5:1 contrast gets a warning. deck reads only the documented format, at <https://k9scli.io/topics/skins/>; it uses no k9s code and copies no skin files.

## Later

- Restart forwards after sleep, wake or a network change.
- Start a forward on first use.
- Run a command after the forwards start, and stop the forwards when it exits.
- A header-injection proxy, so logins need no clipboard.

## Not planned

- Anything that keeps secrets in the settings file.
- UPX compression of the binary, because antivirus tools and macOS Gatekeeper flag compressed binaries. The size is
  kept down in the code instead: deck builds only the API clients it calls and reads the kubeconfig with client-go's
  loader, without cli-runtime and its kustomize. That makes the Linux amd64 binary 45 MB (14 MB compressed) against
  57 MB (16 MB) with the full client set and cli-runtime, a fifth smaller. Start time is the same either way.
- A component that runs in the cluster.
- UDP. It needs a relay Pod in the cluster, and deck runs nothing in the cluster.
- Forward to any in-cluster host. It needs a relay Pod in the cluster, and deck runs nothing in the cluster.
- General cluster browsing. deck forwards to a Service, workload or Pod you name with `kubectl deck open` and opens its web page; listing and inspecting cluster resources stays with k9s, Headlamp and kubectl, and deck stays a launcher for web UIs and tools.
