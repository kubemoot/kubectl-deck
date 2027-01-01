---
title: "Release acceptance"
linkTitle: "Release acceptance"
weight: 101
aliases: ["/acceptance.html"]
description: "What is checked on every published release, where the report is and how to run the checks yourself."
---

# Release acceptance

After a release is published, a job installs it the way you would, with the [setup action](install.md#github-actions),
which verifies the signed checksums. It then builds the [tutorial's](tutorial.md) kind cluster and runs six checks.

## What the checks prove

| # | Check | What passes |
|---|-------|-------------|
| 1 | Grafana is found by the catalog | `list -o json` has Grafana, found with no setup |
| 2 | The annotated app is in its group | Hello is listed in the group its annotation names |
| 3 | Grafana opens and the copied login works | `open grafana --no-browser` gives an address that answers 200, a login is copied and Grafana accepts it |
| 4 | The address survives a pod restart | after the Grafana pod is deleted, the same address answers 200 again |
| 5 | `stop --all` ends the forward | no deck holds a forward and the port refuses connections |
| 6 | A routes-only account is refused a forward | the account of [the routes-only Role](permissions.md#a-role-for-opening-routes-only) lists Grafana, its forward is refused with the right it lacks, and nothing is copied |

The copies go to fake clipboard programs that record only that a copy happened, and the report holds no secret.

## Where the latest report is

At the end of the notes of the [latest release](https://github.com/kubemoot/kubectl-deck/releases/latest), and as the
artifact `acceptance-report` of its run. A failed check fails the run; the release stays published and its report says
FAIL. Published releases take no new files, so the report is part of the notes and not a release asset.

## Run it yourself

The checks run against any installed deck. You need kind, kubectl, Helm and jq, and a checkout of the repository:

```sh
bash examples/tutorial/tutorial.sh
KUBECONFIG=$PWD/examples/tutorial/kubeconfig scripts/acceptance.sh
bash examples/tutorial/tutorial.sh delete
```

The script runs only on a kind context. It uses throwaway settings and state folders, opens no browser, never touches your
clipboard, and writes `acceptance-report.md` in the current folder. It adds an account and a ClusterRoleBinding to the
tutorial cluster for the sixth check, so run it on a fresh cluster.
