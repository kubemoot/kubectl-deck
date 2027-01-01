#!/usr/bin/env bash
# Long-tier end-to-end test: kubectl deck against a real Kubernetes API in a throwaway kind cluster.
#
#   scripts/e2e-kind.sh
#
# It creates a kind cluster with its own KUBECONFIG in a temporary directory (your ~/.kube is never read or
# written, and neither is the homelab's), with its own settings and runtime folders, then:
#   1. deploys a small web server annotated for deck,
#   2. checks `kubectl deck list -o json` finds it,
#   3. runs `kubectl deck open` with a stand-in browser that records the address it is given, and fetches that address,
#   4. deletes the pod and checks the same address reaches the replacement (the forward survives),
#   5. stops deck with an interrupt and checks the port is closed and no lock record is left,
#   6. checks the settings page, and the public routes of a Service (e2e-routes.sh: Gateway API, Traefik, Ingress).
# The cluster and the temporary directory are deleted on exit, pass or fail.
#
# Environment:
#   KIND_NODE_IMAGE   the kind node image (default: Kubernetes 1.35, pinned by the digest of its multi-arch index)
#   WAIT_SECONDS      the safety net for each wait (default 120); every wait polls state and ends the moment it holds
#
# Exit codes:
#   0  every check passed
#   1  a check failed
#   2  a tool is missing
#   3  SKIPPED: docker cannot be reached. The script prints "SKIP: <reason>" first. A skip is never green:
#      Staging fails the e2e job on it.
set -euo pipefail
cd "$(dirname "$0")/.."
root="$(pwd)"

# renovate: datasource=docker depName=kindest/node
KIND_NODE_IMAGE="${KIND_NODE_IMAGE:-kindest/node:v1.35.8@sha256:07b2536e30b803ed61d1677a79df6115f798ce64c80f9e22f6ed45afd09323c0}"
WAIT_SECONDS="${WAIT_SECONDS:-120}"
entry_name="E2E Dashboard"
web_image="registry.k8s.io/e2e-test-images/agnhost:2.53@sha256:99c6b4bb4a1e1df3f0b3752168c89358794d02258ebebc26bf21c29399011a85"

