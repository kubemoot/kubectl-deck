#!/usr/bin/env bash
# shellcheck disable=SC2154 # work, cluster, root and the helpers come from e2e-kind.sh, which sources this file
# The public-route scenario of the long tier, sourced by e2e-kind.sh after its cluster is up. It installs the Gateway API
# CRDs and Traefik (which serves both Gateway API and Ingress), declares routes to two Services and checks what
# `kubectl deck routes` says of each.
#
# deck asks a route's address over the network and never asks loopback, so it runs in a container on kind's network, with
# each route's host name pointing at the node, where Traefik holds ports 80 and 443. No hosts file is touched.
#
# It uses root, work, cluster, WAIT_SECONDS, fail, until_true and KUBECONFIG of e2e-kind.sh.

# renovate: datasource=github-release-attachments depName=kubernetes-sigs/gateway-api
gateway_api_version="v1.7.0"
gateway_manifest_digest="4e2602c4cbe1afbc394d86f4ac6522e1a5263b01133bba1e40a6d1a549e753a1"
# renovate: datasource=docker depName=traefik
TRAEFIK_IMAGE="${TRAEFIK_IMAGE:-traefik:v3.8.3@sha256:1b619d8d1a5b81c0669c88bb131d09e8fbf578f5105e6d4bc516121ef7db0a09}"
# renovate: datasource=docker depName=nginxinc/nginx-unprivileged
NGINX_IMAGE="${NGINX_IMAGE:-nginxinc/nginx-unprivileged:1.30-alpine@sha256:f5116ed4606f3eb015dd4a8e28cb9b351476dc0ad4bc6e9f93b19cec130cdf03}"

route_hosts=(same ingress foreign granted orphan walled)

echo "== public routes: the Gateway API CRDs ${gateway_api_version} and Traefik"
curl -fsSL --retry 3 -o "${work}/gateway-api.yaml" \
  "https://github.com/kubernetes-sigs/gateway-api/releases/download/${gateway_api_version}/standard-install.yaml"
echo "${gateway_manifest_digest}  ${work}/gateway-api.yaml" | sha256sum -c - >/dev/null || fail "the Gateway API manifest is not the pinned one"
kubectl apply --server-side -f "${work}/gateway-api.yaml" >/dev/null
kubectl wait --for=condition=Established crd/httproutes.gateway.networking.k8s.io crd/referencegrants.gateway.networking.k8s.io \
  --timeout="${WAIT_SECONDS}s" >/dev/null

openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj "/CN=e2e.test" \
  -addext "subjectAltName=DNS:*.e2e.test" -keyout "${work}/tls.key" -out "${work}/tls.crt" 2>/dev/null
for ns in traefik infra stranger friend; do kubectl create namespace "${ns}" >/dev/null; done
kubectl -n infra create secret tls e2e-tls --cert="${work}/tls.crt" --key="${work}/tls.key" >/dev/null

kubectl apply -f - >/dev/null <<MANIFEST
apiVersion: v1
kind: ServiceAccount
metadata: {name: traefik, namespace: traefik}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata: {name: e2e-traefik}
rules:
  - apiGroups: [""]
    resources: [namespaces, nodes, services, secrets, configmaps]
    verbs: [get, list, watch]
  - apiGroups: [discovery.k8s.io]
    resources: [endpointslices]
    verbs: [get, list, watch]
  - apiGroups: [networking.k8s.io]
    resources: [ingresses, ingressclasses]
    verbs: [get, list, watch]
  - apiGroups: [networking.k8s.io]
    resources: [ingresses/status]
    verbs: [update]
  - apiGroups: [gateway.networking.k8s.io]
    resources: [gatewayclasses, gateways, httproutes, grpcroutes, tcproutes, udproutes, tlsroutes, referencegrants, backendtlspolicies, listenersets]
    verbs: [get, list, watch]
  - apiGroups: [gateway.networking.k8s.io]
    resources: [gatewayclasses/status, gateways/status, httproutes/status, grpcroutes/status, tcproutes/status, udproutes/status, tlsroutes/status, backendtlspolicies/status, listenersets/status]
    verbs: [update, patch]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata: {name: e2e-traefik}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: ClusterRole, name: e2e-traefik}
