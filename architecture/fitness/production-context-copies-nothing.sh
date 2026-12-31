#!/usr/bin/env bash
# Rule: production-context-copies-nothing
# ADL: NEVER [production-context-copies-nothing] a production context gets a login copied or sent, or forwards started by up without the forward flag: the login chooser asks the production check before anything prepares a login, its production branch ends a header login and prepares none, and up asks its guard before it starts anything
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-code reader; one awk pass splits it into functions, comments dropped and strings masked, and judges them
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init production-context-copies-nothing "${1:-}"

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
# [login-prepared-in-production]
# [header-injected-in-production]
# [up-forwards-without-the-flag]
# [a-login-withheld-may-be-said]
JUDGE_CASES="$(
  cat <<'AWK'
function report(c, m) { printf "%s\t%s\n", c, m }
function check(s) { return s ~ ("^([A-Za-z0-9_]+\\.)*" CHECK "\\(\\)$") }
# whether s calls Prepare on an Auth call, directly or through a variable that holds its result
function prepares(s,    st, n, i, v) {
  if (s ~ /(^|[^A-Za-z0-9_])Auth\([^\n]*\)\.[ \t]*Prepare\(/) return 1
  n = split(s, st, /[\n;{}]/)
  for (i = 1; i <= n; i++) if (match(st[i], /[A-Za-z0-9_]+[ \t]*:?=[ \t]*([A-Za-z0-9_]+\.)*Auth\([^()]*(\([^()]*\))?[^()]*\)[ \t]*$/)) {
    v = substr(st[i], RSTART); sub(/[^A-Za-z0-9_].*/, "", v)
    if ((" " s) ~ ("[^A-Za-z0-9_.]" v "\\.Prepare\\(")) return 1
  }
  return 0
}
# the production if of the chooser: the first whose condition is a call of the check
function prodif(f,    n, i) {
  n = ifs(body[f])
  for (i = 1; i <= n; i++) if (check(IFCOND[i])) return i
  return 0
}
# login-prepared-in-production
function prepared(f, p,    c, at) {
  c = "login-prepared-in-production"
  if (!f) report(c, SESSION ": the login chooser " CHOOSER " is missing")
  else if (!p) report(c, SESSION " " CHOOSER " has no if on " CHECK "()")
  else {
    at = callpos(body[f], PREPARER)
    if (at && at < IFAT[p]) report(c, SESSION " " CHOOSER " calls " PREPARER " before asking " CHECK "()")
  }
  others(c)
}
function others(c,    i, mine) {
  for (i = 1; i <= nf; i++) {
    mine = fdir[i] == SESSION ? fname[i] : ""
    if (fdir[i] == SESSION && mine != CHOOSER && mine != FALLBACK && callpos(body[i], PREPARER)) report(c, SESSION " " mine " calls " PREPARER)
    if (mine != PREPARER && prepares(body[i])) report(c, fdir[i] " " fname[i] " calls Prepare on an Auth result")
  }
}
# the values of the return statements of s
function returns(s, out,    st, n, i, k) {
  split("", out)
  n = split(s, st, /[\n;]/)
  for (i = 1; i <= n; i++) if (match(" " st[i] " ", /[^A-Za-z0-9_.]return[^A-Za-z0-9_]/)) {
    out[++k] = trim(substr(" " st[i] " ", RSTART + 7))
    sub(/[ \t]*\}.*/, "", out[k])
  }
  return k + 0
}
function returnsnil(block,    st, n, i, r, k, top) {
  k = returns(block, r)
  for (i = 1; i <= k; i++) if (r[i] != "nil") return 0
  n = topsplit(block, "\n", st)
  for (i = 1; i <= n; i++) if (st[i] ~ /(^|;[ \t]*)return[ \t]+nil$/) top = 1
  return top
}
# header-injected-in-production, a-login-withheld-may-be-said (other calls in the block are not looked at)
function injected(p,    c, b) {
  c = "header-injected-in-production"; b = IFBLOCK[p]
  if (!callpos(b, ENDER)) report(c, SESSION " " CHOOSER ": the production block does not call " ENDER)
  if (!returnsnil(b)) report(c, SESSION " " CHOOSER ": the production block does not return nil")
  if (callpos(b, PREPARER)) report(c, SESSION " " CHOOSER ": the production block calls " PREPARER)
}
function joins(cond,    p, a, b) {
  if (topsplit(cond, "&&", p) != 2) return 0
  a = "^!([A-Za-z0-9_]+\\.)*" FLAG "$"
  return (check(p[1]) && p[2] ~ a) || (check(p[2]) && p[1] ~ a)
}
function refuses(f,    n, i, j, k, r) {
  n = ifs(body[f])
  for (i = 1; i <= n; i++) {
    if (!joins(IFCOND[i])) continue
    k = returns(IFBLOCK[i], r)
    for (j = 1; j <= k; j++) if (r[j] != "" && r[j] != "nil") return 1
  }
  return 0
}
# up-forwards-without-the-flag
function upflag(    c, run, guard, g, s) {
  c = "up-forwards-without-the-flag"
  run = lookup(COMMAND, RUNNER, "")
  if (!run) report(c, COMMAND ": the up runner " RUNNER " is missing")
  else {
    g = callpos(body[run], GUARD); s = callpos(body[run], STARTER)
    if (!g || !s || g > s) report(c, COMMAND " " RUNNER " does not call " GUARD " before " STARTER)
  }
  guard = lookup(COMMAND, GUARD, "")
  if (!guard) report(c, COMMAND ": the up guard " GUARD " is missing")
  else if (!refuses(guard)) report(c, COMMAND " " GUARD " has no if on " CHECK "() && !" FLAG " that returns an error")
}
END {
  f = lookup(SESSION, CHOOSER, ""); p = f ? prodif(f) : 0
  prepared(f, p)
  if (p) injected(p)
  upflag()
}
AWK
)"

# A tree with no Go source leaves the evidence empty, and every name a case asks for is then missing.
code="$(arch_read_go_code)" || code=""
if ! findings="$(awk -v SESSION="$(arch_define production-session-package)" -v COMMAND="$(arch_define production-command-package)" -v CHOOSER="$(arch_define login-chooser)" -v PREPARER="$(arch_define login-preparer)" -v FALLBACK="$(arch_define header-fallback)" -v CHECK="$(arch_define production-check)" -v ENDER="$(arch_define login-ender)" -v RUNNER="$(arch_define up-runner)" -v GUARD="$(arch_define up-guard)" -v STARTER="$(arch_define up-starter)" -v FLAG="$(arch_define forward-flag)" \
  "${PARSER}
${JUDGE_CASES}" <<<"${code}")"; then
  arch_fail "the awk engine failed"
fi
while IFS=$'\t' read -r case_id message; do
  [ -z "${case_id}" ] || arch_fail "${case_id}" "${message}"
done <<<"${findings}"
arch_done
