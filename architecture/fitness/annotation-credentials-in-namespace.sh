#!/usr/bin/env bash
# Rule: annotation-credentials-in-namespace
# ADL: NEVER [annotation-credentials-in-namespace] a credential named by an annotation is read from another namespace: discovery builds it only through the annotation parser, which takes no namespace
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init annotation-credentials-in-namespace "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

discovery="$(arch_in "$(arch_path_re discovery-package)" <<<"${code}")"

# builds-a-credential-by-hand
grep -E '\bCredential\{' <<<"${discovery}" |
  report builds-a-credential-by-hand "builds a credential value itself"

# never-parses-an-annotation
grep -qE 'credential\.ParseAnnotation\(' <<<"${discovery}" || arch_fail never-parses-an-annotation "discovery has no call of credential.ParseAnnotation"
arch_done
