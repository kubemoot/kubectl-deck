#!/usr/bin/env bash
# Rule: production-context-copies-nothing
# ADL: NEVER [production-context-copies-nothing] a production context gets a login copied or sent, or forwards started by up without the forward flag: the login chooser asks the production check before anything prepares a login, its production branch ends a header login and prepares none, and up asks its guard before it starts anything
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources by function), judged with awk over the body of each named function and grep for its calls.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init production-context-copies-nothing "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
session="$(arch_in "$(arch_path_re production-session-package)" <<<"${funcs}")"
command_pkg="$(arch_in "$(arch_path_re production-command-package)" <<<"${funcs}")"
chooser="$(arch_define login-chooser)"
preparer="$(arch_define login-preparer)"
fallback="$(arch_define header-fallback)"
check="$(arch_define production-check)"
ender="$(arch_define login-ender)"

# clean(s): s without its comments, and with nothing inside its strings and runes
# shellcheck disable=SC2016 # an awk program
clean_awk='
  function clean(s,    out, tok) {
    if (incmt) { if (!match(s, /\*\//)) return ""; s = substr(s, RSTART + 2); incmt = 0 }
    out = ""
    while (match(s, /"([^"\\]|\\.)*"|\047([^\047\\]|\\.)*\047|`[^`]*`|\/\/.*|\/\*([^*]|\*+[^*\/])*\*+\/|\/\*.*/)) {
      tok = substr(s, RSTART, RLENGTH)
      out = out substr(s, 1, RSTART - 1) (substr(tok, 1, 1) == "/" ? " " : "\"\"")
      if (substr(tok, 1, 2) == "/*" && tok !~ /\*\/$/) incmt = 1
      s = substr(s, RSTART + RLENGTH)
    }
    return out s
  }
'

# body <evidence> <function>: the code of every function of that name on one line, its declaration lines left out and
# its statements parted by ";"
body() {
  grep -E "^[^:]+:[0-9]+:\[$2\] " <<<"$1" | sed -E 's/^[^:]+:[0-9]+:\[[^]]*\] //' |
    awk "${clean_awk}"'
      { s = clean($0); sub(/[ \t]+$/, "", s) }
      s ~ /^func / { if (s !~ /\}$/) next; sub(/^[^{]*[{]/, "", s); sub(/[}]$/, "", s) }
      { printf "%s%s", s, (s ~ /(&&|[|][|]|[(,.])$/ ? " " : ";") }
    '
}

# call_at <code> <name>: the position of the first call of the name, 0 when there is none
call_at() {
  awk -v name="$2" '{ print match($0, "(^|[^A-Za-z0-9_])" name "[(]") ? RSTART : 0 }' <<<"${1:- }"
}

# ifs: for every if statement of a function, its condition and the text of its block
# shellcheck disable=SC2016 # an awk program
ifs_awk='
  # the position of the brace that opens the block of the condition that starts s
  function opening(s,    i, c, d) {
    for (i = 1; i <= length(s); i++) {
      c = substr(s, i, 1)
      if (c ~ /[([]/) d++
      if (c ~ /[])]/) d--
      if (c == "{" && d == 0) return i
    }
    return 0
  }
  # the text of the block opened at i
  function block(s, i,    j, c, d) {
    for (j = i; j <= length(s); j++) {
      c = substr(s, j, 1)
      if (c == "{") d++
      if (c == "}" && --d == 0) break
    }
    return substr(s, i + 1, j - i - 1)
  }
  # the condition without its init statement, blanks and the parentheses around all of it
  function bare(c) {
    sub(/^.*;/, "", c); gsub(/[ \t]/, "", c)
    while (c ~ /^[(].*[)]$/ && wraps(c)) c = substr(c, 2, length(c) - 2)
    return c
  }
  function wraps(c,    i, d, x) {
    for (i = 1; i < length(c); i++) {
      x = substr(c, i, 1)
      if (x == "(") d++
      if (x == ")" && --d == 0) return 0
    }
    return 1
  }
  function is_check(c) { return c ~ ("^([A-Za-z0-9_]+([(][)])?[.])*" check "[(][^()]*[)]$") }
  # the values of the returns of a block: "n" for nil, "o" for another value, "e" for none
  function returns(s,    v, out) {
    while (match(s, /(^|[;{}: \t])return([ \t;}]|$)/)) {
      s = substr(s, RSTART + RLENGTH - 1)
      v = s; sub(/[;}].*$/, "", v); gsub(/[ \t]/, "", v)
      out = out (v == "nil" ? "n" : v == "" ? "e" : "o")
    }
    return out
  }
'

# login-prepared-in-production
# shellcheck disable=SC2016 # an awk program
chooser_awk='
  {
    s = $0; past = 0
    while (match(s, /(^|[^A-Za-z0-9_])if /)) {
      start = past + RSTART
      past += RSTART + RLENGTH - 1
      s = substr(s, RSTART + RLENGTH)
      at = opening(s)
      if (at && is_check(bare(substr(s, 1, at - 1)))) { print start; print block(s, at); exit }
    }
  }
'
chooser_code="$(body "${session}" "${chooser}")"
found="$(awk -v check="${check}" "${ifs_awk}${chooser_awk}" <<<"${chooser_code}")"
production_block=""
if [ -z "${found}" ]; then
  arch_fail login-prepared-in-production "${chooser} of the session package is missing, or has no if on ${check}()"
else
  production_block="$(sed -n '2,$p' <<<"${found}")"
  prepared="$(call_at "${chooser_code}" "${preparer}")"
  if [ "${prepared}" -gt 0 ] && [ "${prepared}" -lt "$(sed -n 1p <<<"${found}")" ]; then
    arch_fail login-prepared-in-production "${chooser} calls ${preparer} before it asks ${check}()"
  fi
fi

other_callers="$(grep -vE "^[^:]+:[0-9]+:\[(${chooser}|${fallback})\] |^[^:]+:[0-9]+:\[[^]]*\] func " <<<"${session}" |
  awk "${clean_awk}"'{ match($0, /^[^:]+:[0-9]+:\[[^]]*\] /); print substr($0, 1, RLENGTH) clean(substr($0, RLENGTH + 1)) }' |
  grep -E "\] .*(^|[^A-Za-z0-9_])${preparer}[(]|\] ${preparer}[(]")"
