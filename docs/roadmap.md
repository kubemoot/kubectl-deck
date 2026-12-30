---
title: "Roadmap"
linkTitle: "Roadmap"
weight: 110
description: "What the next year holds, with no dates."
aliases: ["/roadmap.html"]
---

# Roadmap

deck is small and maintained by its author. This page says what the project intends for the next year and what it will
not do. There are no dates.

## Next

The coming year is upkeep, not new scope:

- Follow each Kubernetes and client-go release.
- Keep the krew listing current with every release.
- Keep the OpenSSF Best Practices criteria and the Scorecard checks met.
- Fix what users report.

## Later

Nothing is planned. Ideas and requests are welcome as [GitHub issues or discussions](https://github.com/kubemoot/kubectl-deck/issues).
A good idea moves to Next when someone needs it.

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
