#!/usr/bin/env bash
# Rule: settings-cookie-path-scoped
# ADL: NEVER [settings-cookie-path-scoped] the settings session cookie is set outside the server's random path prefix or without HttpOnly and SameSite Strict: every cookie is a cookie literal whose path is the prefix, and the server serves only paths under that prefix
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (those lines with their function), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init settings-cookie-path-scoped "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}
settings="$(arch_in "$(arch_path_re settings-cookie-sources)" <<<"${code}")"

# literals: each http.Cookie literal of the settings package on one line, joined from its opening to its closing brace
literals="$(awk '
  { n = index($0, ":"); path = substr($0, 1, n - 1); rest = substr($0, n + 1); m = index(rest, ":"); text = substr(rest, m + 1); ln = substr(rest, 1, m - 1) }
  open == 0 && (i = index(text, "http.Cookie{")) { buf = substr(text, i); start = path ":" ln; open = 1; depth = 0; text = "" }
  open == 1 {
    if (text != "") buf = buf " " text
    t = buf; depth = gsub(/\{/, "{", t) - gsub(/\}/, "}", t)
    if (depth <= 0) { print start ": " buf; open = 0 }
  }' <<<"${settings}")"

# cookie-path-is-not-the-prefix
grep -vE 'Path:[^,}]*\bprefix\b' <<<"${literals}" | report cookie-path-is-not-the-prefix "a cookie literal whose path is not the server's prefix"

# cookie-not-http-only
grep -vE 'HttpOnly:[[:space:]]*true' <<<"${literals}" | report cookie-not-http-only "a cookie literal without HttpOnly true"

# cookie-not-same-site-strict
grep -vE 'SameSite:[[:space:]]*http\.SameSiteStrictMode' <<<"${literals}" | report cookie-not-same-site-strict "a cookie literal without SameSite strict"

# cookie-set-from-a-variable
grep -E 'http\.SetCookie\(' <<<"${settings}" | grep -vF '&http.Cookie{' | report cookie-set-from-a-variable "sets a cookie from something other than a cookie literal"

# route-outside-the-prefix
grep -qE 'Handler:.*\.underPrefix\(' <<<"${settings}" || arch_fail route-outside-the-prefix "the server's handler does not go through underPrefix"

# prefix-not-enforced
under="$(arch_in "$(arch_path_re settings-cookie-sources)" <<<"${funcs}" | grep -E '^[^:]+:[0-9]+:\[underPrefix\] ' || true)"
for fn in $(arch_define prefix-functions); do
  grep -qE "\\b${fn}\\(" <<<"${under}" || arch_fail prefix-not-enforced "underPrefix does not call ${fn}"
done
arch_done
