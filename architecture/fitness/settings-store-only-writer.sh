#!/usr/bin/env bash
# Rule: settings-store-only-writer
# ADL: NEVER [settings-store-only-writer] a file is written by a package other than the settings store and lock packages, or the lock package depends on the settings store package
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init settings-store-only-writer "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# writes-outside-the-writers
pattern=""
for fn in $(arch_define write-functions); do pattern="${pattern:+${pattern}|}${fn//./\\.}"; done
grep -E "\\b(${pattern})\\(" <<<"${code}" | arch_out "$(arch_path_re file-writers)" |
  report writes-outside-the-writers "writes a file outside the settings store and lock packages"

# lock-imports-the-settings-store
grep -E '^[^:]+:[0-9]+:[[:space:]]*(import )?([A-Za-z_]+ )?"[^"]*/internal/config"' <<<"${code}" | arch_in "$(arch_path_re lock-package)" |
  report lock-imports-the-settings-store "the lock package imports the settings store package"
arch_done
