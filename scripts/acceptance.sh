#!/usr/bin/env bash
# The six acceptance checks of an installed kubectl deck, against the cluster of examples/tutorial.
#
#   bash examples/tutorial/tutorial.sh
#   KUBECONFIG=$PWD/examples/tutorial/kubeconfig scripts/acceptance.sh
#
# It runs only on a kind context. deck's settings and state are throwaway folders, no browser opens, and fake clipboard
# programs, first on PATH, take every copy and record only that one happened. The report is Markdown, written to
# ACCEPTANCE_REPORT (default acceptance-report.md), and holds no secret. Exit status: 0 when every check passes, 1 when one
# fails, 64 when the cluster is not a kind cluster.
#
# Read: KUBECONFIG, ACCEPTANCE_REPORT, ACCEPTANCE_DEADLINE (seconds a state may take to appear, a safety net only), and
# for acceptance.test.sh ACCEPTANCE_KUBECTL, ACCEPTANCE_CURL and ACCEPTANCE_INTERVAL.
set -uo pipefail

readonly KUBECTL="${ACCEPTANCE_KUBECTL:-kubectl}"
readonly CURL="${ACCEPTANCE_CURL:-curl}"
readonly DEADLINE="${ACCEPTANCE_DEADLINE:-180}"
readonly INTERVAL="${ACCEPTANCE_INTERVAL:-1}"
readonly REPORT="${ACCEPTANCE_REPORT:-acceptance-report.md}"
readonly NAMESPACE=monitoring
readonly VIEWER=deck-acceptance-viewer
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
readonly PERMISSIONS="${root}/docs/permissions.md"

work="$(mktemp -d)"
open_pid=""
url=""
evidence=""
failed=0
rows=""

cleanup() {
  if [[ -n "${open_pid}" ]]; then kill "${open_pid}" 2>/dev/null; fi
  rm -rf "${work}"
  return 0
}
trap cleanup EXIT

deck() {
  "${KUBECTL}" deck "$@"
  return $?
}

# fake_clipboard puts programs that stand for every clipboard deck knows first on PATH. Each records that text arrived and
# keeps none of it.
fake_clipboard() {
  local name
  mkdir -p "${work}/clipboard"
  for name in wl-copy wl-paste xclip xsel pbcopy pbpaste osascript powershell.exe; do
    # shellcheck disable=SC2016 # the fake expands its own text when it runs
    printf '#!/bin/sh\nif [ -n "$(head -c 1)" ]; then echo copied >>"%s"; fi\ncat >/dev/null 2>&1\n' "${work}/copies" >"${work}/clipboard/${name}"
    chmod +x "${work}/clipboard/${name}"
  done
  PATH="${work}/clipboard:${PATH}"
  export PATH WAYLAND_DISPLAY=acceptance DISPLAY=:acceptance
  return 0
}

copies() {
  if [[ -f "${work}/copies" ]]; then wc -l <"${work}/copies" | tr -d ' '; else echo 0; fi
  return 0
}

# wait_for runs the command until it succeeds, or until the deadline.
wait_for() {
  local until=$((SECONDS + DEADLINE))
  while ! "$@"; do
    if ((SECONDS >= until)); then return 1; fi
    sleep "${INTERVAL}"
  done
  return 0
}

status_of() {
  local address="$1"
  "${CURL}" -s -L -o /dev/null -w '%{http_code}' --max-time 10 "${address}"
  return 0
}

answers_200() {
  local address="$1"
  [[ "$(status_of "${address}")" == 200 ]]
  return $?
}

refuses_connections() {
  local address="$1" rc=0
  "${CURL}" -s -o /dev/null --max-time 5 "${address}" || rc=$?
  [[ "${rc}" == 7 ]]
  return $?
}

# listed says whether the JSON list has the entry with the field's value.
listed() {
  local file="$1" name="$2" field="$3" value="$4"
  jq -e --arg n "${name}" --arg f "${field}" --arg v "${value}" 'any(.[]; .name == $n and .[$f] == $v)' "${file}" >/dev/null 2>&1
  return $?
}

check_catalog() {
  deck list -o json >"${work}/list.json" 2>"${work}/list.err"
  if listed "${work}/list.json" Grafana source catalog; then
    evidence="list -o json has Grafana with source catalog"
    return 0
  fi
  evidence="list -o json has no Grafana from the catalog: $(head -n 1 "${work}/list.err")"
  return 1
}

