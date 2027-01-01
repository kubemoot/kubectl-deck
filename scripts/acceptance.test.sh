#!/usr/bin/env bash
# Tests acceptance.sh with fakes in place of kubectl (and so of kubectl deck) and curl: no cluster, no network.
#   a good deck passes all six checks and the report says so, with no secret in it,
#   a catalog that misses Grafana, a login that is not copied, a pod that is not replaced, a stop that fails and a login
#   copied for the routes-only account each fail their own check, and the script,
#   a context that is not kind exits 64 and touches nothing.
# Run: scripts/acceptance.test.sh
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/acceptance.sh"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
failures=0
password=fixture-pw

pass() {
  echo "ok - $1"
  return 0
}
fail() {
  echo "not ok - $1" >&2
  failures=$((failures + 1))
  return 0
}
check() {
  local name="$1" want="$2" got="$3"
  if [[ "${want}" == "${got}" ]]; then pass "${name}"; else fail "${name}: want [${want}] got [${got}]"; fi
  return 0
}

fake="${work}/fake"
mkdir -p "${fake}"
cat >"${fake}/kubectl" <<'FAKE'
#!/usr/bin/env bash
mode="${FAKE_MODE:-ok}"
state="${FAKE_STATE}"
args="$*"
list='[{"name":"Grafana","source":"catalog","group":"Observability"},{"name":"Hello","source":"service","group":"My apps"}]'
case "${args}" in
  "config current-context") echo "${FAKE_CONTEXT:-kind-deck-tutorial}" ;;
  "config view"*) echo fixture ;;
  "version -o json") echo '{"serverVersion":{"gitVersion":"v9.9.9"}}' ;;
  "deck version") echo "kubectl-deck 7.8.9" ;;
  "deck list -o json" | "deck --kubeconfig "*" list -o json")
    case "${mode}" in
      no-catalog) echo '[]' ;;
      no-hello) echo '[{"name":"Grafana","source":"catalog"}]' ;;
      *) echo "${list}" ;;
    esac ;;
  "deck open grafana --no-browser")
    echo "Open http://grafana.localhost:1/ (ctrl+click)."
    if [[ "${mode}" != no-copy ]]; then echo secret | wl-copy; fi
    echo "forwarding; press Ctrl-C to stop"
    while [[ -d "${state}" && ! -f "${state}/stopped" ]]; do sleep 0.05; done ;;
  "deck --kubeconfig "*" open grafana --forward --no-browser")
    if [[ "${mode}" == viewer-copies ]]; then echo secret | wl-copy; fi
    if [[ "${mode}" == viewer-forwards ]]; then exit 0; fi
    echo "kubectl-deck: cannot forward: your account may not create pods/portforward in namespace monitoring (Forbidden)" >&2
    exit 1 ;;
  "deck stop --all --yes")
    if [[ "${mode}" == stop-fails ]]; then echo "a deck did not answer" >&2; exit 1; fi
    : >"${state}/stopped" ;;
  "deck list --forwards -o json") echo '[]' ;;
  *"get secret grafana"*) printf '%s' "${FAKE_PASSWORD}" | base64 ;;
  *"get pod -l"*) if [[ -f "${state}/deleted" ]]; then echo g-2; else echo g-1; fi ;;
  *"delete pod"*) if [[ "${mode}" != same-pod ]]; then : >"${state}/deleted"; fi ;;
  "create token"*) echo fixture-token ;;
  apply*) grep -q 'kind: ClusterRole' "${args##* }" || { echo "no Role to apply" >&2; exit 1; } ;;
  create* | *"rollout status"*) ;;
  *) echo "unexpected: ${args}" >&2; exit 2 ;;
esac
FAKE
cat >"${fake}/curl" <<'FAKE'
#!/usr/bin/env bash
if [[ "$*" == *"-K -"* ]]; then cat >"${FAKE_STATE}/curl-login"; fi
if [[ -f "${FAKE_STATE}/stopped" ]]; then exit 7; fi
printf 200
FAKE
chmod +x "${fake}/kubectl" "${fake}/curl"

# run_mode MODE [CONTEXT]: run acceptance.sh against the fakes; the exit status is in rc, the report in ${report}.
run_mode() {
  local mode="$1" context="${2:-kind-deck-tutorial}"
  state="${work}/state-${mode}"
  report="${work}/report-${mode}.md"
  mkdir -p "${state}"
  rc=0
  FAKE_MODE="${mode}" FAKE_CONTEXT="${context}" FAKE_STATE="${state}" FAKE_PASSWORD="${password}" \
    ACCEPTANCE_KUBECTL="${fake}/kubectl" ACCEPTANCE_CURL="${fake}/curl" ACCEPTANCE_REPORT="${report}" \
    ACCEPTANCE_DEADLINE=5 ACCEPTANCE_INTERVAL=0.1 bash "${script}" >"${work}/out-${mode}" 2>&1 || rc=$?
  return 0
}

verdicts() {
  sed -n 's/^| \([1-6]\) |[^|]*| \([A-Z]*\) |.*/\1=\2/p' "${report}" | tr '\n' ' '
  return 0
}

run_mode ok
check "a good deck exits 0" 0 "${rc}"
check "all six pass" "1=PASS 2=PASS 3=PASS 4=PASS 5=PASS 6=PASS " "$(verdicts)"
check "the report names the version" 1 "$(grep -c 'deck: kubectl-deck 7.8.9' "${report}")"
check "the report holds no secret" 0 "$(grep -c -e "${password}" -e fixture-token "${report}" || true)"
check "the login went to curl on standard input" "user = \"admin:${password}\"" "$(cat "${state}/curl-login")"

for case in "no-catalog 1" "no-copy 3" "same-pod 4" "stop-fails 5" "viewer-copies 6" "no-hello 2" "viewer-forwards 6"; do
  read -r mode number <<<"${case}"
  run_mode "${mode}"
  check "${mode} exits 1" 1 "${rc}"
  check "${mode} fails check ${number}" 1 "$(grep -c "^| ${number} |[^|]*| FAIL |" "${report}" || true)"
done

run_mode other admin@homelab
check "a context that is not kind exits 64" 64 "${rc}"
check "and writes no report" "no" "$(if [[ -e "${report}" ]]; then echo yes; else echo no; fi)"

if [[ "${failures}" != 0 ]]; then
  echo "${failures} failed" >&2
  exit 1
fi
echo "all passed"
