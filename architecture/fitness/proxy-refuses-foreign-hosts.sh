#!/usr/bin/env bash
# Rule: proxy-refuses-foreign-hosts
# ADL: NEVER [proxy-refuses-foreign-hosts] the service proxy listener passes on a request whose Host is not one of this listener's own names on its own port: its name.localhost and the loopback names of this machine, each compared whole, checked by the one handler that serves the listener
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (those lines with their function), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init proxy-refuses-foreign-hosts "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail serves-without-comparing-the-host "no Go source found, so nothing can be checked"; arch_done; }
report() { # case: one failure per finding on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}"
  done
}
check="$(arch_define host-check)"
matchers="$(arch_define host-matchers)"
constructor="$(arch_define handler-constructor)"
steps="$(arch_define forwarding-steps)"
steps_re="${steps// /|}"
check_file="$(arch_define host-check-file)"
handler="$(arch_in "$(arch_path_re proxy-handler-file)" <<<"${funcs}")"
proxy="$(arch_in "$(arch_path_re proxy-package)" <<<"${funcs}")"
host_package="$(ARCH_RE="^\\./${check_file%/*}/[^/]+\$" awk -F: '$1 ~ ENVIRON["ARCH_RE"]' <<<"${funcs}")"

# serves-without-comparing-the-host
serve="$(grep -E '^[^:]+:[0-9]+:\[ServeHTTP\] ' <<<"${handler}" || true)"
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
serve_findings="$(awk -v check="${check}" -v steps="${steps_re}" '
  function braces(s,    t, o) { t = s; o = gsub(/\{/, "", t); return o - gsub(/\}/, "", t) }
  function refusal(s,    call) {
    call = "([A-Za-z_]+\\.)?" check "\\(" host ",.*\\)"
    if (s ~ ("^if !" call "( \\|\\| [^&]*)? \\{$")) return 1
    if (s ~ ("^if [A-Za-z_]+ :?= " call "; ![A-Za-z_]+ \\{$")) return 1
    return verdict != "" && s ~ ("^if !" verdict "( \\|\\| [^&]*)? \\{$")
  }
  function admission(s) { return s ~ ("^if ([A-Za-z_]+\\.)?" check "\\(" host ",[^|]*\\) \\{$") }
  {
    at = $0; sub(/:\[.*/, "", at)
    s = $0; sub(/^[^\]]*\] /, "", s); sub(/^[[:space:]]+/, "", s); sub(/[[:space:]]*\/\/.*$/, "", s)
  }
  s ~ /^func / {
    seen = 1; host = "r\\.Host"
    if (match(s, /[A-Za-z_]+ \*http\.Request/)) { r = substr(s, RSTART, RLENGTH); sub(/ .*/, "", r); host = r "\\.Host" }
    depth = braces(s); next
  }
  s ~ ("^[A-Za-z_]+ :?= " host "$") { alias = s; sub(/ .*/, "", alias); host = "(" host "|" alias ")" }
  s ~ ("^[A-Za-z_]+ :?= ([A-Za-z_]+\\.)?" check "\\(" host ",") { verdict = s; sub(/ .*/, "", verdict) }
  s ~ ("(^|[^A-Za-z0-9_])(" steps ")\\(") {
    taken++
    if (!guarded && !inside) print at ": takes a forwarding step before " check " has refused a foreign Host"
  }
  depth == 1 && refusal(s) { refusing = 1 }
  depth == 1 && admission(s) { inside = 1 }
  refusing && depth == 2 && s ~ /^(return($| )|panic\()/ { left = 1 }
  {
    depth += braces(s)
    if (refusing && depth == 1) { refusing = 0; if (left) guarded = 1; else print at ": carries on when " check " refuses" }
    if (inside && (depth == 1 || s ~ /^\} else/)) inside = 0
  }
  END {
    if (!seen) print "the handler file has no ServeHTTP method"
    else if (!taken) print "ServeHTTP of the handler file takes none of the forwarding steps, so nothing shows the check comes first"
  }
' <<<"${serve}")" || arch_fail serves-without-comparing-the-host "ServeHTTP could not be read"
report serves-without-comparing-the-host <<<"${serve_findings}"

