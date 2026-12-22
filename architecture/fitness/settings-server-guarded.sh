#!/usr/bin/env bash
# Rule: settings-server-guarded
# ADL: NEVER [settings-server-guarded] the settings page is reachable by anything but the person who opened it: it listens only through the loopback package, every route is registered through the guard that checks the Host, the session cookie, the Origin and the CSRF token, and only the one-time address skips the cookie
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (those lines with their function), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init settings-server-guarded "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}
settings="$(arch_in "$(arch_path_re settings-package)" <<<"${funcs}")"
has() { local n; n="$(grep -cE "$1" <<<"$2")"; [ "${n}" -gt 0 ]; } # a count, never grep -q behind a pipe, which can break the pipe
in_fn() { grep -E "^[^:]+:[0-9]+:\[$1\] " <<<"${settings}" || true; } # the lines of one function

# listens-on-its-own
grep -E '\.(ListenAndServe|ListenAndServeTLS|ListenTCP|ListenConfig)\b|[{, ]Addr:' <<<"${settings}" |
  report listens-on-its-own "listens or sets a server address in the settings package"

# registers-a-route-around-the-guard
grep -E '\.(Handle|HandleFunc)\(' <<<"${settings}" | grep -vE '^[^:]+:[0-9]+:\[(handle|handleEntry)\] ' |
  report registers-a-route-around-the-guard "registers a route outside handle and handleEntry"

# second-entry-route
entries="$(in_fn routes | grep -E 'handleEntry\(' || true)"
[ "$(grep -c . <<<"${entries}")" -eq 1 ] || arch_fail second-entry-route "routes registers the one-time address $(grep -c . <<<"${entries}") times, not once"
grep -vF "\"$(arch_define entry-route)\"" <<<"${entries}" | report second-entry-route "handleEntry registers a route other than the one-time address"

# guard-skips-a-check
need() { # function, callee
  has "(^|[^A-Za-z])$2\(" "$(in_fn "$1")" || arch_fail guard-skips-a-check "$1 no longer calls $2"
}
need handle guard
need handleEntry hostGuard
need guard hostGuard
for check in $(arch_define guard-checks); do need guard "${check}"; done
need hostGuard hostOK

# server-skips-the-secure-handler
servers="$(grep -E 'http\.Server\{' <<<"${settings}" || true)"
[ "$(grep -c . <<<"${servers}")" -eq 1 ] || arch_fail server-skips-the-secure-handler "the settings package has $(grep -c . <<<"${servers}") http servers, not one"
holder="$(sed -E 's/^[^:]+:[0-9]+:\[([^]]*)\].*/\1/' <<<"${servers}" | head -n 1)"
has 'Handler:[[:space:]]*s\.secure\(' "$(in_fn "${holder}")" || arch_fail server-skips-the-secure-handler "the server's handler is not s.secure(...)"
grep -qE '\bListenFree\(' <<<"${settings}" || arch_fail server-skips-the-secure-handler "the listener no longer comes from ListenFree"
arch_done
