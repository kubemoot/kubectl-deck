#!/usr/bin/env bash
# Tests install.sh with fake curl, cosign and kubectl (no network, no cluster): what is verified before anything is
# installed, and how the forwards are started and awaited. Usage: bash setup/install.test.sh   (exit 0 = all passed)
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
script="${here}/install.sh"
work="$(mktemp -d)"
trap 'kill_holders; rm -rf "${work}"' EXIT
failures=0
check() { if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; failures=$((failures + 1)); fi; }
kill_holders() { [ ! -f "${work}/pids" ] || while read -r p; do kill "$p" 2>/dev/null || true; done <"${work}/pids"; }

sum() { if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi; }

# The release the fake curl serves: an archive for each system, and the checksums of all.
release="${work}/release"
mkdir -p "${release}" "${work}/payload"
printf '#!/bin/sh\necho deck\n' >"${work}/payload/kubectl-deck"
cp "${work}/payload/kubectl-deck" "${work}/payload/kubectl-deck.exe"
tag=v1.2.3
for platform in linux_amd64 linux_arm64 darwin_amd64 darwin_arm64; do
  tar -czf "${release}/kubectl-deck_${tag}_${platform}.tar.gz" -C "${work}/payload" kubectl-deck
done
for platform in windows_amd64 windows_arm64; do
  (cd "${work}/payload" && zip -q "${release}/kubectl-deck_${tag}_${platform}.zip" kubectl-deck.exe)
done
(cd "${release}" && sum kubectl-deck_* >checksums.txt)
echo '{}' >"${release}/checksums.txt.sigstore.json"
printf '{\n  "url": "x",\n  "tag_name": "%s",\n  "name": "x"\n}\n' "${tag}" >"${release}/latest"

cat >"${work}/curl" <<'FAKE'
#!/usr/bin/env bash
out="" url=""
while [ $# -gt 0 ]; do
  case "$1" in -o) out="$2"; shift ;; --retry) shift ;; -*) ;; *) url="$1" ;; esac
  shift
done
echo "${url}" >>"${FAKE_DIR}/urls"
cp "${FAKE_DIR}/release/${url##*/}" "${out}"
FAKE
cat >"${work}/cosign" <<'FAKE'
#!/usr/bin/env bash
printf '%s\n' "$@" >"${FAKE_DIR}/cosign-args"
exit "${FAKE_COSIGN_STATUS:-0}"
FAKE
cat >"${work}/kubectl" <<'FAKE'
#!/usr/bin/env bash
printf '%s\n' "$@" >"${FAKE_DIR}/kubectl-args"
case "${FAKE_UP:-ready}" in
  ready)
    echo "DECK_GRAFANA_URL=http://grafana.localhost:3000"
    echo "DECK_ARGO_CD_URL=http://argo-cd.localhost:3001/ui/"
    echo "# ready"
    ;;
  fails)
    echo "grafana	-	failed: HTTP 503 after 2m" >&2
    exit 1
    ;;
  hangs) ;;
esac
echo $$ >>"${FAKE_DIR}/pids"
exec sleep 60
FAKE
chmod +x "${work}/curl" "${work}/cosign" "${work}/kubectl"

export FAKE_DIR="${work}" SETUP_CURL="${work}/curl" SETUP_COSIGN="${work}/cosign" SETUP_KUBECTL="${work}/kubectl"
export RUNNER_TEMP="${work}/temp" RUNNER_TOOL_CACHE="${work}/cache" GITHUB_PATH="${work}/path" GITHUB_ENV="${work}/env"
mkdir -p "${RUNNER_TEMP}"

reset() {
  rm -rf "${RUNNER_TOOL_CACHE}" "${GITHUB_PATH}" "${GITHUB_ENV}" "${work}/urls" "${work}/cosign-args" "${work}/kubectl-args"
  : >"${GITHUB_PATH}"
  : >"${GITHUB_ENV}"
}
run() { bash "${script}" "$@" >"${work}/out" 2>&1 && echo 0 || echo $?; }
installed() { find "${RUNNER_TOOL_CACHE}" -type f 2>/dev/null | wc -l | tr -d ' '; }

for os in Linux:linux:kubectl-deck macOS:darwin:kubectl-deck Windows:windows:kubectl-deck.exe; do
  for arch in X64:amd64 ARM64:arm64; do
    reset
    IFS=: read -r runner name binary <<<"${os}"
    check "installs on ${os%%:*} ${arch%%:*}" 0 "$(RUNNER_OS="${runner}" RUNNER_ARCH="${arch%%:*}" SETUP_VERSION="${tag}" run install)"
    dir="${RUNNER_TOOL_CACHE}/kubectl-deck/${tag}/${arch##*:}"
    check "the ${name} ${arch##*:} binary is in the tool cache" yes "$([ -x "${dir}/${binary}" ] && echo yes || echo no)"
    check "its folder is on the job's PATH" "${dir}" "$(cat "${GITHUB_PATH}")"
  done
done

