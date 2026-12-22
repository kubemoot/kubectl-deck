#!/usr/bin/env bash
# Rule: deck-writes-only-its-own-files
# ADL: NEVER [deck-writes-only-its-own-files] the file writers name a file deck does not own: a new file, a history or a cache, is a decision recorded in the rule and not a side effect
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init deck-writes-only-its-own-files "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

own="$(arch_define own-file-names)"
file_ext='\.(json|lock|tmp|log|db|txt|ya?ml|toml|ini|cfg|bak|pid|sock)$'
writers="$(arch_in "$(arch_path_re file-writers)" <<<"${code}")"
# names_in <case> <literal pattern> <quote to strip>: every file-name-like literal of the writers that is not an own name
names_in() {
  local line lit
  while IFS= read -r line; do
    while IFS= read -r lit; do
      [ -n "${lit}" ] || continue
      [[ "${lit}" == *://* ]] && continue # web-address-is-not-a-file-name: an address that ends like a file name names no file
      [[ " ${own} " == *" ${lit} "* ]] || arch_fail "$1" "${line%%:*}: names the file ${lit}, which deck does not own"
    done < <(grep -oE "$2" <<<"${line#*:*:}" | tr -d "$3" | grep -E "${file_ext}" || true)
  done <<<"${writers}"
}

# names-another-file
names_in names-another-file '"[^"]*"' '"'

# names-another-file-in-a-raw-string
# shellcheck disable=SC2016 # back quotes are the literal's delimiters, not a command substitution
names_in names-another-file-in-a-raw-string '`[^`]*`' '`'

# writes-the-kubeconfig
kube_re="$(arch_define kubeconfig-write-functions | tr -s ' ' '\n' | sed 's/\./\\./g' | paste -sd'|')"
while IFS= read -r hit; do
  [ -n "${hit}" ] || continue
  arch_fail writes-the-kubeconfig "${hit%%:*}: calls a kubeconfig write function: ${hit#*:*:}"
done < <(awk '{ t=$0; sub(/^[^:]*:[^:]*:/, "", t); if (t !~ /^[ \t]*\/\//) print }' <<<"${code}" | grep -E "(^|[^A-Za-z0-9_.])(${kube_re})\\(" || true)
arch_done