check_annotated() {
  if listed "${work}/list.json" Hello group "My apps"; then
    evidence="list -o json has Hello in the group My apps"
    return 0
  fi
  evidence="list -o json has no Hello in the group My apps"
  return 1
}

exited() {
  ! kill -0 "${open_pid}" 2>/dev/null
  return $?
}

# opened says whether open holds its forward, or has ended.
opened() {
  grep -q 'press Ctrl-C to stop' "${work}/open.log" 2>/dev/null || exited
  return $?
}

# logs_in asks Grafana who the login of the Secret is. The password goes to curl on standard input, never in an argument.
logs_in() {
  local password code
  password="$("${KUBECTL}" -n "${NAMESPACE}" get secret grafana -o 'jsonpath={.data.admin-password}' | base64 --decode)"
  password="${password//\\/\\\\}"
  password="${password//\"/\\\"}"
  code="$(printf 'user = "admin:%s"\n' "${password}" | "${CURL}" -s -o /dev/null -w '%{http_code}' --max-time 10 -K - "${url%/}/api/user")"
  [[ "${code}" == 200 ]]
  return $?
}

check_open() {
  # kubectl itself, not the function: $! is then the process that becomes deck, which kill reaches.
  "${KUBECTL}" deck open grafana --no-browser >"${work}/open.log" 2>&1 &
  open_pid=$!
  wait_for opened
  url="$(sed -n 's/^Open \(http[^ ]*\).*/\1/p' "${work}/open.log" | head -n 1)"
  if [[ -z "${url}" ]]; then
    evidence="open printed no address: $(tail -n 1 "${work}/open.log")"
    return 1
  fi
  if ! wait_for answers_200 "${url}"; then
    evidence="${url} did not answer 200"
    return 1
  fi
  if [[ "$(copies)" == 0 ]]; then
    evidence="${url} answered 200, but no login reached the clipboard"
    return 1
  fi
  if ! logs_in; then
    evidence="${url} answered 200 and a login was copied, but /api/user did not answer 200 to it"
    return 1
  fi
  evidence="${url} answered 200, a login was copied and /api/user answered 200 to it"
  return 0
}

check_restart() {
  local selector=app.kubernetes.io/name=grafana before after
  before="$("${KUBECTL}" -n "${NAMESPACE}" get pod -l "${selector}" -o 'jsonpath={.items[0].metadata.name}')"
  "${KUBECTL}" -n "${NAMESPACE}" delete pod "${before}" >/dev/null &&
    "${KUBECTL}" -n "${NAMESPACE}" rollout status deployment/grafana --timeout="${DEADLINE}s" >/dev/null
  after="$("${KUBECTL}" -n "${NAMESPACE}" get pod -l "${selector}" -o 'jsonpath={.items[0].metadata.name}')"
  if [[ -z "${before}" || "${after}" == "${before}" ]]; then
    evidence="the Grafana pod was not replaced"
    return 1
  fi
  if [[ -z "${url}" ]] || ! wait_for answers_200 "${url}"; then
    evidence="pod ${before} became ${after}, but the same address did not answer 200"
    return 1
  fi
  evidence="pod ${before} became ${after} and ${url} answered 200"
  return 0
}

nothing_forwards() {
  [[ "$(deck list --forwards -o json 2>/dev/null | jq -c .)" == "[]" ]] && { [[ -z "${open_pid}" ]] || exited; }
  return $?
}

check_stop() {
  if ! deck stop --all --yes >"${work}/stop.log" 2>&1; then
    evidence="stop --all --yes failed: $(tail -n 1 "${work}/stop.log")"
    return 1
  fi
  if ! wait_for nothing_forwards; then
    evidence="a deck still holds a forward after stop --all"
    return 1
  fi
  open_pid=""
  if [[ -z "${url}" ]] || ! wait_for refuses_connections "${url}"; then
    evidence="no forward is listed, but the port still takes connections (or none was opened)"
    return 1
  fi
  evidence="no deck holds a forward and ${url} refuses connections"
  return 0
}

