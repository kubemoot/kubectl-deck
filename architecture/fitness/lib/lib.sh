# shellcheck shell=bash
# Shared by every fitness function. Hand-written and tested by verify/; a generator never writes it.
# A function is `bash fitness/<rule-id>.sh [root]`: exit 0 = the rule holds in root (default: the repository), exit 1 =
# a violation, each printed as FAIL [<rule>/<case>] with a reason.

ARCH_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
ARCH_REPO="$(cd "${ARCH_DIR}/.." && pwd)"
# shellcheck source-path=SCRIPTDIR source=sources.sh
source "${ARCH_DIR}/fitness/lib/sources.sh"

# arch_statements: every ADL statement, one per line (file, line, keyword, ref, text; see adl.awk).
arch_statements() { awk -f "${ARCH_DIR}/fitness/lib/adl.awk" "${ARCH_DIR}"/adl/*.adl; }

# arch_define <name>: the value of the DEFINE <KIND> <name> AS <value> line of the rules, so a list a case names is
# written once, in the rule, and the function reads it from there.
arch_define() {
  arch_statements | awk -F'\t' -v n="$1" '$3 == "DEFINE" { s = $5; sub(/^DEFINE [A-Z]+ /, "", s); if (index(s, n " AS ") == 1) { print substr(s, length(n) + 5); exit } }'
}

# arch_init <rule-id> [root]: enter root and load the rule's headline (ADL_LINE) and its case ids (ARCH_CASES, space
# separated). ARCH_START_DIR is the directory the function started in.
arch_init() {
  RULE="$1"
  # shellcheck disable=SC2034 # read by the functions that source this file
  ARCH_START_DIR="$(pwd)"
  ROOT="$(cd "${2:-${ARCH_REPO}}" && pwd)"
  FAILURES=0
  ADL_LINE="$(arch_statements | awk -F'\t' -v r="${RULE}" '$4 == r { print $5; exit }')"
  ARCH_CASES="$(arch_statements | awk -F'\t' -v r="${RULE}/" 'index($4, r) == 1 { printf "%s%s", sep, substr($4, length(r) + 1); sep = " " }')"
  [ -n "${ADL_LINE}" ] || { echo "FAIL [${RULE}] no such rule in architecture/adl" >&2; exit 2; }
  cd "${ROOT}" || exit 2
  # Every arch_fail is also written to a file, so one made in a subshell (a pipeline, a $(...) or a <(...)) still counts.
  # The file is unlinked at once and kept open for writing and for reading, so nothing is left behind however the function exits.
  local log
  log="$(mktemp "${TMPDIR:-/tmp}/arch-fail.XXXXXX")"
  # shellcheck disable=SC2094 # one descriptor writes the file and the other reads it back from the start
  exec {ARCH_FAIL_FD}>"${log}" {ARCH_FAIL_RD}<"${log}"
  rm -f "${log}"
}

# arch_fail [case] <message>: report one violation. When the first word is a case id of the rule, the line names
# the case, FAIL [<rule>/<case>]; otherwise it names the rule, FAIL [<rule>].
arch_fail() {
  local tag="${RULE}"
  if [ "$#" -gt 0 ] && [ -n "$1" ] && [[ " ${ARCH_CASES} " == *" $1 "* ]]; then
    tag="${RULE}/$1"
    shift
  fi
  echo "FAIL [${tag}] $*" >&2
  FAILURES=$((FAILURES + 1))
  if [ -n "${ARCH_FAIL_FD:-}" ]; then echo "${tag}" >&"${ARCH_FAIL_FD}"; fi
}

# arch_done: exit 1 when any violation was reported, in this shell or in a subshell; else print PASS.
arch_done() {
  if [ -n "${ARCH_FAIL_RD:-}" ]; then
    FAILURES=$(($(wc -l <&"${ARCH_FAIL_RD}") + 0))
  fi
  if [ "${FAILURES}" -gt 0 ]; then
    echo "[${RULE}] ${FAILURES} violation(s) of: ${ADL_LINE}" >&2
    exit 1
  fi
  echo "PASS [${RULE}]"
}

# arch_path_re <define-name>: an extended regular expression that matches the path (./path) of any file in or equal to
# one of the paths the DEFINE names, for arch_in and arch_out.
arch_path_re() {
  local words w out=""
  words="$(arch_define "$1")"
  for w in ${words}; do
    w="${w//./\\.}"
    out="${out:+${out}|}${w}"
  done
  printf '^\\./(%s)(/|$)\n' "${out}"
}

# arch_in <path-regex> / arch_out <path-regex>: keep the evidence lines (./path:line:text, on stdin) whose path matches,
# or does not match, the regular expression.
arch_in() { ARCH_RE="$1" awk -F: '$1 ~ ENVIRON["ARCH_RE"]'; }
arch_out() { ARCH_RE="$1" awk -F: '$1 !~ ENVIRON["ARCH_RE"]'; }
