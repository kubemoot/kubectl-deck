---
title: "Annotations reference"
linkTitle: "Annotations"
weight: 60
description: "The annotations deck reads on Services, HTTPRoutes and Ingresses, and what each kind becomes."
aliases: ["/annotations.html"]
---

# Annotations reference

This page lists the annotations. For how they fit with the built-in catalog and your JSON file, see
[How deck finds dashboards](discovery.md).

deck reads annotations on Services, HTTPRoutes (Gateway API) and Ingresses. It lists only object metadata first
and fetches the full object only for those annotated `gethomepage.dev/enabled: "true"`.

To write these for a Service, run [`kubectl deck annotate svc/<name>`](commands.md#kubectl-deck-annotate-svcname): it
prints the annotations filled from what deck learns, for you to review and apply.

## Homepage annotations

deck follows [Homepage](https://gethomepage.dev), so a cluster that already annotates for Homepage needs nothing more.

| Annotation | Meaning |
|------------|---------|
| `gethomepage.dev/enabled` | `"true"` puts the object in the menu |
| `gethomepage.dev/name` | the menu name (default: the object's name) |
| `gethomepage.dev/group` | the group |
| `gethomepage.dev/description` | the description |
| `gethomepage.dev/href` | the address to open |

## What each kind becomes

| Object | Entry |
|--------|-------|
| Service with an `href` | a link to the `href` |
| Service with no `href`, or with `deck.kubemoot.org/forward: "true"` | a port-forward to the Service |
| HTTPRoute | a link to the `href`, or `https://<first hostname>` plus the `path` annotation |
| Ingress | a link to the `href`, or the first rule's host (https when a TLS block names it) plus the `path` annotation |

An HTTPRoute, an Ingress, a LoadBalancer address or a VirtualService does not need an annotation to be found as a public way in to a Service deck forwards to: deck
reads them for the Service itself and opens one that answers in place of the forward ([public routes](discovery.md#public-routes-to-a-service)). Annotate one only to give it its own entry, name, group and login.

## deck annotations

| Annotation | Meaning |
|------------|---------|
| `deck.kubemoot.org/forward` | `"true"` forwards a Service even when it has an `href` |
| `deck.kubemoot.org/target-port` | the remote port: a number or a port name (default: the Service's first port) |
| `deck.kubemoot.org/local-port` | the local port, 1024 to 65535 (default: a free one) |
| `deck.kubemoot.org/path` | a path to open, starting with `/` |
| `deck.kubemoot.org/host` | `localhost` opens the forward on plain `localhost` and `entry` on `<name>.localhost`, its own host (the default). Use `localhost` for an application that pins its origin to `http://localhost:<port>`; any other value is refused and the menu says so |
| `deck.kubemoot.org/user` | the user name to show with the credential hint |
| `deck.kubemoot.org/credential` | where the credential is read, below |
| `deck.kubemoot.org/tags` | tags, separated by commas: lowercase letters, digits and hyphens, at most 32 characters each and 32 tags. A word that is no tag is left out and the menu says so |

## Where a login is used

A link carries no login: the address an annotation gives (a Service's `href`, an HTTPRoute, an Ingress) is one somebody
else wrote, so nothing is copied or sent for it. The login is used only through the port-forward deck makes to the
annotated Service: `p` in the menu, or `kubectl deck open <name> --forward`. A link whose object names no Service and port
of its own namespace has no such forward.

## Credential forms

| Value | Reads |
|-------|-------|
| `secret:<name>/<key>` | the key `<key>` of the Secret `<name>` in the annotated object's own namespace |
| `token:<serviceaccount>` | a short-lived token for the ServiceAccount `<serviceaccount>` in the same namespace |
| `none` | nothing |

Any other value is refused, and the menu says so on that entry. A namespace in the value, a command and an
environment variable are all refused: an annotation cannot point at another namespace or run anything. Those forms
belong in your local [settings file](settings.md#credentials), which you wrote.

## Why the limits

Anyone who can annotate an object in the cluster controls what its annotations say. deck treats them as
untrusted: it validates every value, cleans the text it shows, opens only `http` and `https` addresses, and lets a
credential reach only the Secret or ServiceAccount of the namespace the object is in. Your own RBAC still decides
whether you may read that Secret. See [security](security.md).

## Example

```yaml
apiVersion: v1
kind: Service
metadata:
  name: grafana
  namespace: monitoring
  annotations:
    gethomepage.dev/enabled: "true"
    gethomepage.dev/name: Grafana
    gethomepage.dev/group: Monitoring
    deck.kubemoot.org/target-port: http
    deck.kubemoot.org/path: /d/home
    deck.kubemoot.org/user: admin
    deck.kubemoot.org/credential: secret:grafana/admin-password
spec:
  selector:
    app: grafana
  ports:
    - name: http
      port: 80
      targetPort: 3000
```
