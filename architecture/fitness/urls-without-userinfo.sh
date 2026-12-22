#!/usr/bin/env bash
# Rule: urls-without-userinfo
# ADL: NEVER [urls-without-userinfo] an address with user info reaches the opener, the probe or the settings: weburl Validate refuses user info, and each place an address enters deck takes it only through Validate
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources by function), judged with grep and awk over each function's code lines.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init urls-without-userinfo "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
# code: the evidence without comment-only lines
code="$(grep -Ev '^[^:]*:[0-9]+:\[[^]]*\] *//' <<<"${funcs}")"
validate_re='(^|[^A-Za-z0-9_])Validate[(]'

# validate-accepts-userinfo
weburl="$(arch_in "$(arch_path_re weburl-package)" <<<"${code}")"
body="$(grep -E ':[0-9]+:\[Validate\] ' <<<"${weburl}")"
[ -n "${body}" ] || arch_fail validate-accepts-userinfo "weburl has no Validate function"
if [ -n "${body}" ] && [ "$(grep -Ec '[.]User([^A-Za-z0-9_]|$)' <<<"${body}")" -eq 0 ]; then
  arch_fail validate-accepts-userinfo "weburl Validate never reads the parsed User field"
fi

# entry-point-skips-validate
missing="$(awk -v list="$(arch_define validating-functions)" -v re="${validate_re}" '
  BEGIN { n = split(list, e, /, */); for (i = 1; i <= n; i++) { split(e[i], p, " "); want[p[1] SUBSEP p[2]] = e[i] } }
  { split($0, a, ":"); dir = a[1]; sub(/^\.\//, "", dir); sub(/\/[^\/]*$/, "", dir)
    name = $0; sub(/^[^:]*:[0-9]+:\[/, "", name); t = name; sub(/\].*$/, "", name); sub(/^[^]]*\] /, "", t)
    if (t ~ re) ok[dir SUBSEP name] = 1 }
  END { for (k in want) if (!(k in ok)) print want[k] }' <<<"${code}" | sort)"
while IFS= read -r entry; do
  [ -z "${entry}" ] || arch_fail entry-point-skips-validate "${entry} does not call Validate"
done <<<"${missing}"

# discovery-skips-validate
discovery="$(arch_in "$(arch_path_re discovery-sources)" <<<"${code}")"
if [ "$(grep -Ec "${validate_re}" <<<"${discovery}")" -eq 0 ]; then
  arch_fail discovery-skips-validate "no discovery function calls Validate"
fi

# opener-starts-unvalidated
# opener-callee-is-not-judged: only exported functions are judged; an unexported helper only passes the reach on
unvalidated="$(awk -v openers="$(arch_define openers)" '
  function calls(text, name) { return text ~ ("(^|[^A-Za-z0-9_])" name "[(]") }
  BEGIN { n = split(openers, o, " "); for (i = 1; i <= n; i++) reach[o[i]] = 1 }
  { name = $0; sub(/^[^:]*:[0-9]+:\[/, "", name); t = name; sub(/\].*$/, "", name); sub(/^[^]]*\] /, "", t)
    body[name] = body[name] " " t; names[name] = 1 }
  END {
    do { grew = 0
      for (f in names) if (!(f in reach)) for (r in reach) if (calls(body[f], r)) { reach[f] = 1; grew = 1; break }
    } while (grew)
    for (f in names) {
      if (f !~ /^[A-Z]/ || !(f in reach)) continue
      if (calls(body[f], "Validate") || calls(body[f], "fileURL")) continue
      print f
    } }' <<<"$(arch_in "$(arch_path_re browser-package)" <<<"${code}")" | sort)"
while IFS= read -r fn; do
  [ -z "${fn}" ] || arch_fail opener-starts-unvalidated "exported browser function ${fn} reaches the opener without Validate or fileURL"
done <<<"${unvalidated}"
arch_done
