#!/usr/bin/env bash
# Rule: discovered-route-carries-no-credential
# ADL: NEVER [discovered-route-carries-no-credential] a route deck discovered carries the entry's login, or counts as a way in when the cluster did not vouch for it: the link made for a route has no login, and a route of another namespace without a grant or one no Gateway accepted is rejected
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-functions reader, judged with one awk program per package
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init discovered-route-carries-no-credential "${1:-}"

# The names the cases use, handed to awk through the environment.
for name in route-link-function route-login-fields route-link-mark route-lister grant-judge grant-matcher \
  route-rejecter httproute-builder acceptance-check route-judge route-publisher backend-recorder parent-matcher \
  condition-reader parent-fields acceptance-conditions; do
  var="N_${name//-/_}"
  export "${var}=$(arch_define "${name}")"
done

# The awk program reads the functions of one package (-v part=opener|finder|trust) and prints "case<TAB>finding".
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
PROGRAM='
function name(n) { return ENVIRON["N_" n] }
function say(c, m) { print c "\t" m }

# clean: the code of a line without comments; a string that is not empty becomes "_", and its text is kept in lits.
function clean(s,    out, i, c, q, body) {
  out = ""; lits = SUBSEP
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "/" && substr(s, i + 1, 1) == "/") break
    if (c != "\"" && c != "`" && c != "\047") { out = out c; continue }
    q = c; body = ""
    for (i++; i <= length(s) && substr(s, i, 1) != q; i++) {
      if (q != "`" && substr(s, i, 1) == "\\") body = body substr(s, i++, 1)
      body = body substr(s, i, 1)
    }
    lits = lits body SUBSEP
    out = out (body == "" ? "\"\"" : "\"_\"")
  }
  sub(/[ \t]+$/, "", out); sub(/^[ \t]+/, "", out)
  return out
}
function count(s, re) { return gsub(re, "&", s) }
function calls(s, f) { return s ~ ("(^|[^A-Za-z0-9_])" f "\\(") }

# split_top: the parts of s around sep, where sep is outside every bracket.
function split_top(s, sep, parts,    i, c, d, n, cur) {
  split("", parts); n = 0; d = 0; cur = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (index("([{", c)) d++
    if (index(")]}", c)) d--
    if (d == 0 && substr(s, i, length(sep)) == sep) { parts[++n] = cur; cur = ""; i += length(sep) - 1; continue }
    cur = cur c
  }
  parts[++n] = cur
  for (i = 1; i <= n; i++) gsub(/^[ \t]+|[ \t]+$/, "", parts[i])
  return n
}
function assignment(s) { return match(s, /[^=!<>+*\/|&^%-]=([^=]|$)/) }

