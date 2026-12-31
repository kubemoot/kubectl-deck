---
title: "Roadmap"
linkTitle: "Roadmap"
weight: 110
description: "What deck is considering next, and what it leaves out."
aliases: ["/roadmap.html"]
---

# Roadmap

deck is new, and your feedback is what shapes it. Tell us what you would use, what got in your way and what is missing,
in [Discussions](https://github.com/kubemoot/kubectl-deck/discussions) or an
[issue](https://github.com/kubemoot/kubectl-deck/issues). This page says what the project is considering and what it
will not do. There are no dates.

## Being considered

Each idea keeps deck a client that uses only your kubeconfig's access and installs nothing in the cluster.

- **One menu across all your contexts**, each read with its own access, so you stop running deck once per cluster.
- **Open with no typing**: a picker over every HTTP Service in a namespace.
- **Deep links from the terminal**: `kubectl deck open grafana --for pod/<name>` opens Grafana on that pod's dashboard.
- **`kubectl deck doctor`**: why a web UI does not load, from pods to route to certificate to the missing RBAC verb, in
  one answer.
- **A team menu in Git**: export the annotations for a pull request, so a new teammate sees the team's menu.
- **`up` profiles**: a file in a repository that names the forwards its project needs.
- **A cluster policy** that platform teams publish to make the production seatbelt the default, with a reason for each
  forward. Only if teams ask for it.

## Always

- Follow each Kubernetes and client-go release.
- Keep the krew listing current with every release.
- Keep the OpenSSF Best Practices criteria and the Scorecard checks met.
- Fix what users report.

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