subjects: [{kind: ServiceAccount, name: traefik, namespace: traefik}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: traefik, namespace: traefik}
spec:
  replicas: 1
  strategy: {type: Recreate}
  selector: {matchLabels: {app: traefik}}
  template:
    metadata: {labels: {app: traefik}}
    spec:
      serviceAccountName: traefik
      containers:
        - name: traefik
          image: ${TRAEFIK_IMAGE}
          args:
            - --ping=true
            - --entrypoints.web.address=:8000
            - --entrypoints.websecure.address=:8443
            - --providers.kubernetesingress=true
            - --providers.kubernetesgateway=true
          ports:
            - {containerPort: 8000, hostPort: 80}
            - {containerPort: 8443, hostPort: 443}
          readinessProbe:
            httpGet: {path: /ping, port: 8080}
          resources:
            requests: {cpu: 20m, memory: 64Mi}
            limits: {cpu: 500m, memory: 256Mi}
---
apiVersion: networking.k8s.io/v1
kind: IngressClass
metadata: {name: traefik}
spec: {controller: traefik.io/ingress-controller}
---
apiVersion: gateway.networking.k8s.io/v1
kind: GatewayClass
metadata: {name: traefik}
spec: {controllerName: traefik.io/gateway-controller}
---
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata: {name: web, namespace: infra}
spec:
  gatewayClassName: traefik
  listeners:
    - name: https
      port: 8443
      protocol: HTTPS
      tls: {certificateRefs: [{name: e2e-tls}]}
      allowedRoutes: {namespaces: {from: All}}
---
# No controller has this class, so nothing ever accepts a route of this Gateway.
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata: {name: nobody, namespace: infra}
spec:
  gatewayClassName: nobody
  listeners:
    - {name: https, port: 8443, protocol: HTTPS, tls: {certificateRefs: [{name: e2e-tls}]}, allowedRoutes: {namespaces: {from: All}}}
---
# Two Services of the same web server: one answers a page, the other sends every request to a sign-in.
apiVersion: v1
kind: ConfigMap
metadata: {name: walled, namespace: dash}
data:
  default.conf: |
    server {
      listen 8080;
      location / { return 302 /oauth2/start; }
    }
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: routed, namespace: dash}
spec:
  selector: {matchLabels: {app: routed}}
  template:
    metadata: {labels: {app: routed}}
    spec:
      containers:
        - name: nginx
          image: ${NGINX_IMAGE}
          ports: [{containerPort: 8080}]
          readinessProbe: {httpGet: {path: /, port: 8080}}
          resources:
            requests: {cpu: 10m, memory: 32Mi}
            limits: {cpu: 100m, memory: 64Mi}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: walled, namespace: dash}
spec:
  selector: {matchLabels: {app: walled}}
  template:
    metadata: {labels: {app: walled}}
    spec:
      containers:
        - name: nginx
          image: ${NGINX_IMAGE}
          ports: [{containerPort: 8080}]
          volumeMounts: [{name: conf, mountPath: /etc/nginx/conf.d}]
          resources:
            requests: {cpu: 10m, memory: 32Mi}
            limits: {cpu: 100m, memory: 64Mi}
      volumes: [{name: conf, configMap: {name: walled}}]
---
apiVersion: v1
kind: Service
metadata: {name: routed, namespace: dash}
spec:
  selector: {app: routed}
  ports: [{name: http, port: 80, targetPort: 8080}]
---
apiVersion: v1
kind: Service
metadata: {name: walled, namespace: dash}
spec:
  selector: {app: walled}
  ports: [{name: http, port: 80, targetPort: 8080}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: same, namespace: dash}
spec:
  parentRefs: [{name: web, namespace: infra}]
  hostnames: [same.e2e.test]
  rules: [{backendRefs: [{name: routed, port: 80}]}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: walled, namespace: dash}
spec:
  parentRefs: [{name: web, namespace: infra}]
  hostnames: [walled.e2e.test]
  rules: [{backendRefs: [{name: walled, port: 80}]}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: orphan, namespace: dash}
spec:
  parentRefs: [{name: nobody, namespace: infra}]
  hostnames: [orphan.e2e.test]
  rules: [{backendRefs: [{name: routed, port: 80}]}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: foreign, namespace: stranger}