# ---- package level: constants, and which functions exist and what they hold ----
function constant(s,    p, lhs) {
  if (s ~ /^const \($/) { inconst = 1; return }
  if (s == ")") inconst = 0
  if (!inconst && s !~ /^const /) return
  if (!assignment(s)) return
  lhs = substr(s, 1, RSTART); sub(/^const /, "", lhs); sub(/[ \t].*/, "", lhs)
  split(substr(lits, 2), p, SUBSEP)
  constof[p[1]] = constof[p[1]] " " lhs
}
function names(f, word,    n, i, c) {
  if (index(said[f], SUBSEP word SUBSEP)) return 1
  n = split(constof[word], c, " ")
  for (i = 1; i <= n; i++) if (body[f] ~ ("(^|[^A-Za-z0-9_.])" c[i] "([^A-Za-z0-9_]|$)")) return 1
  return 0
}

# ---- the link: what is assigned to each field of each variable ----
function setfield(target, value,    v, f, want) {
  if (target !~ /^[A-Za-z_][A-Za-z0-9_]*\.[A-Za-z0-9_]+$/) return
  v = target; sub(/\..*/, "", v); f = target; sub(/.*\./, "", f)
  if (!(f in field)) return
  want = field[f]
  if (value == want) good[v, f] = 1
  else bad[v, f] = value
  if (f == name("route_link_mark") && value == "true") linkvar[v] = 1
}
function literal(s,    v, inner, n, i, p, k) {
  if (!match(s, /^(var )?[A-Za-z_][A-Za-z0-9_]* :?= &?[A-Za-z0-9_.]+\{/)) return 0
  inner = substr(s, RSTART + RLENGTH); sub(/\}$/, "", inner)
  v = s; sub(/^var /, "", v); sub(/ .*/, "", v)
  n = split_top(inner, ",", p)
  for (i = 1; i <= n; i++) {
    k = p[i]; sub(/:.*/, "", k); sub(/^[^:]*:[ \t]*/, "", p[i])
    setfield(v "." k, p[i])
  }
  return 1
}
function assigns(s,    l, r, n, m, i, lp, rp) {
  if (literal(s) || !assignment(s)) return
  l = substr(s, 1, RSTART); r = substr(s, RSTART + 2)
  sub(/[ \t:]+$/, "", l)
  n = split_top(l, ",", lp); m = split_top(r, ",", rp)
  for (i = 1; i <= n; i++) setfield(lp[i], n == m ? rp[i] : "?")
}

# ---- if blocks: their header, their direct statements and where they end ----
function negated(op, f,    i, d, c) {
  if (op !~ ("^!([A-Za-z0-9_]+\\.)*" f "\\(")) return 0
  for (i = index(op, "("); i <= length(op); i++) {
    c = substr(op, i, 1)
    if (c == "(") d++
    if (c == ")" && --d == 0) return i == length(op)
  }
  return 0
}
function open_if(s, inside,    hdr, n, i, p) {
  hdr = s; sub(/^(\} else )?if /, "", hdr); sub(/[ \t]*\{$/, "", hdr)
  top++; level[top] = inside; last[top] = ""; rejects[top] = 0
  judged[top] = calls(hdr, name("route_judge"))
  n = split_top(hdr, ";", p)
  n = split_top(p[n], "||", p)
  refused[top] = 0
  for (i = 1; i <= n; i++) if (negated(p[i], name("acceptance_check"))) refused[top] = 1
}
function close_if() {
  if (refused[top] && rejects[top]) guarded[fn] = 1
  if (judged[top] && last[top] ~ /^return([^A-Za-z0-9_]|$)/) {
    returned = 1
    if (fn == name("route_publisher")) judging = 1
  }
  top--
}
function statement(s, before, after) {
  if (top && before == level[top]) {
    if (s ~ /^\}/) close_if()
    else {
      last[top] = s
      if (s !~ /^(if|for|switch|select|go|defer) / && calls(s, name("route_rejecter"))) rejects[top] = 1
    }
  }
  if (s ~ /^(\} else )?if .*\{$/) open_if(s, after)
  if (part == "trust" && fn == name("route_publisher") && calls(s, name("backend_recorder"))) {
    if (!returned) early = 1
  }
}

