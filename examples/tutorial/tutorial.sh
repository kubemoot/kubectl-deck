#!/usr/bin/env bash
# Builds the tutorial's cluster: kind, Grafana from its Helm chart, and an annotated app of your own.
# Needs kind, kubectl and helm. Uses its own kubeconfig, so your other clusters are untouched:
#   bash tutorial.sh            create the cluster
#   bash tutorial.sh delete     delete it
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
cluster=deck-tutorial
export KUBECONFIG="${here}/kubeconfig"

if [ "${1:-}" = delete ]; then
  kind delete cluster --name "${cluster}"
  rm -f "${KUBECONFIG}"
  exit 0
fi

kind create cluster --name "${cluster}" --wait 120s
helm repo add grafana-community https://grafana-community.github.io/helm-charts --force-update >/dev/null
helm install grafana grafana-community/grafana --namespace monitoring --create-namespace --wait
kubectl -n monitoring annotate service grafana \
  deck.kubemoot.org/credential=secret:grafana/admin-password \
  deck.kubemoot.org/user=admin
kubectl apply -f "${here}/hello.yaml"
kubectl rollout status deployment/hello --timeout=120s

echo
echo "Ready. In this shell:"
echo "  export KUBECONFIG=${KUBECONFIG}"
echo "  kubectl deck"
