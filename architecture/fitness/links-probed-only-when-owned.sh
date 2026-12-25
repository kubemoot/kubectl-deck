#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file, to loopback addresses or to routes found on the current cluster, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source, the route source mark and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-functions reader, judged per function body with awk
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"

if ! CODE="$(arch_read_go_functions)"; then
  arch_fail probe-outside-the-controller "no Go source to read"
  arch_done
fi

CTL_RE="$(arch_path_re controller-package)"
PC_RE="$(arch_path_re pagecheck-package)"
FWD_RE="$(arch_path_re forward-checker)"
SRC_RE="$(arch_path_re route-source-package)"
PROBES="$(arch_define probe-functions)"
LOOPBACK_ONLY="$(arch_define loopback-only-probes)"
LOOPBACK_TEST="$(arch_define loopback-test)"
EVIDENCE="$(arch_define ownership-evidence)"
MARK="$(arch_define route-source-mark)"
BUILDER="$(arch_define route-link-builder)"
LOOK="$(arch_define route-look)"
DISCOVERY="$(arch_define route-discovery)"
PC_DIR="$(arch_define pagecheck-package)"
export CTL_RE PC_RE FWD_RE SRC_RE PROBES LOOPBACK_ONLY LOOPBACK_TEST EVIDENCE MARK BUILDER LOOK DISCOVERY PC_DIR

