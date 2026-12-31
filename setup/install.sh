#!/usr/bin/env bash
# The work of the setup action (action.yml).
#
#   install.sh install    download a release, verify it and put kubectl-deck on the job's PATH
#   install.sh forwards   hold the forwards of SETUP_FORWARDS in the background and add their DECK_<NAME>_URL to the job
#
# A release is accepted only when cosign verifies the signature of checksums.txt as made by the release workflow of
# kubemoot/kubectl-deck on main, and the archive has the checksum that file lists.
#
# Read: SETUP_VERSION, SETUP_FORWARDS, SETUP_CONTEXT, SETUP_WAIT_TIMEOUT, and the runner's RUNNER_OS, RUNNER_ARCH,
# RUNNER_TOOL_CACHE, RUNNER_TEMP, GITHUB_PATH and GITHUB_ENV. SETUP_CURL, SETUP_COSIGN and SETUP_KUBECTL name other
# programs, for install.test.sh.
set -euo pipefail

readonly REPOSITORY=kubemoot/kubectl-deck
readonly IDENTITY="https://github.com/${REPOSITORY}/.github/workflows/publish-release.yaml@refs/heads/main"
readonly ISSUER=https://token.actions.githubusercontent.com
readonly DOWNLOADS="https://github.com/${REPOSITORY}/releases/download"
readonly LATEST="https://api.github.com/repos/${REPOSITORY}/releases/latest"
readonly CURL="${SETUP_CURL:-curl}"
readonly COSIGN="${SETUP_COSIGN:-cosign}"
readonly KUBECTL="${SETUP_KUBECTL:-kubectl}"
# The time beyond --wait-timeout that starting the forwards may take before the step gives up.
readonly START_MARGIN="${SETUP_START_MARGIN:-180}"

fail() {
  echo "::error::$*" >&2
  exit 1
}

fetch() { # url file
  "${CURL}" -fsSL --retry 3 -o "$2" "$1" || fail "could not download $1"
}

os_name() {
  case "${RUNNER_OS:?}" in
    Linux) echo linux ;;
    macOS) echo darwin ;;
    Windows) echo windows ;;
    *) fail "kubectl deck has no release for the operating system ${RUNNER_OS}" ;;
  esac
}

arch_name() {
  case "${RUNNER_ARCH:?}" in
    X64) echo amd64 ;;
    ARM64) echo arm64 ;;
    *) fail "kubectl deck has no release for the architecture ${RUNNER_ARCH}" ;;
  esac
}

# release_tag is the tag to install: the one asked for, with or without its v, else the latest release's.
release_tag() { # scratch folder
  local tag="${SETUP_VERSION:-latest}"
  if [ "${tag}" = latest ]; then
    fetch "${LATEST}" "$1/latest.json"
    tag="$(sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$1/latest.json" | head -n 1)"
  fi
  case "${tag}" in v*) ;; *) tag="v${tag}" ;; esac
  [[ "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "not a release tag: ${tag}"
  echo "${tag}"
}

sha256_of() { # file
  if command -v sha256sum >/dev/null; then
    sha256sum "$1" | cut -d ' ' -f 1
  else
    shasum -a 256 "$1" | cut -d ' ' -f 1
  fi
}

# check_archive fails unless checksums.txt lists the archive exactly once with the checksum it has.
check_archive() { # folder archive
  local want got
  want="$(awk -v name="$2" '$2 == name || $2 == "*" name { print $1 }' "$1/checksums.txt")"
  [[ "${want}" =~ ^[0-9a-f]{64}$ ]] || fail "checksums.txt does not list $2 exactly once"
  got="$(sha256_of "$1/$2")"
  [ "${got}" = "${want}" ] || fail "$2 does not have the checksum that checksums.txt lists"
}

extract() { # folder archive destination binary
  case "$2" in
    *.zip) unzip -o -q "$1/$2" "$4" -d "$3" ;;
    *) tar -xzf "$1/$2" -C "$3" "$4" ;;
  esac
}

