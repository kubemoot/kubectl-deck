#!/usr/bin/env bash
# Rule: settings-host-not-forwards
# ADL: NEVER [settings-host-not-forwards] the settings page shares a cookie host with a forwarded application: its address and Host allowlist are 127.0.0.1 only, never localhost, which is the host of the forwards
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init settings-host-not-forwards "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}
settings="$(arch_in "$(arch_path_re settings-host-sources)" <<<"${code}")"

# names-localhost
grep -iE '"[^"]*localhost' <<<"${settings}" | report names-localhost "names localhost in a string"

# builds-an-address-with-the-forward-host
for fn in $(arch_define forward-host-functions); do
  grep -F "${fn}(" <<<"${settings}" | report builds-an-address-with-the-forward-host "calls ${fn}"
done

# never-uses-the-settings-host
grep -qE '\bSettingsHost\(' <<<"${settings}" || arch_fail never-uses-the-settings-host "no settings source calls SettingsHost"
arch_done