function unfinished(s) {
  if (s ~ /(,|=|\(|\|\||&&|\.|\+)$/) return !(s ~ /^(const|var|import) \($/)
  return s ~ /^(var )?[A-Za-z_][A-Za-z0-9_]* :?= &?[A-Za-z0-9_.]+\{/ && count(s, "[{]") > count(s, "[}]")
}
function flush(    before) {
  if (held == "") return
  before = depth
  depth += count(held, "[{]") - count(held, "[}]")
  if (part == "opener" && fn == name("route_link_function")) assigns(held)
  statement(held, before, depth)
  held = ""
}

BEGIN {
  n = split(name("route_login_fields"), lf, " ")
  for (i = 1; i <= n; i++) field[lf[i]] = (lf[i] == "Credential") ? "nil" : "\"\""
  field[name("route_link_mark")] = "true"
}
{
  file = $0; sub(/:.*/, "", file)
  text = $0; sub(/^[^:]*:[0-9]+:/, "", text)
  match(text, /^\[[^]]*\] ?/)
  f = substr(text, 2, index(text, "]") - 2); text = substr(text, RLENGTH + 1)
  if (f != fn || file != last_file) { flush(); depth = 0; top = 0; returned = 0; fn = f; last_file = file }
  line = clean(text)
  if (line == "") next
  code = line
  if (code ~ /^func /) { declared[f] = 1; sub(/^func (\([^)]*\) )?[A-Za-z0-9_]+/, "", code) }
  if (f == "") constant(line)
  body[f] = body[f] " " code
  said[f] = said[f] substr(lits, 1)
  if (calls(code, name("backend_recorder")) && f != name("route_publisher")) outside[f] = 1
  if (f == "") next
  if (line ~ /^func / && line ~ /\{$/) { flush(); depth = 1; next }
  held = held == "" ? line : held " " line
  if (!unfinished(held)) flush()
}

function judge_link(    f, v, k, found, c) {
  c = "link-keeps-the-login"; f = name("route_link_function")
  if (!declared[f]) { say(c, "no function " f " in the opener package"); return }
  for (v in linkvar) {
    found = 1
    for (k in field) {
      if ((v, k) in bad) say(c, f " sets " v "." k " to " bad[v, k] ", not " field[k])
      else if (!((v, k) in good)) say(c, f " does not set " v "." k " to " field[k])
    }
  }
  if (!found) say(c, f " does not set " name("route_link_mark") " of the link to true")
}
function need(c, from, to) {
  if (declared[from] && !calls(body[from], to)) say(c, from " does not call " to)
}
function exists(c, f) { if (!declared[f]) say(c, "no function " f) }
function judge_finder(    c, l, j, b) {
  c = "cross-namespace-counted-without-grant"; l = name("route_lister"); j = name("grant_judge")
  exists(c, l); exists(c, j)
  need(c, l, j); need(c, j, name("grant_matcher")); need(c, j, name("route_rejecter"))
  b = name("httproute_builder")
  if (!guarded[b]) say("unaccepted-route-counted", b " does not call " name("route_rejecter") " directly in an if on the negated " name("acceptance_check"))
}
function judge_conditions(    a, n, i, w) {
  a = name("acceptance_check")
  if (!declared[a]) { say("unaccepted-route-counted", "no function " a); return }
  n = split(name("acceptance_conditions"), w, " ")
  for (i = 1; i <= n; i++) if (!names(a, w[i])) say("unaccepted-route-counted", a " does not read the condition " w[i])
}
function judge_parents(    c, a, m, r, w) {
  c = "stale-or-foreign-parent-counted"
  a = name("acceptance_check"); m = name("parent_matcher"); r = name("condition_reader")
  if (!declared[a]) return
  exists(c, m); exists(c, r); need(c, a, m); need(c, a, r)
  split(name("parent_fields"), w, " ")
  if (declared[m] && !names(m, w[1])) say(c, m " does not name " w[1])
  if (declared[r] && !names(r, w[2])) say(c, r " does not name " w[2])
}
function judge_publisher(    c, p, j, f) {
  c = "annotated-route-not-judged"; p = name("route_publisher"); j = name("route_judge")
  for (f in outside) say(c, (f == "" ? "package level code" : f) " calls " name("backend_recorder"))
  exists(c, p); exists(c, j); need(c, p, j)
  need(c, j, name("acceptance_check")); need(c, j, name("grant_matcher"))
  if (declared[p] && calls(body[p], j) && (early || !judging))
    say("rejected-route-hides-a-catalog-entry", p " has no if on " j " that returns before " name("backend_recorder"))
}
END {
  flush()
  if (part == "opener") judge_link()
  if (part == "finder") judge_finder()
  if (part == "trust") { judge_conditions(); judge_parents(); judge_publisher() }
}
'

code="$(arch_read_go_functions)" || code=""

# judge <part> <path name>: run the program on one package and report its findings.
judge() {
  local case_id message
  while IFS=$'\t' read -r case_id message; do
    [ -z "${case_id}" ] || arch_fail "${case_id}" "${message}"
  done < <(arch_in "$(arch_path_re "$2")" <<<"${code}" | awk -v part="$1" "${PROGRAM}")
}

# [discovered-route-carries-no-credential/link-keeps-the-login]
# [discovered-route-carries-no-credential/fields-may-be-cleared-in-any-assignment] honored: every assignment in the body counts
judge opener route-opener-package

# [discovered-route-carries-no-credential/cross-namespace-counted-without-grant]
# [discovered-route-carries-no-credential/unaccepted-route-counted] the builder here, the acceptance check below
judge finder route-finder-package

# [discovered-route-carries-no-credential/unaccepted-route-counted] the conditions the acceptance check reads
# [discovered-route-carries-no-credential/annotated-route-not-judged]
# [discovered-route-carries-no-credential/rejected-route-hides-a-catalog-entry]
# [discovered-route-carries-no-credential/stale-or-foreign-parent-counted]
judge trust route-trust-package

arch_done