while IFS= read -r hit; do
  [ -z "${hit}" ] || arch_fail login-prepared-in-production "${hit%% *} calls ${preparer}"
done <<<"${other_callers}"

# Prepare on the result of an Auth call, chained or held in a variable, anywhere but in the login preparer
# shellcheck disable=SC2016 # an awk program
auth_awk='
  function judge(    s, v) {
    s = code; code = ""
    if (s == "" || allowed) return
    gsub(/[.][ \t]+/, ".", s)
    if (s ~ ("(^|[^A-Za-z0-9_])Auth[(]" args "[)][.]Prepare[(]")) { print where; return }
    while (match(s, "[A-Za-z_][A-Za-z0-9_]*([ \t]+[A-Za-z0-9_.]+)?[ \t]*:?=[ \t]*([A-Za-z0-9_]+([(][)])?[.])*Auth[(]")) {
      v = substr(s, RSTART, RLENGTH); sub(/[^A-Za-z0-9_].*$/, "", v)
      s = substr(s, RSTART + RLENGTH)
      if (s ~ ("(^|[^A-Za-z0-9_.])" v "[.]Prepare[(]")) { print where; return }
    }
  }
  BEGIN { args = "([^()]|[(]([^()]|[(][^()]*[)])*[)])*" }
  {
    match($0, /^[^:]+:[0-9]+:\[[^]]*\] /)
    head = substr($0, 1, RLENGTH); text = substr($0, RLENGTH + 1)
    split(head, part, ":")
    fn = head; sub(/^[^[]*\[/, "", fn); sub(/\] $/, "", fn)
    key = part[1] SUBSEP fn
    if (key != last) { judge(); last = key; incmt = 0; where = part[1] " [" fn "]"; allowed = (fn == preparer && part[1] ~ ENVIRON["HOME_RE"]) }
    code = code " " clean(text)
  }
  END { judge() }
'
direct="$(HOME_RE="$(arch_path_re production-session-package)" awk -v preparer="${preparer}" "${clean_awk}${auth_awk}" <<<"${funcs}")"
while IFS= read -r hit; do
  [ -z "${hit}" ] || arch_fail login-prepared-in-production "${hit} calls Prepare on the result of an Auth call"
done <<<"${direct}"

# header-injected-in-production: not judged when the chooser has no production if
# a-login-withheld-may-be-said: an allowance, honored by judging only the ender, the returns and the preparer
if [ -n "${found}" ]; then
  [ "$(call_at "${production_block}" "${ender}")" -gt 0 ] ||
    arch_fail header-injected-in-production "the production block of ${chooser} does not call ${ender}"
  values="$(awk "${ifs_awk}"'{ all = all $0 } END { print returns(all) }' <<<"${production_block}")"
  [[ "${values}" =~ ^n+$ ]] ||
    arch_fail header-injected-in-production "the production block of ${chooser} does not return nil"
  [ "$(call_at "${production_block}" "${preparer}")" -eq 0 ] ||
    arch_fail header-injected-in-production "the production block of ${chooser} calls ${preparer}"
fi

# up-forwards-without-the-flag
runner="$(arch_define up-runner)"
guard="$(arch_define up-guard)"
starter="$(arch_define up-starter)"
runner_code="$(body "${command_pkg}" "${runner}")"
asked="$(call_at "${runner_code}" "${guard}")"
started="$(call_at "${runner_code}" "${starter}")"
if [ "${asked}" -eq 0 ] || [ "${started}" -eq 0 ] || [ "${asked}" -gt "${started}" ]; then
  arch_fail up-forwards-without-the-flag "${runner} of the command package does not call ${guard} before ${starter}"
fi
# shellcheck disable=SC2016 # an awk program
guard_awk='
  function not_flag(c) { return c ~ ("^![(]*[*]?([A-Za-z0-9_]+[.])*" flag "[)]*$") }
  # true when the condition is the check and the negated flag joined by and, in either order
  function joined(c,    p) {
    if (split(c, p, "&&") != 2) return 0
    return (is_check(p[1]) && not_flag(p[2])) || (is_check(p[2]) && not_flag(p[1]))
  }
  {
    s = $0
    while (match(s, /(^|[^A-Za-z0-9_])if /)) {
      s = substr(s, RSTART + RLENGTH)
      at = opening(s)
      if (at && joined(bare(substr(s, 1, at - 1))) && returns(block(s, at)) ~ /o/) { print "guarded"; exit }
    }
  }
'
guarded="$(body "${command_pkg}" "${guard}" | awk -v check="${check}" -v flag="$(arch_define forward-flag)" "${ifs_awk}${guard_awk}")"
[ -n "${guarded}" ] ||
  arch_fail up-forwards-without-the-flag "${guard} is missing, or does not refuse on ${check}() && !$(arch_define forward-flag)"
arch_done