# viewer_kubeconfig makes the routes-only account of the permissions page and writes a kubeconfig for it to the file.
viewer_kubeconfig() {
  local file="$1" server ca token
  awk '/^## A Role for opening routes only/ {section = 1} section && /^```yaml/ {block = 1; next} block && /^```/ {exit} block' \
    "${PERMISSIONS}" >"${work}/role.yaml"
  "${KUBECTL}" apply -f "${work}/role.yaml" >/dev/null || return 1
  "${KUBECTL}" create serviceaccount "${VIEWER}" -n default >/dev/null || return 1
  "${KUBECTL}" create clusterrolebinding "${VIEWER}" --clusterrole=kubectl-deck-routes-only --serviceaccount="default:${VIEWER}" >/dev/null || return 1
  server="$("${KUBECTL}" config view --raw --minify -o 'jsonpath={.clusters[0].cluster.server}')"
  ca="$("${KUBECTL}" config view --raw --minify -o 'jsonpath={.clusters[0].cluster.certificate-authority-data}')"
  token="$("${KUBECTL}" create token "${VIEWER}" -n default)" || return 1
  (
    umask 077
    printf 'apiVersion: v1\nkind: Config\ncurrent-context: viewer\nclusters:\n- name: c\n  cluster:\n    server: %s\n    certificate-authority-data: %s\nusers:\n- name: u\n  user:\n    token: %s\ncontexts:\n- name: viewer\n  context:\n    cluster: c\n    user: u\n' \
      "${server}" "${ca}" "${token}" >"${file}"
  )
  return 0
}

check_viewer() {
  local config="${work}/viewer.kubeconfig" before rc=0 said
  if ! viewer_kubeconfig "${config}"; then
    evidence="the routes-only account could not be made"
    return 1
  fi
  deck --kubeconfig "${config}" list -o json >"${work}/viewer.json" 2>/dev/null
  if ! listed "${work}/viewer.json" Grafana source catalog; then
    evidence="the routes-only account does not list Grafana"
    return 1
  fi
  before="$(copies)"
  "${KUBECTL}" deck --kubeconfig "${config}" open grafana --forward --no-browser >"${work}/viewer.log" 2>&1 &
  open_pid=$!
  if ! wait_for exited; then
    evidence="the routes-only account was not refused the forward"
    return 1
  fi
  wait "${open_pid}" || rc=$?
  open_pid=""
  said="$(grep -o 'your account may not [a-z]* [a-z/]* in namespace [a-z-]*' "${work}/viewer.log" | head -n 1)"
  if [[ "${rc}" == 0 || -z "${said}" ]]; then
    evidence="open did not fail with a permission message: $(tail -n 1 "${work}/viewer.log")"
    return 1
  fi
  if [[ "$(copies)" != "${before}" ]]; then
    evidence="a login was copied for the routes-only account"
    return 1
  fi
  evidence="it lists Grafana; open --forward failed with \"${said}\"; nothing was copied"
  return 0
}

# run_check runs one check and adds its row to the report.
run_check() {
  local number="$1" title="$2" check="$3" verdict=PASS
  evidence=""
  if ! "${check}"; then
    verdict=FAIL
    failed=1
  fi
  evidence="${evidence//|/ }"
  rows+="| ${number} | ${title} | ${verdict} | ${evidence} |"$'\n'
  echo "${verdict} ${number} ${title}: ${evidence}"
  return 0
}

write_report() {
  local version kind_version server
  version="$(deck version 2>/dev/null | head -n 1)"
  kind_version="$(kind version 2>/dev/null | head -n 1)"
  server="$("${KUBECTL}" version -o json 2>/dev/null | jq -r '.serverVersion.gitVersion // "unknown"')"
  {
    echo "## Acceptance report"
    echo
    echo "- deck: ${version:-unknown}"
    echo "- date: $(date -u +%Y-%m-%d)"
    echo "- kind: ${kind_version:-unknown}"
    echo "- Kubernetes: ${server:-unknown}"
    echo
    echo "| # | Check | Result | Evidence |"
    echo "|---|-------|--------|----------|"
    printf '%s' "${rows}"
  } >"${REPORT}"
  return 0
}

main() {
  local context
  context="$("${KUBECTL}" config current-context 2>/dev/null)"
  if [[ "${context}" != kind-* ]]; then
    echo "acceptance.sh runs only on a kind cluster, and the context is '${context}'" >&2
    return 64
  fi
  export XDG_CONFIG_HOME="${work}/config" XDG_STATE_HOME="${work}/state" XDG_CACHE_HOME="${work}/cache"
  unset KUBECTL_DECK_SETTINGS KUBECTL_DECK_NO_CLIPBOARD
  fake_clipboard
  run_check 1 "Grafana is found by the catalog" check_catalog
  run_check 2 "The annotated app is in its group" check_annotated
  run_check 3 "Grafana opens and the copied login works" check_open
  run_check 4 "The address survives a pod restart" check_restart
  run_check 5 "stop --all ends the forward" check_stop
  run_check 6 "A routes-only account is refused a forward" check_viewer
  write_report
  return "${failed}"
}

main "$@"