fail() { echo "FAIL: $*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || { echo "e2e-kind: $1 is not installed" >&2; exit 2; }; }

for tool in docker kind kubectl go curl jq openssl sha256sum; do need "${tool}"; done
if ! docker info >/dev/null 2>&1; then echo "SKIP: docker cannot be reached"; exit 3; fi

work="$(mktemp -d)"
cluster="deck-e2e-$$"
deck_pid=""
cleanup() {
  [ -z "${deck_pid}" ] || kill "${deck_pid}" 2>/dev/null || true
  kind delete cluster --name "${cluster}" --kubeconfig "${work}/kubeconfig" >/dev/null 2>&1 || true
  rm -rf "${work}"
}
trap cleanup EXIT

# Everything deck and kubectl read or write lives under ${work}.
export KUBECONFIG="${work}/kubeconfig"
export XDG_CONFIG_HOME="${work}/config"
export XDG_RUNTIME_DIR="${work}/run"
mkdir -p "${XDG_CONFIG_HOME}" "${work}/bin"
mkdir -m 0700 "${XDG_RUNTIME_DIR}"

# until_true SECONDS COMMAND...: polls the state the command reads; the deadline is a safety net.
until_true() {
  local deadline=$((SECONDS + $1))
  shift
  until "$@"; do
    [ "${SECONDS}" -lt "${deadline}" ] || return 1
    sleep 1
  done
}

echo "== building kubectl-deck"
go build -o "${work}/bin/kubectl-deck" "${root}/cmd/kubectl-deck"
# A stand-in for the browser: records the address deck opens. Each platform's opener is named, so the test never
# starts a real browser: xdg-open on Linux, wslview on WSL, open on macOS.
cat >"${work}/bin/xdg-open" <<'STUB'
#!/bin/sh
printf '%s\n' "$1" >"${DECK_E2E_OPENED}"
STUB
chmod +x "${work}/bin/xdg-open"
# deck opens the settings launcher page with the default web browser's .desktop file (xdg-settings, then gtk-launch), and
# falls back to xdg-open only when that cannot be worked out. A hosted runner has a real browser registered, which would
# be started and never record anything; stand-ins for both calls keep the test on the same path everywhere.
cat >"${work}/bin/xdg-settings" <<'STUB'
#!/bin/sh
echo deck-e2e.desktop
STUB
cat >"${work}/bin/gtk-launch" <<'STUB'
#!/bin/sh
printf '%s\n' "$2" >"${DECK_E2E_OPENED}"
STUB
chmod +x "${work}/bin/xdg-settings" "${work}/bin/gtk-launch"
cp "${work}/bin/xdg-open" "${work}/bin/wslview"
cp "${work}/bin/xdg-open" "${work}/bin/open"
export DECK_E2E_OPENED="${work}/opened"

echo "== creating the kind cluster ${cluster} (kubeconfig ${KUBECONFIG})"
kind create cluster --name "${cluster}" --kubeconfig "${KUBECONFIG}" --image "${KIND_NODE_IMAGE}" --wait "${WAIT_SECONDS}s"

echo "== deploying the annotated web server"
kubectl apply -f - <<MANIFEST
apiVersion: v1
kind: Namespace
metadata:
  name: dash
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: dash
spec:
  replicas: 1
  selector:
    matchLabels: {app: web}
  template:
    metadata:
      labels: {app: web}
    spec:
      containers:
        - name: web
          image: ${web_image}
          args: ["netexec", "--http-port=8080"]
          ports: [{containerPort: 8080}]
          readinessProbe:
            httpGet: {path: /hostname, port: 8080}
          resources:
            requests: {cpu: 10m, memory: 32Mi}
            limits: {cpu: 100m, memory: 64Mi}
---
apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: dash
  annotations:
    gethomepage.dev/enabled: "true"
    gethomepage.dev/name: "${entry_name}"
    gethomepage.dev/group: "Test"
    deck.kubemoot.org/path: "/hostname"
    deck.kubemoot.org/credential: "none"
spec:
  selector: {app: web}
  ports:
    - name: http
      port: 80
      targetPort: 8080
MANIFEST
kubectl -n dash rollout status deployment/web --timeout="${WAIT_SECONDS}s"

echo "== kubectl deck list"
PATH="${work}/bin:${PATH}" kubectl deck list -o json >"${work}/list.json" 2>"${work}/list.err" || { cat "${work}/list.err" >&2; fail "list failed"; }
grep -q "\"name\": \"${entry_name}\"" "${work}/list.json" || { cat "${work}/list.json" >&2; fail "list does not show ${entry_name}"; }

pod_name() { kubectl -n dash get pods -l app=web -o jsonpath='{.items[0].metadata.name}'; }
first_pod="$(pod_name)"

echo "== kubectl deck open"
PATH="${work}/bin:${PATH}" kubectl deck open "${entry_name}" >"${work}/open.out" 2>"${work}/open.err" &
deck_pid=$!
until_true "${WAIT_SECONDS}" test -s "${DECK_E2E_OPENED}" || { cat "${work}/open.err" >&2; fail "the browser was never given an address"; }
address="$(head -n 1 "${DECK_E2E_OPENED}")"
# A forward opens on the entry's own name under localhost (its own cookies) or on localhost itself; both are loopback.
case "${address}" in http://localhost:* | http://*.localhost:*) ;; *) fail "the address ${address} is not on localhost" ;; esac
host_port="${address#http://}"
host_port="${host_port%%/*}"
rest="${address#http://"${host_port}"}"
port="${host_port##*:}"
serves() { [ "$(curl -fsS --max-time 5 "${address}" 2>/dev/null)" = "$1" ]; }
until_true "${WAIT_SECONDS}" serves "${first_pod}" || fail "${address} does not reach ${first_pod}"
# The forward listens on both loopback addresses: the same port answers on 127.0.0.1, and on ::1 where the machine has it.
v4_address="http://127.0.0.1:${port}${rest}"
v6_address="http://[::1]:${port}${rest}"
[ "$(curl -fsS --max-time 5 "${v4_address}" 2>/dev/null)" = "${first_pod}" ] || fail "${v4_address} does not reach ${first_pod}"
if curl -fsS --max-time 2 -g "${v6_address}" >/dev/null 2>&1; then
  echo "== ::1 answers too"
else
  echo "== ::1 does not answer here (no IPv6 loopback, or not forwarded)"
fi

echo "== replacing the pod: the same address must reach the new one"
kubectl -n dash delete pod "${first_pod}" --wait=false >/dev/null
replaced() { local p; p="$(pod_name)"; [ -n "${p}" ] && [ "${p}" != "${first_pod}" ]; }
until_true "${WAIT_SECONDS}" replaced || fail "no replacement pod"
second_pod="$(pod_name)"
kubectl -n dash wait --for=condition=Ready "pod/${second_pod}" --timeout="${WAIT_SECONDS}s" >/dev/null
until_true "${WAIT_SECONDS}" serves "${second_pod}" || fail "${address} does not reach the replacement ${second_pod}"

echo "== stopping deck"
kill -INT "${deck_pid}"
wait "${deck_pid}" 2>/dev/null || true
deck_pid=""
closed() { ! curl -fsS --max-time 2 "${address}" >/dev/null 2>&1; }
until_true "${WAIT_SECONDS}" closed || fail "${address} still answers after deck stopped"
left="$(find "${XDG_RUNTIME_DIR}" -name '*.json')"
[ -z "${left}" ] || fail "a lock record is left: ${left}"

echo "== kubectl deck settings: the page, driven the way a browser drives it"
rm -f "${DECK_E2E_OPENED}"
# On WSL deck opens a launcher file through PowerShell and wslpath. Stand-ins for both keep the test off the real browser:
# the Windows folder is a folder under ${work}, and the Start-Process call records the real path of the file it was given.
mkdir -p "${work}/wslbin" "${work}/winlocal"
cat >"${work}/wslbin/powershell.exe" <<'STUB'
#!/bin/sh
case "$*" in
  *GetFolderPath*) printf '%s\r\n' 'C:\Users\e2e\AppData\Local' ;;
  *) printf 'file://%s\n' "$(cat "${DECK_E2E_LASTPATH}")" >"${DECK_E2E_OPENED}" ;;