spec:
  parentRefs: [{name: web, namespace: infra}]
  hostnames: [foreign.e2e.test]
  rules: [{backendRefs: [{name: routed, namespace: dash, port: 80}]}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: granted, namespace: friend}
spec:
  parentRefs: [{name: web, namespace: infra}]
  hostnames: [granted.e2e.test]
  rules: [{backendRefs: [{name: routed, namespace: dash, port: 80}]}]
---
apiVersion: gateway.networking.k8s.io/v1
kind: ReferenceGrant
metadata: {name: friend, namespace: dash}
spec:
  from: [{group: gateway.networking.k8s.io, kind: HTTPRoute, namespace: friend}]
  to: [{group: "", kind: Service, name: routed}]
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata: {name: routed, namespace: dash}
spec:
  ingressClassName: traefik
  rules:
    - host: ingress.e2e.test
      http:
        paths:
          - {path: /, pathType: Prefix, backend: {service: {name: routed, port: {number: 80}}}}
MANIFEST
kubectl -n traefik rollout status deployment/traefik --timeout="${WAIT_SECONDS}s"
kubectl -n dash rollout status deployment/routed --timeout="${WAIT_SECONDS}s"
kubectl -n dash rollout status deployment/walled --timeout="${WAIT_SECONDS}s"

node_ip="$(docker inspect -f '{{.NetworkSettings.Networks.kind.IPAddress}}' "${cluster}-control-plane")"
[ -n "${node_ip}" ] || fail "the kind node has no address on the kind network"
mkdir -p "${work}/routes"
CGO_ENABLED=0 go build -o "${work}/routes/kubectl-deck" "${root}/cmd/kubectl-deck"
kind get kubeconfig --internal --name "${cluster}" >"${work}/routes/kubeconfig"
chmod 0600 "${work}/routes/kubeconfig"

# deck_routes SERVICE: one "kind namespace/name state" line for each route deck lists.
deck_routes() {
  local args=() h
  for h in "${route_hosts[@]}"; do args+=(--add-host "${h}.e2e.test:${node_ip}"); done
  docker run --rm --network kind --user "$(id -u):$(id -g)" "${args[@]}" \
    -v "${work}/routes:/deck:ro" -e HOME=/tmp -e KUBECONFIG=/deck/kubeconfig \
    --entrypoint /deck/kubectl-deck "${NGINX_IMAGE}" routes "svc/$1" -n dash -o json |
    jq -r '.[] | "\(.kind) \(.object) \(.state)"'
}

# routes_are SERVICE PATTERN...: the listed routes match the patterns, one for one and in order.
routes_are() {
  local service="$1" line i=0
  shift
  local want=("$@")
  deck_routes "${service}" >"${work}/routes/${service}.txt" 2>"${work}/routes/${service}.err" || return 1
  while IFS= read -r line; do
    # shellcheck disable=SC2053 # the right side is a pattern on purpose
    [[ "${line}" == ${want[i]:-} ]] || return 1
    i=$((i + 1))
  done <"${work}/routes/${service}.txt"
  [ "${i}" -eq "${#want[@]}" ]
}

# expect_routes SERVICE PATTERN...: waits for the controller's status and routing to reach what is expected.
expect_routes() {
  until_true "${WAIT_SECONDS}" routes_are "$@" || {
    cat "${work}/routes/$1.txt" "${work}/routes/$1.err" >&2
    kubectl get httproutes,gateways -A -o yaml >&2
    kubectl -n traefik logs deployment/traefik --tail=50 >&2
    fail "the routes of Service $1 are not as expected: ${*:2}"
  }
  sed 's/^/   /' "${work}/routes/$1.txt"
}

echo "== kubectl deck routes: accepted, refused, granted, ingress"
expect_routes routed \
  "HTTPRoute dash/orphan not used (*)" \
  "HTTPRoute dash/same working" \
  "HTTPRoute friend/granted working" \
  "HTTPRoute stranger/foreign not used (*)" \
  "Ingress dash/routed working"

echo "== kubectl deck routes: a redirect to a sign-in is a login wall"
expect_routes walled "HTTPRoute dash/walled behind SSO (oauth2-proxy)"
