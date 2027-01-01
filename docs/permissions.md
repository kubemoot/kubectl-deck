---
title: "Permissions"
linkTitle: "Permissions"
weight: 95
description: "The Kubernetes access each deck feature uses, and Roles to copy."
aliases: ["/permissions.html"]
---

# Permissions

deck is exactly as powerful as your kubeconfig, and no more. It uses your kubeconfig's identity for every request, as
kubectl does, adds no access of its own and installs nothing in the cluster. Your RBAC decides what it can do. When a
right is missing, deck skips what it cannot read, says which verb and resource were refused, and keeps the rest working.

This page lists the access each feature uses, so a platform team can grant exactly what it wants people to have.

## Access by feature

| Feature | Access it uses |
|---------|----------------|
| Find dashboards (the menu, `list`) | `list` on `services`, `ingresses` (networking.k8s.io) and `httproutes` (gateway.networking.k8s.io), metadata only, then `get` on the objects that carry deck or Homepage annotations or match the catalog. `create` on `selfsubjectaccessreviews` to ask whether it may list across all namespaces; without that, it reads only the namespaces it can name. |
| Open the cluster's routes | `list` on `httproutes`, `gateways` and `referencegrants` (gateway.networking.k8s.io), `ingresses`, `virtualservices` (networking.istio.io), `certificates` (cert-manager.io), `endpointslices` (discovery.k8s.io) and `services`. Each one you cannot read is skipped. |
| Forward to a Service, workload or Pod | `get` on the object, `list` and `watch` on `pods` and `endpointslices`, `list` on `replicasets` for a Deployment with `--pod` or `--pick`, and `create` on `pods/portforward`. |
| Open through the API server's proxy (`--via proxy`) | `get` on `services/proxy` or `pods/proxy` (`create` as well for a page that posts a form). |
| Why a pod is not ready | `get` and `list` on `pods`; `list` on `events` for probe failures (optional). |
| Copy or send a login from a Secret | `get` on that one Secret, named by the entry, in the entry's own namespace. Discovery never reads a Secret. |
| Copy or send a login from a ServiceAccount | `create` on `serviceaccounts/token` for that one ServiceAccount, in the entry's own namespace. The token is short-lived. |
| The cluster's name on the banner | `get` on the ConfigMap `kube-public/kubectl-deck-policy` (optional). |

A credential annotation can name only a Secret or ServiceAccount in the annotated object's own namespace, so these
rights can be granted namespace by namespace.

## A Role for opening routes only

People who should open the cluster's web pages through its routes, and never forward or read a credential, need only
read access. This ClusterRole grants that and nothing else: no Secrets, no `pods/portforward`, no proxy.

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kubectl-deck-routes-only
rules:
  - apiGroups: [""]
    resources: [services]
    verbs: [get, list]
  - apiGroups: [networking.k8s.io]
    resources: [ingresses]
    verbs: [get, list]
  - apiGroups: [gateway.networking.k8s.io]
    resources: [httproutes, gateways, referencegrants]
    verbs: [get, list]
  - apiGroups: [discovery.k8s.io]
    resources: [endpointslices]
    verbs: [list]
  - apiGroups: [authorization.k8s.io]
    resources: [selfsubjectaccessreviews]
    verbs: [create]
```

Bind it with a ClusterRoleBinding, or with a RoleBinding per namespace to limit what people see. Add Istio's
`virtualservices` or cert-manager's `certificates` when the cluster has them. With this Role, deck lists the dashboards
and opens their routes; a forward is refused by the cluster, and deck says so.

## Forwarding without credentials

To let people forward to the dashboards in one namespace but not read its Secrets, add a Role in that namespace:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: kubectl-deck-forward
  namespace: monitoring
rules:
  - apiGroups: [""]
    resources: [pods, services]
    verbs: [get, list, watch]
  - apiGroups: [""]
    resources: [pods/portforward]
    verbs: [create]
  - apiGroups: [discovery.k8s.io]
    resources: [endpointslices]
    verbs: [list, watch]
```

For a Deployment, StatefulSet or DaemonSet named on the command line, add `get` and `list` on `deployments`,
`statefulsets`, `daemonsets` and `replicasets` (apps). People then sign in to each dashboard themselves.

## Reading a login

deck reads a login only from the Secret or ServiceAccount an entry names, in the entry's own namespace. Grant the one
object, by name:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: kubectl-deck-login
  namespace: monitoring
rules:
  - apiGroups: [""]
    resources: [secrets]
    resourceNames: [grafana]
    verbs: [get]
  - apiGroups: [""]
    resources: [serviceaccounts/token]
    resourceNames: [headlamp]
    verbs: [create]
```

## Why a pod is not ready

The details pane, `status` and `doctor` read the pods and, optionally, their events:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: kubectl-deck-reasons
  namespace: monitoring
rules:
  - apiGroups: [""]
    resources: [pods]
    verbs: [get, list]
  - apiGroups: [""]
    resources: [events]
    verbs: [list]
```

## Opening through the API server proxy

For `--via proxy`, and for the fallback when a port-forward is refused:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata:
  name: kubectl-deck-proxy
  namespace: monitoring
rules:
  - apiGroups: [""]
    resources: [services/proxy, pods/proxy]
    verbs: [get, create]
```

## The kube-system note

deck identifies a cluster by the address of its API server and the UID of the `kube-system` namespace, so that a
forward or a stable port of one cluster is not taken for another's. Reading it takes `get` on the `namespaces` resource
named `kube-system`, which only a ClusterRole can grant:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: kubectl-deck-cluster-identity
rules:
  - apiGroups: [""]
    resources: [namespaces]
    resourceNames: [kube-system]
    verbs: [get]
```

Under the routes-only Role the read is refused, and deck says
once that it identifies the cluster by its API server address alone. That note is expected, and everything else works.

## Production mode is not the control

deck's [production mode](production.md) guards people who do hold these rights against slips: it keeps them from
opening a forward or copying a password by accident. It is not access control. Anyone with `create` on `pods/portforward` can run
`kubectl port-forward`, whatever deck does. To make sure nobody forwards into production, deny it in RBAC.
