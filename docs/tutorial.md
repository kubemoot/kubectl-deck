---
title: "Tutorial"
linkTitle: "Tutorial"
weight: 12
description: "From an empty laptop to a full menu in five minutes, on a kind cluster."
aliases: ["/tutorial.html"]
---

# Tutorial

This builds a small cluster on your laptop with a dashboard and an app of your own, and shows what deck does with them.
It takes about five minutes. You need [kind](https://kind.sigs.k8s.io/), kubectl, [Helm](https://helm.sh/) and deck
([install](install.md)).

## 1. Build the cluster

The files are in the repository's
[examples/tutorial](https://github.com/kubemoot/kubectl-deck/tree/main/examples/tutorial) folder. The script uses its own
kubeconfig, so your other clusters are untouched.

```sh
git clone https://github.com/kubemoot/kubectl-deck.git
cd kubectl-deck/examples/tutorial
bash tutorial.sh
export KUBECONFIG=$PWD/kubeconfig
```

It creates a kind cluster, installs Grafana from the community Grafana Helm chart, annotates Grafana's Service with where its admin
password lives, and deploys `hello`, a small web app with the [Homepage](https://gethomepage.dev) annotations that give
it a name and a group.

## 2. Open the menu

```sh
kubectl deck
```

The menu lists **Grafana** under Observability, found by deck's catalog from the chart's labels, and **Hello** under My
apps, found from its annotations. Nothing was configured on your side.

Pick Grafana and press Enter. deck starts a port-forward, copies the admin password to the clipboard and opens Grafana
in your browser. Paste the password to sign in. To have deck send the login for you instead of copying it, see
[logging in without the clipboard](usage.md#logging-in-without-the-clipboard).

## 3. Watch a forward stay up

With Grafana open, delete its pod in another terminal:

```sh
kubectl -n monitoring delete pod -l app.kubernetes.io/name=grafana
```

The menu shows the forward waiting, then up again on the same local port when the new pod is ready. Reload the
browser tab: it keeps working.

## 4. Use it from a script

```sh
kubectl deck up hello --context kind-deck-tutorial -- sh -c 'curl -s "$DECK_HELLO_URL" | head -4'
```

deck starts the forward, waits until the app answers, runs the command with the address in `DECK_HELLO_URL`, stops the
forward and exits with the command's status. That is all a CI job needs; see
[GitHub Actions](install.md#github-actions).

## 5. Share a menu with your team

`team.json` renames Grafana and tags it. List it in your settings as a shared file, as everyone on a team would:

```sh
kubectl deck settings edit
```

```json
{ "shared": ["/path/to/kubectl-deck/examples/tutorial/team.json"] }
```

Grafana is now **Team Grafana** in the menu. A shared file can only name, group, order, hide, tag and describe entries,
never add a command or a credential, so it is safe to keep in Git. See [shared files](settings.md#shared-files).

## 6. Clean up

```sh
bash tutorial.sh delete
```

Next: [usage](usage.md) for every key, [annotations](annotations.md) to list your own apps for the whole team, and
[production](production.md) for using deck on clusters that matter.
