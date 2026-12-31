---
title: "Production clusters"
linkTitle: "Production"
weight: 105
description: "What controls access to a production cluster, and the production mode that guards people who hold admin access against slips."
aliases: ["/production.html"]
---

# Production clusters

deck is exactly as powerful as your kubeconfig, and no more. It reads and forwards with your own credentials, runs
nothing in the cluster and grants nothing.

## What controls access

RBAC and the API server's authentication are the controls. A person who must not reach a dashboard over a port-forward
must not have `create` on `pods/portforward` there, and a person who must not read a login must not have `get` on its
Secret. Nothing in deck, in your settings or in the cluster's label below changes what an account may do: `kubectl` does
the same things with the same kubeconfig.

For people who only need to find and open the public addresses, the
[Role for opening routes only](permissions.md#a-role-for-opening-routes-only) grants no port-forward and no Secret.

## Production mode

Production mode is for people who hold real access to a production cluster. It restricts nobody; it stops deck from
doing the things that go wrong quietly there, such as copying an admin password to the clipboard or starting a
port-forward nobody meant to start. A person who is allowed to do anything in a production cluster can still do it by
accident. Mark the context as
production in your own settings file, or with its box on the Discovery page of `kubectl deck settings`:

```json
{ "contexts": { "prod-eu-west": { "production": true } } }
```

In that context:

- no login is copied to the clipboard and none is sent as a header, on any path;
- `open` and Enter use only a [public route](discovery.md#public-routes-to-a-service) the cluster vouches for. With none
  that works, deck says why and stops;
- the port-forward takes a deliberate step: `open --forward`, `p` in the menu, or `:open --forward` there. It still
  copies nothing;
- `up` refuses without `--forward`;
- the menu heads its header with a red `PRODUCTION` banner.

Command entries and links of your settings file open as usual, without a login. So do the links annotations make (the
`href` of a Service, an Ingress or an HTTPRoute): a link carries no login in any context, and the `href` of a Service or
an Ingress is opened as written, with no route check. Production mode is yours: it is not read
from the cluster, a shared file cannot set it, and a settings file that cannot be read counts as production.

![The menu in a context marked as production, with a red PRODUCTION banner over the header. Enter on Grafana is refused, with the reason that it has no public route. Then p starts the port-forward, and no login is copied.](assets/deck-production.gif)

## The cluster's label

A cluster can name itself, so that the menu's header and the line that says what was opened show which cluster it is,
such as `prod-eu-west (PCI)`. It is a label, and deck enforces nothing from it.

`kubectl deck policy` prints a ConfigMap `kubectl-deck-policy` in `kube-public`, and a Role and RoleBinding that let
every authenticated account `get` that one ConfigMap. It applies nothing:

```sh
kubectl deck policy --display-name prod-eu-west --environment PCI
```

The ConfigMap's `policy.yaml` key holds:

```yaml
version: 1
cluster:
  displayName: prod-eu-west
  environment: PCI
```

deck reads it once in a session with your own credentials. When it is not there or you may not read it, there is no
label. Values are cut at 64 characters and cleaned of control characters, and unknown keys are ignored with a warning.