# Shared awk: cuts the evidence into units (one per function, and one per file for the lines outside them), with
# strings and comments removed, the declared name cut off the first line, and each file's import names.
# shellcheck disable=SC2016
AWK_LIB='
function clean(s,   out, i) {
  if (blk[file]) { i = index(s, "*/"); if (!i) return ""; s = substr(s, i + 2); blk[file] = 0 }
  gsub(/"([^"\\]|\\.)*"/, "\"\"", s); gsub(/`[^`]*`/, "\"\"", s); gsub(/\047([^\047\\]|\\.)+\047/, "0", s)
  gsub(/\/\*([^*]|\*+[^*\/])*\*+\//, " ", s); sub(/\/\/.*/, "", s)
  i = index(s, "/*"); if (i) { s = substr(s, 1, i - 1); blk[file] = 1 }
  return s
}
function imported(s,   n, p, alias, path) {
  if (s !~ /^[ \t]*(import[ \t]+)?([A-Za-z_.][A-Za-z0-9_]*[ \t]+)?"[^"]*"[ \t]*(\/\/.*)?$/) return
  sub(/^[ \t]*(import[ \t]+)?/, "", s); split(s, p, "\""); alias = p[1]; path = p[2]; gsub(/[ \t]/, "", alias)
  if (alias == "") { n = split(path, p, "/"); alias = p[n] }
  if (index(path "$", "/" ENVIRON["PC_DIR"] "$")) pcq[file] = pcq[file] " " alias
  if (path ~ /\/internal\/portcheck$/) poq[file] = poq[file] " " alias
  isimp[file, alias] = 1
}
{
  i = index($0, ":"); file = substr($0, 1, i - 1); rest = substr($0, i + 1)
  i = index(rest, ":"); rest = substr(rest, i + 1)
  i = index(rest, "] "); fn = substr(rest, 2, i - 2); text = substr(rest, i + 2)
  if (fn == "") { imported(text); u = file SUBSEP 0 }
  else {
    if (text ~ /^func /) { cnt[file]++ }
    u = file SUBSEP cnt[file]
  }
  if (!(u in body)) { order[++nu] = u; ufile[u] = file; uname[u] = fn; body[u] = "" }
  text = clean(text)
  if (fn != "" && text ~ /^func /) {
    sub(/^func[ \t]*(\([^)]*\)[ \t]*)?[A-Za-z0-9_]+/, "func ", text)
  }
  body[u] = body[u] text "\n"
}
function word(s, w) { return s ~ ("(^|[^A-Za-z0-9_])" w "([^A-Za-z0-9_]|$)") }
function calls(s, w) { return s ~ ("(^|[^A-Za-z0-9_])" w "(\\[[^]]*\\])?[ \t]*\\(") }
function where(u) { return ufile[u] (uname[u] == "" ? "" : " in " uname[u]) }
function report(msg) { if (!seen[msg]++) print msg }
# The position of the first match of re in s at or after from, or 0; RLENGTH is its length.
function at(s, re, from) { if (!match(substr(s, from), re)) return 0; return from + RSTART - 1 }
# Splits the list that opens after position p of s into its top level items; returns their number.
function items(s, p, out,   i, c, d, n, cur) {
  split("", out); d = 0; n = 0; cur = ""
  for (i = p + 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (index("([{", c)) d++
    else if (index(")]}", c)) { if (d == 0) break; d-- }
    if (c == "," && d == 0) { out[++n] = cur; cur = "" } else cur = cur c
  }
  if (cur ~ /[^ \t\n]/) out[++n] = cur
  for (i = 1; i <= n; i++) { gsub(/^[ \t\n]+|[ \t\n]+$/, "", out[i]) }
  return n
}
# The pagecheck names that send a request: those holding a sending call, and those calling one that does.
function senders(   i, u, again, v) {
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] ~ ENVIRON["PC_RE"] && uname[u] != "" && body[u] ~ /\.(Do|Get|Head|Post|RoundTrip|Dial|DialContext|DialTimeout)[ \t]*\(/) { sends[u] = 1; sname[uname[u]] = 1 }
  }
  do {
    again = 0
    for (i = 1; i <= nu; i++) {
      u = order[i]
      if (sends[u] || ufile[u] !~ ENVIRON["PC_RE"] || uname[u] == "") continue
      for (v in sname) if (calls(body[u], v)) { sends[u] = 1; sname[uname[u]] = 1; again = 1; break }
    }
  } while (again)
}
'

# judge <program>: run one case over the units, printing one finding per line.
judge() { awk "${AWK_LIB}$1" <<<"${CODE}"; }

# report <case>: each line of standard input is one violation of the case.
report() {
  local line
  while IFS= read -r line; do
    [ -z "${line}" ] || arch_fail "$1" "${line}"
  done
}

# probe-outside-the-controller, honoring loopback-only-probes-may-be-asked-by-the-forward-checker: the forward checker
# may name Status and Note; its Reach calls stay plain references here.
# shellcheck disable=SC2016
report probe-outside-the-controller < <(judge '
function qualified(u, q, name,   pre) {
  if (q == ".") pre = "(^|[^.A-Za-z0-9_])([A-Z][A-Za-z0-9_]*(\\{[^{}]*\\})?\\)?\\.)?"
  else pre = "(^|[^.A-Za-z0-9_])" q "\\.([A-Za-z0-9_]+(\\{[^{}]*\\})?\\)?\\.)?"
  return body[u] ~ (pre name "([^A-Za-z0-9_:]|$)")
}
function through(u, list, name,   n, q, i) {
  n = split(list, q, " ")
  for (i = 1; i <= n; i++) if (qualified(u, q[i], name)) return 1
  return 0
}
function allowed(u, name) { return ufile[u] ~ ENVIRON["FWD_RE"] && index(" " ENVIRON["LOOPBACK_ONLY"] " ", " " name " ") }
function methods(u,   s, p, from, m, head, q) {
  s = body[u]; from = 1
  while ((p = at(s, "\\.(Reach|Status|Note|InspectPublic)[ \t]*\\([ \t\n]*[^) \t\n]", from))) {
    from = p + RLENGTH - 1
    m = substr(s, p + 1); sub(/[ \t]*\(.*/, "", m)
    head = substr(s, 1, p - 1); q = ""
    if (match(head, /(^|[^.A-Za-z0-9_)}\]])[A-Za-z_][A-Za-z0-9_]*$/)) { q = substr(head, RSTART); sub(/^[^A-Za-z_]/, "", q) }
    if (q != "" && isimp[ufile[u], q]) continue
    if (!allowed(u, m)) report(where(u) " calls " m)
  }
}
END {
  senders()
  n = split(ENVIRON["PROBES"], names, " ")
  for (v in sname) if (v ~ /^[A-Z]/ && !index(" " ENVIRON["PROBES"] " ", " " v " ")) names[++n] = v
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] ~ ENVIRON["CTL_RE"] || ufile[u] ~ ENVIRON["PC_RE"]) continue
    for (k = 1; k <= n; k++) {
      nm = names[k]
      if (allowed(u, nm)) continue
      if (through(u, pcq[ufile[u]], nm) || (nm == "InspectPublic" && through(u, poq[ufile[u]], nm))) report(where(u) " refers to " nm)
    }
    methods(u)
  }
}')

# loopback-probe-skips-the-loopback-test
# shellcheck disable=SC2016
report loopback-probe-skips-the-loopback-test < <(judge '
END {
  senders()
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] !~ ENVIRON["PC_RE"] || uname[u] != "Status") continue
    found = 1
    if (sends[u] && !calls(body[u], ENVIRON["LOOPBACK_TEST"])) report(where(u) " sends without calling " ENVIRON["LOOPBACK_TEST"])
  }
  if (!found) report("the pagecheck package has no Status function")
}')

# probe-without-asking
# shellcheck disable=SC2016
report probe-without-asking < <(judge '
# Regular expressions for a probe function of the file, named as a value or called.
function forms(f, out,   n, q, i, k) {
  k = 0; n = split(pcq[f], q, " ")
  for (i = 1; i <= n; i++) {
    if (q[i] == ".") out[++k] = "([A-Z][A-Za-z0-9_]*\\{[^{}]*\\}\\)?\\.)?(Reach|Status|Note)"
    else out[++k] = q[i] "\\.([A-Za-z0-9_]+(\\{[^{}]*\\})?\\)?\\.)?(Reach|Status|Note)"
  }
  out[++k] = "([A-Za-z_][A-Za-z0-9_]*(\\{[^{}]*\\})?\\.)+InspectPublic"
  return k
}
function lastword(s) { if (!match(s, /[A-Za-z_][A-Za-z0-9_]*$/)) return ""; return substr(s, RSTART) }
function parameter(callee, idx,   i, u, p, n, m, list, part) {
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] !~ ENVIRON["CTL_RE"] || uname[u] != callee) continue
    p = index(body[u], "("); n = items(body[u], p, list)
    if (idx <= n) { split(list[idx], part, /[ \t\n]+/); held[part[1]] = 1 }
  }
}
function stored(head,   h, i, c, d, idx) {
  h = head; sub(/[ \t\n]+$/, "", h)
  if (match(h, /var[ \t]+[A-Za-z_][A-Za-z0-9_]*[^=\n]*=$/)) { h = substr(h, RSTART); sub(/^var[ \t]+/, "", h); sub(/[^A-Za-z0-9_].*/, "", h); held[h] = 1; return }
  if (h ~ /(:=|=|:)$/) { sub(/[ \t]*(:=|=|:)$/, "", h); held[lastword(h)] = 1; return }
  if (h !~ /[(,]$/) return
  d = 0; idx = 1
  for (i = length(h); i > 0; i--) {
    c = substr(h, i, 1)
    if (index(")]}", c)) d++
    else if (index("([{", c)) { if (d == 0) break; d-- }
    else if (c == "," && d == 0) idx++
  }
  if (i > 0 && c == "(") parameter(lastword(substr(h, 1, i - 1)), idx)
}
function holds(u,   n, re, k, from, p, s, after) {
  s = body[u]; n = forms(ufile[u], re)
  for (k = 1; k <= n; k++) {
    from = 1
    while ((p = at(s, re[k], from))) {
      from = p + RLENGTH; after = substr(s, from)
      if (after !~ /^([A-Za-z0-9_]|[ \t]*\()/) stored(substr(s, 1, p - 1))
    }
  }
}
function earliest(u, re,   p) { p = at(body[u], re, 1); if (p && (!first || p < first)) first = p }
function judged(u,   n, re, k, h) {
  first = 0; n = forms(ufile[u], re)
  for (k = 1; k < n; k++) earliest(u, "(^|[^.A-Za-z0-9_])" re[k] "[ \t]*\\(")
  earliest(u, "\\.InspectPublic[ \t]*\\(")
  for (h in held) if (h != "") earliest(u, "(^|[^A-Za-z0-9_])" h "[ \t]*\\(")
  if (!first) return
  p = at(body[u], "(^|[^A-Za-z0-9_])probes[ \t]*\\(", 1)
  if (!p || p > first) report(where(u) " probes without asking probes first")
}
END {
  for (i = 1; i <= nu; i++) if (ufile[order[i]] ~ ENVIRON["CTL_RE"]) holds(order[i])
  for (i = 1; i <= nu; i++) if (ufile[order[i]] ~ ENVIRON["CTL_RE"] && uname[order[i]] != "") judged(order[i])
}')

# cluster-routes-are-checked-by-default: the mark in probes belongs here; a missing probes function belongs to
# probes-skips-the-ownership-check.
# shellcheck disable=SC2016
report cluster-routes-are-checked-by-default < <(judge '
function asks(s,   b, v, rest) {
  b = ENVIRON["BUILDER"]
  if (s ~ ("(^|[^A-Za-z0-9_])probes[ \t]*\\([ \t\n]*" b "[ \t]*\\(")) return 1
  rest = s
  while (match(rest, "[A-Za-z_][A-Za-z0-9_]*[ \t]*:?=[ \t]*" b "[ \t]*\\(")) {
    v = substr(rest, RSTART, RLENGTH); rest = substr(rest, RSTART + RLENGTH); sub(/[ \t:=].*/, "", v)
    if (s ~ ("(^|[^A-Za-z0-9_])probes[ \t]*\\([ \t\n]*" v "[ \t\n]*\\)")) return 1
  }
  return 0
}
END {
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] !~ ENVIRON["CTL_RE"]) continue
    if (uname[u] == ENVIRON["LOOK"]) { look = 1; if (!asks(body[u])) report(where(u) " does not ask probes about a " ENVIRON["BUILDER"] " link") }
    if (uname[u] == ENVIRON["BUILDER"]) { built = 1; if (!word(body[u], ENVIRON["MARK"])) report(where(u) " does not mark the link " ENVIRON["MARK"]) }
    if (uname[u] == "probes" && !word(body[u], ENVIRON["MARK"])) report(where(u) " does not allow " ENVIRON["MARK"])
  }
  if (!look) report("the controller has no " ENVIRON["LOOK"] " function")
  if (!built) report("the controller has no " ENVIRON["BUILDER"] " function")
}')

# route-check-outside-discovery, honoring declaring-package-may-name-the-mark: the route source package is skipped for
# the mark.
# shellcheck disable=SC2016
report route-check-outside-discovery < <(judge '
function owner(u) { return ufile[u] ~ ENVIRON["CTL_RE"] && (uname[u] == ENVIRON["BUILDER"] || uname[u] == "probes") }
function routeParam(   i, u, n, list, k, part) {
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] !~ ENVIRON["CTL_RE"] || uname[u] != ENVIRON["LOOK"]) continue
    n = items(body[u], index(body[u], "("), list)
    for (k = 1; k <= n; k++) if (list[k] ~ /[ \t.*]Route$/) { split(list[k], part, /[ \t\n]+/); pname = part[1]; pidx = k }
  }
}
function built(u,   s, from, p, list) {
  s = body[u]; from = 1
  while ((p = at(s, "(^|[^A-Za-z0-9_])" ENVIRON["BUILDER"] "[ \t]*\\(", from))) {
    from = p + RLENGTH
    if (uname[u] != ENVIRON["LOOK"]) { report(where(u) " calls " ENVIRON["BUILDER"] " outside " ENVIRON["LOOK"]); continue }
    if (items(s, from - 1, list) < 2 || pname == "" || list[2] != pname ".URL") report(where(u) " builds a link from an address that is not the route URL")
  }
}
# Whether the expression a is an element of a discovery result in the body s.
function element(s, a,   call, rest, r) {
  call = "(^|[^A-Za-z0-9_])" ENVIRON["DISCOVERY"] "[ \t]*\\("
  if (a ~ ("(^|[^A-Za-z0-9_])" ENVIRON["DISCOVERY"] "\\(.*\\)\\[[^]]+\\]$")) return 1
  if (a ~ /^[A-Za-z_][A-Za-z0-9_]*$/ && s ~ ("for[ \t]+[A-Za-z0-9_]+[ \t]*,[ \t]*" a "[ \t]*:?=[ \t]*range[ \t][^\n{]*" call)) return 1
  rest = s
  while (match(rest, "[A-Za-z_][A-Za-z0-9_]*([ \t]*,[ \t]*[A-Za-z_][A-Za-z0-9_]*)?[ \t]*:?=[^\n;{]*[.( \t=]" ENVIRON["DISCOVERY"] "[ \t]*\\(")) {
    r = substr(rest, RSTART, RLENGTH); rest = substr(rest, RSTART + RLENGTH); sub(/[^A-Za-z0-9_].*/, "", r)
    if (from_result(s, a, r)) return 1
  }
  return 0
}
function from_result(s, a, r,   idx) {
  idx = r "[ \t]*\\[[^]]+\\]"
  if (a ~ ("^" idx "$")) return 1
  if (a !~ /^[A-Za-z_][A-Za-z0-9_]*$/) return 0
  if (s ~ ("for[ \t]+[A-Za-z0-9_]+[ \t]*,[ \t]*" a "[ \t]*:?=[ \t]*range[ \t]+" r "[ \t]*\\{")) return 1
  return s ~ ("(^|[^A-Za-z0-9_])" a "[ \t]*:?=[ \t]*" idx "[ \t]*(\n|;)")
}
function looked(u,   s, from, p, list, n) {
  s = body[u]; from = 1
  while ((p = at(s, "(^|[^A-Za-z0-9_])" ENVIRON["LOOK"] "[ \t]*\\(", from))) {
    from = p + RLENGTH
    n = items(s, from - 1, list)
    if (!pidx || n < pidx || !element(s, list[pidx])) report(where(u) " looks at a route that discovery did not return here")
  }
}
END {
  routeParam()
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] !~ ENVIRON["SRC_RE"] && !owner(u) && word(body[u], ENVIRON["MARK"])) report(where(u) " names " ENVIRON["MARK"])
    built(u)
    looked(u)
  }
}')

# probes-skips-the-ownership-check
# shellcheck disable=SC2016
report probes-skips-the-ownership-check < <(judge '
END {
  n = split(ENVIRON["EVIDENCE"], e, " ")
  for (i = 1; i <= nu; i++) {
    u = order[i]
    if (ufile[u] !~ ENVIRON["CTL_RE"] || uname[u] != "probes") continue
    found = 1
    for (k = 1; k <= n; k++) if (!word(body[u], e[k])) report(where(u) " does not use " e[k])
  }
  if (!found) report("the controller has no probes function")
}')

arch_done