export RUNNER_OS=Linux RUNNER_ARCH=X64
reset
check "latest is resolved through the API" 0 "$(run install)"
check "the API is asked without a token" 1 "$(grep -c '^https://api.github.com/repos/kubemoot/kubectl-deck/releases/latest$' "${work}/urls")"
check "the archive of the latest tag is taken" 1 "$(grep -c "/releases/download/${tag}/kubectl-deck_${tag}_linux_amd64.tar.gz$" "${work}/urls")"
args="$(cat "${work}/cosign-args")"
check "the signer is the release workflow on main" 1 "$(grep -cx 'https://github.com/kubemoot/kubectl-deck/.github/workflows/publish-release.yaml@refs/heads/main' <<<"${args}")"
check "the issuer is GitHub's" 1 "$(grep -cx 'https://token.actions.githubusercontent.com' <<<"${args}")"
reset
check "a version without its v is taken" 0 "$(SETUP_VERSION=1.2.3 run install)"

reset
check "a signature that does not verify fails" 1 "$(FAKE_COSIGN_STATUS=1 SETUP_VERSION="${tag}" run install)"
check "and nothing is installed" 0 "$(installed)"

cp "${release}/checksums.txt" "${work}/checksums.good"
sed 's/^[0-9a-f]\{64\}/0000000000000000000000000000000000000000000000000000000000000000/' "${work}/checksums.good" >"${release}/checksums.txt"
reset
check "a wrong checksum fails" 1 "$(SETUP_VERSION="${tag}" run install)"
check "and nothing is installed" 0 "$(installed)"
grep -v linux_amd64 "${work}/checksums.good" >"${release}/checksums.txt"
reset
check "an archive that is not listed fails" 1 "$(SETUP_VERSION="${tag}" run install)"
cp "${work}/checksums.good" "${release}/checksums.txt"

for bad in "v1.2.3-rc.1" "../x" "v1.2" 'v1.2.3;id'; do
  reset
  check "version [${bad}] is refused" 1 "$(SETUP_VERSION="${bad}" run install)"
done
reset
check "an unknown system is refused" 1 "$(RUNNER_OS=Plan9 SETUP_VERSION="${tag}" run install)"
check "a version that has no release fails" 1 "$(SETUP_VERSION=v9.9.9 run install)"

export SETUP_CONTEXT=ci SETUP_START_MARGIN=20
reset
check "the forwards start" 0 "$(SETUP_FORWARDS=$'Grafana, Argo CD\n\n' run forwards)"
check "their variables reach the job" $'DECK_GRAFANA_URL=http://grafana.localhost:3000\nDECK_ARGO_CD_URL=http://argo-cd.localhost:3001/ui/' "$(cat "${GITHUB_ENV}")"
check "up is asked for each name, the context and env output" "deck up Grafana Argo CD --context ci -o env --wait-timeout 2m" \
  "$(tr '\n' ' ' <"${work}/kubectl-args" | sed 's/ $//')"
check "the forwards are left running" yes "$(kill -0 "$(tail -n 1 "${work}/pids")" 2>/dev/null && echo yes || echo no)"
reset
check "a failed up fails the step" 1 "$(FAKE_UP=fails SETUP_FORWARDS=grafana run forwards)"
check "with deck's message" 1 "$(grep -c 'failed: HTTP 503 after 2m' "${work}/out")"
check "and no variable" "" "$(cat "${GITHUB_ENV}")"
reset
check "forwards that never get ready fail" 1 "$(FAKE_UP=hangs SETUP_START_MARGIN=1 SETUP_WAIT_TIMEOUT=0 SETUP_FORWARDS=grafana run forwards)"
check "and are stopped" no "$(sleep 1; kill -0 "$(tail -n 1 "${work}/pids")" 2>/dev/null && echo yes || echo no)"
reset
check "forwards need a context" 1 "$(SETUP_CONTEXT='' SETUP_FORWARDS=grafana run forwards)"
check "a name with a dash is refused" 1 "$(SETUP_FORWARDS=--all run forwards)"
check "no name is refused" 1 "$(SETUP_FORWARDS=' , ' run forwards)"
check "a bad wait-timeout is refused" 1 "$(SETUP_WAIT_TIMEOUT=soon SETUP_FORWARDS=grafana run forwards)"
check "nothing was started by a refusal" no "$([ -f "${work}/kubectl-args" ] && echo yes || echo no)"
check "an unknown command is refused" 1 "$(run nonsense)"

action="${here}/action.yml"
check "every action is pinned by commit" 0 "$(grep -E '^ *(- )?uses:' "${action}" | grep -cvE 'uses: [^@]+@[0-9a-f]{40} # ' || true)"
install_step="$(awk '/^    - name: / { on = /Install kubectl deck/ } on' "${action}")"
for tool in SETUP_CURL SETUP_COSIGN SETUP_KUBECTL; do
  check "the install step empties an inherited ${tool}" 1 "$(grep -cx "        ${tool}: ''" <<<"${install_step}")"
done
check "no input is expanded inside a script" 0 "$(grep -cE 'run:.*\$\{\{' "${action}" || true)"

[ "${failures}" -eq 0 ] || { echo "${failures} failed"; exit 1; }
echo "all passed"