# The host matchers, and the functions of their package they call: one record per finding, "<case> <what>".
# Honors port-splitter-may-test-brackets (a test against punctuation reads the form, not the name),
# loopback-names-are-its-own (equality with a whole name is never a finding) and
# redirects-may-name-another-forward (AnyOwnHost is judged only when a matcher calls it).
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
matcher_findings="$(ARCH_FILE="./${check_file}" awk -v matchers="${matchers}" '
  function word(s, w) { return s ~ ("(^|[^A-Za-z0-9_.])" w "([^A-Za-z0-9_]|$)") }
  function calls(s, g) { return s ~ ("(^|[^A-Za-z0-9_.])" g "\\(") }
  function tainted_in(f, s,    v) { for (v in taint) if (index(v, f SUBSEP) == 1 && word(s, substr(v, length(f) + 2))) return 1; return 0 }
  function part_test(s,    t) {
    t = s
    gsub(/(strings|bytes)\.[A-Za-z]+\([^()]*, *("[].:[]+"|\047[].:[]\047)\)/, "", t)
    return t ~ /(strings|bytes)\.(HasPrefix|HasSuffix|Contains|ContainsAny|Index|LastIndex|Cut|CutPrefix|CutSuffix|TrimPrefix|TrimSuffix|TrimLeft|TrimRight)(Func)?\(/ ||
      t ~ /\.(MatchString|FindString)\(|regexp\.Match/ ||
      t ~ /[A-Za-z0-9_]\[[^]]*:[^]]*\] *[!=]=/ || t ~ /[!=]= *[A-Za-z0-9_]+\[[^]]*:[^]]*\]/
  }
  function port_line(f, s,    g) {
    if (s ~ /[!=]=/ && tainted_in(f, s)) return 1
    for (g in compares) if (g != f && calls(s, g) && tainted_in(f, s)) return 1
    return 0
  }
  {
    f = $0; sub(/^[^\[]*\[/, "", f); sub(/\].*/, "", f)
    if (f == "") next
    s = $0; sub(/^[^\]]*\] /, "", s); sub(/[[:space:]]+\/\/.*$/, "", s)
    path = $0; sub(/:.*/, "", path)
    at = $0; sub(/:\[.*/, "", at)
    known[f] = 1
    if (path == ENVIRON["ARCH_FILE"]) here[f] = 1
    n++; fn[n] = f; code[n] = s; where[n] = at
    if (s ~ /^func / && match(s, /[(, ][A-Za-z_]+ int[,)]/)) { p = substr(s, RSTART + 1, RLENGTH - 6); taint[f, p] = 1 }
  }
  END {
    count = split(matchers, m, " ")
    for (i = 1; i <= count; i++) if (m[i] in here) used[m[i]] = 1; else print "matches-part-of-the-name the host check file has no matcher " m[i]
    for (round = 1; round <= 5; round++) {
      for (i = 1; i <= n; i++) {
        f = fn[i]; s = code[i]
        if (f in used) for (g in known) if (g != f && calls(s, g)) used[g] = 1
        if (s ~ /^[[:space:]]*[A-Za-z_]+ :?= / && tainted_in(f, s)) { v = s; sub(/^[[:space:]]*/, "", v); sub(/ .*/, "", v); taint[f, v] = 1 }
        if (port_line(f, s)) compares[f] = 1
      }
    }
    for (i = 1; i <= n; i++) if (fn[i] in used && part_test(code[i])) print "matches-part-of-the-name " where[i] ": " fn[i] " tests only part of the name"
    for (i = 1; i <= n; i++) {
      f = fn[i]; s = code[i]
      for (j = 1; j <= count; j++) if (m[j] == f) break
      if (j > count) continue
      if (port_line(f, s)) done_port[f] = 1
      if (!done_port[f] && s ~ /(^|[^A-Za-z0-9_])return / && s !~ /return (("", )?false|"", *false)/) print "ignores-the-port " where[i] ": " f " answers before it compares the port"
    }
    for (i = 1; i <= count; i++) if (m[i] in here && !(m[i] in compares)) print "ignores-the-port " m[i] " never compares the port of the Host with the port of the listener"
  }
' <<<"${host_package}")" || arch_fail matches-part-of-the-name "the host matchers could not be read"

# matches-part-of-the-name
report matches-part-of-the-name <<<"$(sed -n 's/^matches-part-of-the-name //p' <<<"${matcher_findings}")"

# ignores-the-port
report ignores-the-port <<<"$(sed -n 's/^ignores-the-port //p' <<<"${matcher_findings}")"

# second-handler-skips-the-check
count() { grep -cE "$1" <<<"${proxy}" || true; }
held="$(sed -nE "s/.*(^|[^A-Za-z0-9_])([A-Za-z_]+) :?= ${constructor}\\(.*/\\2/p" <<<"${proxy}" | paste -sd '|')"
own="(${constructor}\\(${held:+|(${held})([^A-Za-z0-9_(.]|\$)})"
field='([^A-Za-z0-9_]Handler:|\.Handler[[:space:]]*=([^=]|$))'
report second-handler-skips-the-check <<<"$(grep -E "${field}" <<<"${proxy}" | grep -vE "(Handler:|\\.Handler[[:space:]]*=)[[:space:]]*${own}" |
  sed 's/$/ : serves a handler the constructor did not return/')"
report second-handler-skips-the-check <<<"$(grep -E '\.(Handle|HandleFunc)\(|NewServeMux|DefaultServeMux|http\.(Serve|ServeTLS|ListenAndServe|ListenAndServeTLS)\(' <<<"${proxy}" |
  sed 's/$/ : registers or serves another handler beside the constructor'\''s/')"
servers="$(count 'http\.Server(\{|\))')"
handlers="$(count "(Handler:|\\.Handler[[:space:]]*=)[[:space:]]*${own}")"
[ "${servers}" -gt 0 ] && [ "${handlers}" -ge "${servers}" ] ||
  [ "$(count "${field}")" -gt "${handlers}" ] ||
  arch_fail second-handler-skips-the-check "the proxy package has ${servers} http servers and ${handlers} of them given ${constructor}"
arch_done
