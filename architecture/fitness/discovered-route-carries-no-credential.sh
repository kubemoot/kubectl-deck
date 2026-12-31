#!/usr/bin/env bash
# Rule: discovered-route-carries-no-credential
# ADL: NEVER [discovered-route-carries-no-credential] a route deck discovered or a link built from an annotation carries the entry's login, or a route counts as a way in when the cluster did not vouch for it: the link made for a route or from an annotation has no login, and a route of another namespace without a grant or one no Gateway accepted is rejected
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-code reader; one awk pass splits it into functions, comments dropped and strings masked, and judges them
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init discovered-route-carries-no-credential "${1:-}"

# Splits the evidence into functions (body with masked strings, rbody as written) and the constants of each folder.
PARSER="$(
  cat <<'AWK'
# line "./path:n:text" -> cleaned code (strings masked) and raw (comments dropped)
function scan(s,    i, c, two, n) {
  code = ""; raw = ""; n = length(s)
  for (i = 1; i <= n; i++) {
    c = substr(s, i, 1); two = substr(s, i, 2)
    if (inblock || inraw) { i = inside(s, i); continue }
    if (two == "//") break
    if (two == "/*") { inblock = 1; i++; continue }
    if (c == "\"" || c == "'") { i = quoted(s, i, c); continue }
    if (c == "`") inraw = 1
    code = code c; raw = raw c
  }
}
# one character of a block comment or a raw string; returns the last position used
function inside(s, i,    c) {
  c = substr(s, i, 1)
  if (inraw) { raw = raw c; if (c == "`") { inraw = 0; code = code c }; return i }
  if (substr(s, i, 2) != "*/") return i
  inblock = 0
  return i + 1
}
# a quoted literal starting at i: an empty one stays empty, any other is masked as S
function quoted(s, i, q,    j, c) {
  for (j = i + 1; j <= length(s); j++) {
    c = substr(s, j, 1)
    if (c == "\\") j++
    else if (c == q) break
  }
  code = code q (j > i + 1 ? "S" : "") q
  raw = raw substr(s, i, j - i + 1)
  return j
}
function dirof(p) { sub(/^\.\//, "", p); if (!sub(/\/[^\/]*$/, "", p)) p = "."; return p }
function trim(s) { gsub(/^[ \t\n]+|[ \t\n]+$/, "", s); return s }
function sep(s) { return (s ~ /([,&|(.=]|[^+]\+)[ \t]*$/) ? " " : "\n" }
# the name, receiver type and receiver (or first parameter) variable of a func line; returns what follows the name
function declare(s,    r, parts, k) {
  cur = ++nf; rest = s; sub(/^func[ \t]*/, "", rest)
  if (match(rest, /^\([^)]*\)[ \t]*/)) {
    r = substr(rest, 2, index(rest, ")") - 2); rest = substr(rest, RLENGTH + 1)
    k = split(r, parts, /[ \t]+/)
    if (k > 1) fvar[cur] = parts[1]
    r = parts[k]; sub(/^\*/, "", r); sub(/\[.*/, "", r); frecv[cur] = r
  }
  match(rest, /^[A-Za-z0-9_]+/)
  fname[cur] = substr(rest, 1, RLENGTH); rest = substr(rest, RLENGTH + 1)
  if (fvar[cur] == "" && match(rest, /^\([A-Za-z0-9_]+/)) fvar[cur] = substr(rest, 2, RLENGTH - 1)
  return rest
}
function braces(s,    t) { t = s; return gsub(/\{/, "", t) - gsub(/\}/, "", s) }
function add(c, r) { body[cur] = body[cur] c sep(c); rbody[cur] = rbody[cur] r "\n" }
function constant(d, c, r,    name) {
  if (c ~ /^const[ \t]*\(/) { inconst = 1; return }
  if (inconst && c ~ /^\)/) { inconst = 0; return }
  if (!inconst && c !~ /^const[ \t]/) return
  sub(/^[ \t]*(const[ \t]+)?/, "", r)
  if (match(r, /^[A-Za-z0-9_]+([ \t]+[A-Za-z0-9_.]+)?[ \t]*=[ \t]*"[^"]*"/)) {
    r = substr(r, 1, RLENGTH); name = r; sub(/[^A-Za-z0-9_].*/, "", name)
    sub(/^[^"]*"/, "", r); sub(/"$/, "", r)
    consts[d, r] = consts[d, r] name " "
  }
}
{
  i = index($0, ":"); path = substr($0, 1, i - 1); text = substr($0, i + 1); text = substr(text, index(text, ":") + 1)
  if (path != last) { last = path; cur = 0; inblock = 0; inraw = 0; inconst = 0 }
  scan(text); d = dirof(path)
  if (!cur && code ~ /^func[ \t(]/) {
    after = declare(code); fdir[cur] = d
    add(after, after)
    if (code ~ /\}[ \t]*$/ && braces(code) == 0) cur = 0
    next
  }
  if (!cur) { constant(d, code, raw); next }
  add(code, raw)
  if (code ~ /^\}[ \t]*$/) cur = 0
}
# the function of that name in the folder, with that receiver type when one is given; 0 when there is none
function lookup(d, name, recv,    i) {
  for (i = 1; i <= nf; i++) if (fdir[i] == d && fname[i] == name && (recv == "" || frecv[i] == recv)) return i
  return 0
}
# where the first call of name starts in s, or 0
function callpos(s, name) { return match(" " s, "[^A-Za-z0-9_]" name "\\(") ? RSTART : 0 }
# the position of the bracket closing the one opened at i
function closing(s, i,    d, c) {
  for (; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (index("([{", c)) d++
    else if (index(")]}", c) && --d == 0) return i
  }
  return length(s)
}
# the parts of s split at sep, ignoring what is inside brackets
function topsplit(s, sp, out,    i, c, d, n, part) {
  split("", out)
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (index("([{", c)) d++
    else if (index(")]}", c)) d--
    if (d == 0 && substr(s, i, length(sp)) == sp) { out[++n] = trim(part); part = ""; i += length(sp) - 1 }
    else part = part c
  }
  out[++n] = trim(part)
  return n
}
# every if statement of s: where it starts (IFAT), its header (IFHEAD), condition (IFCOND) and block (IFBLOCK)
function ifs(s,    n, from, at) {
  from = 1
  while (match(substr(" " s, from), /[^A-Za-z0-9_.]if[ \t(!]/)) {
    at = from + RSTART - 1
    n = oneif(s, at, n)
    from = at + 2
  }
  return n
}
function oneif(s, at, n,    i, c, d, parts, k, end) {
  for (i = at + 2; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (index("([", c)) d++
    else if (index(")]", c)) d--
    else if (c == "{" && d == 0) break
  }
  if (i > length(s)) return n
  end = closing(s, i); n++
  IFAT[n] = at; IFHEAD[n] = substr(s, at + 2, i - at - 2); IFBLOCK[n] = substr(s, i + 1, end - i - 1)
  k = topsplit(IFHEAD[n], ";", parts); IFCOND[n] = parts[k]
  return n
}
AWK
)"

# The cases, in the order of the rule:
# [link-keeps-the-login]
# [cross-namespace-counted-without-grant]
# [unaccepted-route-counted]
# [annotated-route-not-judged]
# [rejected-route-hides-a-catalog-entry]
# [stale-or-foreign-parent-counted]
# [annotated-link-keeps-the-login]
# [fields-may-be-cleared-in-any-assignment]
JUDGE_CASES="$(
  cat <<'AWK'
function report(c, m) { printf "%s\t%s\n", c, m }
# one assignment statement: record what each selector of the left side is set to
function assign(s,    i, l, r, L, R, n, k) {
  if (!match(s, /[^=!<>:+*\/%&|^-]=([^=]|$)/)) return
  l = substr(s, 1, RSTART); r = substr(s, RSTART + 2)
  n = topsplit(l, ",", L)
  if (topsplit(r, ",", R) != n) { for (i = 1; i <= n; i++) R[i] = "?" }
  for (i = 1; i <= n; i++) if (L[i] ~ /^\*?[A-Za-z0-9_]+\.[A-Za-z0-9_]+$/) {
    k = L[i]; sub(/^\*/, "", k)
    values[k] = values[k] (R[i] == "" ? "?" : R[i]) "\n"
  }
}
function assignments(s,    st, n, i) {
  split("", values)
  n = split(s, st, /[\n;{}]/)
  for (i = 1; i <= n; i++) assign(trim(st[i]))
}
function only(key, want,    v, n, i) {
  if (!(key in values)) return 0
  n = split(values[key], v, "\n")
  for (i = 1; i < n; i++) if (v[i] != want && !(want == "\"\"" && v[i] == "``")) return 0
  return 1
}
# the login fields of variable var that are not set to the empty value
function uncleared(var,    f, n, i, out) {
  n = split(FIELDS, f, " ")
  for (i = 1; i <= n; i++) if (!only(var "." f[i], f[i] == "Credential" ? "nil" : "\"\"")) out = out " " f[i]
  return out
}
# link-keeps-the-login, fields-may-be-cleared-in-any-assignment (assignments are gathered over the whole body)
function linkfn(    c, f, k, var, marked, left) {
  c = "link-keeps-the-login"; f = lookup(OPENER, LINKFN, "")
  if (!f) { report(c, OPENER ": the route link function " LINKFN " is missing"); return }
  assignments(body[f])
  for (k in values) if (k ~ ("\\." MARK "$") && only(k, "true")) {
    var = substr(k, 1, index(k, ".") - 1); marked = 1
    left = uncleared(var)
    if (left != "") report(c, OPENER " " LINKFN ": the link keeps" left)
  }
  if (!marked) report(c, OPENER " " LINKFN ": the link is not marked " MARK " = true")
}
function needcalls(c, d, f, fn, names,    n, i, a) {
  n = split(names, a, " ")
  for (i = 1; i <= n; i++) if (!callpos(body[f], a[i])) report(c, d " " fn " does not call " a[i])
}
function need(c, d, name, recv,    f) {
  f = lookup(d, name, recv)
  if (!f) report(c, d ": " name " is missing")
  return f
}
# cross-namespace-counted-without-grant
function lister(    c, f) {
  c = "cross-namespace-counted-without-grant"
  f = need(c, FINDER, LISTER, LRECV); if (f) needcalls(c, FINDER, f, LISTER, JUDGEGRANT)
  f = need(c, FINDER, JUDGEGRANT, ""); if (f) needcalls(c, FINDER, f, JUDGEGRANT, MATCHER " " REJECT)
}
function negated(cond,    p, n, i) {
  n = topsplit(cond, "||", p)
  for (i = 1; i <= n; i++)
    if (p[i] ~ ("^!([A-Za-z0-9_]+\\.)*" ACCEPT "\\(") && closing(p[i], index(p[i], "(")) == length(p[i])) return 1
  return 0
}
function direct(s,    i, c, d, out) {
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "{") d++
    else if (c == "}") d--
    else if (!d) out = out c
  }
  return out
}
# whether the body of f in folder d names the string, itself or by a constant of the package
function names(d, f, str,    a, n, i) {
  if (index(rbody[f], "\"" str "\"")) return 1
  n = split(consts[d, str], a, " ")
  for (i = 1; i <= n; i++) if ((" " body[f] " ") ~ ("[^A-Za-z0-9_.]" a[i] "[^A-Za-z0-9_]")) return 1
  return 0
}
# unaccepted-route-counted
function builder(    c, f, n, i, ok, a) {
  c = "unaccepted-route-counted"
  f = need(c, FINDER, BUILDER, "")
  if (f) {
    n = ifs(body[f])
    for (i = 1; i <= n; i++) if (negated(IFCOND[i]) && callpos(direct(IFBLOCK[i]), REJECT)) ok = 1
    if (!ok) report(c, FINDER " " BUILDER " does not call " REJECT " in an if on !" ACCEPT)
  }
  f = need(c, TRUST, ACCEPT, "")
  if (!f) return
  n = split(CONDS, a, " ")
  for (i = 1; i <= n; i++) if (!names(TRUST, f, a[i])) report(c, TRUST " " ACCEPT " does not read " a[i])
}
# annotated-route-not-judged
function judged(    c, i, p, j) {
  c = "annotated-route-not-judged"
  for (i = 1; i <= nf; i++)
    if (fdir[i] == TRUST && fname[i] != PUBLISH && callpos(body[i], RECORD)) report(c, TRUST " " fname[i] " calls " RECORD)
  p = need(c, TRUST, PUBLISH, ""); j = need(c, TRUST, JUDGE, "")
  if (p) needcalls(c, TRUST, p, PUBLISH, JUDGE)
  if (j) needcalls(c, TRUST, j, JUDGE, ACCEPT " " MATCHER)
}
# rejected-route-hides-a-catalog-entry: not judged for a publisher that calls no judge
function hides(    c, f, n, i, rec, st, k) {
  c = "rejected-route-hides-a-catalog-entry"; f = lookup(TRUST, PUBLISH, "")
  if (!f || !callpos(body[f], JUDGE)) return
  rec = callpos(body[f], RECORD)
  n = ifs(body[f])
  for (i = 1; i <= n; i++) {
    if (!callpos(IFHEAD[i], JUDGE) || IFAT[i] >= rec) continue
    k = topsplit(trim(IFBLOCK[i]), "\n", st)
    if (st[k] ~ /(^|;[ \t]*)return([^A-Za-z0-9_;][^;]*)?$/) return
  }
  report(c, TRUST " " PUBLISH " has no returning if on " JUDGE " before the call of " RECORD)
}
# stale-or-foreign-parent-counted
function parents(    c, f, p, r, a) {
  c = "stale-or-foreign-parent-counted"
  split(PFIELDS, a, " ")
  f = need(c, TRUST, ACCEPT, "")
  if (f) needcalls(c, TRUST, f, ACCEPT, PARENT " " CURRENT)
  p = need(c, TRUST, PARENT, ""); r = need(c, TRUST, CURRENT, "")
  if (p && !names(TRUST, p, a[1])) report(c, TRUST " " PARENT " does not name " a[1])
  if (r && !names(TRUST, r, a[2])) report(c, TRUST " " CURRENT " does not name " a[2])
}
# annotated-link-keeps-the-login
function annotated(    c, f, left) {
  c = "annotated-link-keeps-the-login"
  f = need(c, TRUST, LINKENTRY, ""); if (f) needcalls(c, TRUST, f, LINKENTRY, ASIDE)
  f = need(c, ENTRY, ASIDE, ""); if (!f) return
  assignments(body[f])
  left = uncleared(fvar[f])
  if (left != "") report(c, ENTRY " " ASIDE ": the entry keeps" left)
}
END { linkfn(); lister(); builder(); judged(); hides(); parents(); annotated() }
AWK
)"

# A tree with no Go source leaves the evidence empty, and every name a case asks for is then missing.
code="$(arch_read_go_code)" || code=""
if ! findings="$(awk -v OPENER="$(arch_define route-opener-package)" -v LINKFN="$(arch_define route-link-function)" -v FIELDS="$(arch_define route-login-fields)" -v MARK="$(arch_define route-link-mark)" -v ENTRY="$(arch_define link-entry-package)" -v LINKENTRY="$(arch_define annotation-link-builder)" -v ASIDE="$(arch_define link-login-remover)" -v FINDER="$(arch_define route-finder-package)" -v LISTER="$(arch_define route-lister)" -v LRECV="$(arch_define route-lister-receiver)" -v JUDGEGRANT="$(arch_define grant-judge)" -v MATCHER="$(arch_define grant-matcher)" -v REJECT="$(arch_define route-rejecter)" -v BUILDER="$(arch_define httproute-builder)" -v TRUST="$(arch_define route-trust-package)" -v ACCEPT="$(arch_define acceptance-check)" -v JUDGE="$(arch_define route-judge)" -v PUBLISH="$(arch_define route-publisher)" -v RECORD="$(arch_define backend-recorder)" -v PARENT="$(arch_define parent-matcher)" -v CURRENT="$(arch_define condition-reader)" -v PFIELDS="$(arch_define parent-fields)" -v CONDS="$(arch_define acceptance-conditions)" \
  "${PARSER}
${JUDGE_CASES}" <<<"${code}")"; then
  arch_fail "the awk engine failed"
fi
while IFS=$'\t' read -r case_id message; do
  [ -z "${case_id}" ] || arch_fail "${case_id}" "${message}"
done <<<"${findings}"
arch_done