esac
STUB
cat >"${work}/wslbin/wslpath" <<'STUB'
#!/bin/sh
case "$1" in
  -u) printf '%s\n' "${DECK_E2E_WINLOCAL}" ;;
  -w) printf '%s' "$2" >"${DECK_E2E_LASTPATH}"; printf '%s\n' 'C:\deck-e2e\settings.html' ;;
esac
STUB
chmod +x "${work}/wslbin/powershell.exe" "${work}/wslbin/wslpath"
export DECK_E2E_LASTPATH="${work}/lastpath" DECK_E2E_WINLOCAL="${work}/winlocal"
mkfifo "${work}/settings.in"
PATH="${work}/wslbin:${work}/bin:${PATH}" kubectl deck settings <"${work}/settings.in" >"${work}/settings.out" 2>"${work}/settings.err" &
deck_pid=$!
exec 7>"${work}/settings.in"
go run "${root}/hack/settings-e2e" "${DECK_E2E_OPENED}" "${XDG_CONFIG_HOME}/kubectl-deck/settings.json" "${work}/settings.in" || { cat "${work}/settings.err" >&2; fail "the settings page check failed"; }
exec 7>&-
kill -INT "${deck_pid}"
stopped() { ! kill -0 "${deck_pid}" 2>/dev/null; }
until_true "${WAIT_SECONDS}" stopped || fail "deck settings did not stop on Ctrl+C"
wait "${deck_pid}" 2>/dev/null || true
deck_pid=""
grep -qF 'Allow command for E2E run: "echo" "e2e-command"? [y/N]' "${work}/settings.err" || { cat "${work}/settings.err" >&2; fail "the terminal never asked about the command"; }

# shellcheck source=scripts/e2e-routes.sh
. "${root}/scripts/e2e-routes.sh"

echo "PASS: list, open, reforward on pod replacement, a clean stop, the settings page, and the public routes"