install_deck() {
  local os arch scratch tag archive binary=kubectl-deck extension=tar.gz destination file
  os="$(os_name)"
  arch="$(arch_name)"
  if [ "${os}" = windows ]; then
    extension=zip
    binary=kubectl-deck.exe
  fi
  scratch="$(mktemp -d "${RUNNER_TEMP:?}/deck-setup.XXXXXX")"
  tag="$(release_tag "${scratch}")"
  archive="kubectl-deck_${tag}_${os}_${arch}.${extension}"
  for file in "${archive}" checksums.txt checksums.txt.sigstore.json; do
    fetch "${DOWNLOADS}/${tag}/${file}" "${scratch}/${file}"
  done
  "${COSIGN}" verify-blob --bundle "${scratch}/checksums.txt.sigstore.json" \
    --certificate-identity "${IDENTITY}" --certificate-oidc-issuer "${ISSUER}" "${scratch}/checksums.txt" ||
    fail "the signature of checksums.txt of ${tag} could not be verified"
  check_archive "${scratch}" "${archive}"
  destination="${RUNNER_TOOL_CACHE:?}/kubectl-deck/${tag}/${arch}"
  mkdir -p "${destination}"
  extract "${scratch}" "${archive}" "${destination}" "${binary}"
  chmod +x "${destination}/${binary}"
  echo "${destination}" >>"${GITHUB_PATH:?}"
  rm -rf "${scratch}"
  echo "installed kubectl-deck ${tag} (${os}/${arch})"
}

# seconds_of reads a duration of whole hours, minutes and seconds, such as 1m30s.
seconds_of() {
  local rest="$1" total=0 unit
  [ "${rest}" != 0 ] || rest=0s
  while [[ "${rest}" =~ ^([0-9]+)(h|m|s)(.*)$ ]]; do
    case "${BASH_REMATCH[2]}" in h) unit=3600 ;; m) unit=60 ;; *) unit=1 ;; esac
    total=$((total + 10#${BASH_REMATCH[1]} * unit))
    rest="${BASH_REMATCH[3]}"
  done
  [ -n "$1" ] && [ -z "${rest}" ] || fail "wait-timeout must be a duration such as 90s or 2m, not $1"
  echo "${total}"
}

# entry_names reads SETUP_FORWARDS into names: one per line or separated by commas.
entry_names() {
  local line
  names=()
  while IFS= read -r line; do
    line="${line#"${line%%[![:space:]]*}"}"
    line="${line%"${line##*[![:space:]]}"}"
    [ -n "${line}" ] || continue
    case "${line}" in -*) fail "an entry name cannot start with a dash: ${line}" ;; esac
    names+=("${line}")
  done < <(printf '%s\n' "${SETUP_FORWARDS:-}" | tr ',\r' '\n ')
  [ "${#names[@]}" -gt 0 ] || fail "forwards names no entry"
}

is_ready() { grep -qx '# ready' "$1"; }

# wait_ready returns when up wrote its ready line; it fails when up ended or the safety net ran out.
wait_ready() { # pid out err seconds
  local deadline=$((SECONDS + $4))
  until is_ready "$2"; do
    if ! kill -0 "$1" 2>/dev/null; then
      is_ready "$2" && return
      cat "$3" >&2
      fail "kubectl deck up ended before the forwards were ready"
    fi
    if [ "${SECONDS}" -ge "${deadline}" ]; then
      kill "$1" 2>/dev/null || true
      cat "$3" >&2
      fail "the forwards were not ready after $4 seconds"
    fi
    sleep 0.2
  done
}

start_forwards() {
  local timeout="${SETUP_WAIT_TIMEOUT:-2m}" limit scratch pid
  [ -n "${SETUP_CONTEXT:-}" ] || fail "context is needed when forwards is set"
  limit=$(($(seconds_of "${timeout}") + START_MARGIN))
  entry_names
  scratch="$(mktemp -d "${RUNNER_TEMP:?}/deck-up.XXXXXX")"
  # nohup and no input: the forwards stay up after this step, until the job ends.
  nohup "${KUBECTL}" deck up "${names[@]}" --context "${SETUP_CONTEXT}" -o env --wait-timeout "${timeout}" \
    >"${scratch}/out" 2>"${scratch}/err" </dev/null &
  pid=$!
  wait_ready "${pid}" "${scratch}/out" "${scratch}/err" "${limit}"
  cat "${scratch}/err" >&2
  grep -E '^DECK_[A-Z0-9_]*_URL=' "${scratch}/out" >>"${GITHUB_ENV:?}" || fail "no entry of forwards has a forward"
}

case "${1:-}" in
  install) install_deck ;;
  forwards) start_forwards ;;
  *) fail "usage: install.sh install|forwards" ;;
esac
