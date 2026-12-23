#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources by function), judged with awk passes over its lines: one for the sending functions of pagecheck, one for references outside, one for the two named functions, one for each controller function's order of calls, one for the route book.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"

# shellcheck disable=SC2016 # awk programs are in single quotes on purpose
COMMON='
BEGIN { PKG = ENVIRON["PKGDIR"]; sub(/^.*\//, "", PKG) }
function parse(l,   p, r, q) {
  p = index(l, ":"); path = substr(l, 1, p - 1); r = substr(l, p + 1)
  q = index(r, ":"); ln = substr(r, 1, q - 1) + 0; r = substr(r, q + 1)
  p = index(r, "] "); fn = substr(r, 2, p - 2); code = substr(r, p + 2)
}
function imp(   c, a) {
  if (code !~ ("\"[^\"]*/" ENVIRON["PKGDIR"] "\"")) return
  c = code; sub(/^[[:space:]]*(import[[:space:]]+)?/, "", c)
  if (c ~ /^"/) return
  a = c; sub(/[[:space:]].*$/, "", a)
  if (a == ".") dot[path] = 1; else if (a != "_") qual[path] = qual[path] "|" a
}
function pk() { return PKG qual[path] }
function inlist(l, w) { return index(" " l " ", " " w " ") > 0 }
function mate(s, i,   d, ch) {
  d = 0
  for (; i <= length(s); i++) { ch = substr(s, i, 1)
    if (ch ~ /[([{]/) d++
    else if (ch ~ /[])}]/) { d--; if (d == 0) return i } }
  return 0
}
function top(s, A,   i, d, n, ch, cur) {
  delete A; d = 0; n = 0; cur = ""
  for (i = 1; i <= length(s); i++) { ch = substr(s, i, 1)
    if (ch ~ /[([{]/) d++
    else if (ch ~ /[])}]/) d--
    if (ch == "," && d == 0) { A[++n] = cur; cur = "" } else cur = cur ch }
  A[++n] = cur
  return n
}
function trim(s) { gsub(/^[[:space:]]+|[[:space:]]+$/, "", s); return s }
function say(c, w) { printf "%s\t%s:%d: %s\n", c, path, ln, w }
'

# shellcheck disable=SC2016
SENDERS='
{ parse($0); if (path !~ ENVIRON["PAGE"] || fn == "") next
  if (code ~ ENVIRON["SEND"]) sends[fn] = 1
  s = code
  while (match(s, /[A-Za-z_][A-Za-z0-9_]*[(]/)) { calls[fn SUBSEP substr(s, RSTART, RLENGTH - 1)] = 1; s = substr(s, RSTART + RLENGTH) } }
END { do { ch = 0
    for (k in calls) { split(k, a, SUBSEP); if (!(a[1] in sends) && (a[2] in sends)) { sends[a[1]] = 1; ch = 1 } } } while (ch)
  for (f in sends) if (f ~ /^[A-Z]/ && !inlist(ENVIRON["PROBES"], f)) print f }
'

# shellcheck disable=SC2016
OUTSIDE='
BEGIN {
  alt = ENVIRON["NAMES"]; gsub(/ /, "|", alt)
  meth = ENVIRON["PROBES"]; gsub(/ /, "|", meth)
  n = split(ENVIRON["NAMES"], nm, " ")
  for (i = 1; i <= n; i++) if (!inlist(ENVIRON["LOOPONLY"], nm[i])) altf = altf "|" nm[i]
  n = split(ENVIRON["PROBES"], nm, " ")
  for (i = 1; i <= n; i++) if (!inlist(ENVIRON["LOOPONLY"], nm[i])) methf = methf "|" nm[i]
  sub(/^\|/, "", altf); sub(/^\|/, "", methf)
  pub = ENVIRON["PUBLIC"]
}
{ parse($0); imp()
  if (path !~ ENVIRON["CHK"] && code !~ /^func / && code !~ ("^[[:space:]]*" pub "[(]") &&
      code ~ ("(^|[^A-Za-z0-9_])" pub "([^A-Za-z0-9_]|$)"))
    say("public-probe-outside-the-route-checker", "refers to " pub)
  if (path ~ ENVIRON["CTRL"] || path ~ ENVIRON["PAGE"]) next
  f = (path ~ ENVIRON["FWD"]); a = f ? altf : alt; m = f ? methf : meth
  if (a != "" && code ~ ("(^|[^A-Za-z0-9_.])(" pk() ")[.](" a ")([^A-Za-z0-9_]|$)")) say("probe-outside-the-controller", "refers to a probe function of pagecheck")
  else if (a != "" && (path in dot) && code ~ ("(^|[^A-Za-z0-9_.])(" a ")[(]")) say("probe-outside-the-controller", "calls a probe function through a dot import")
  else if (m != "" && code ~ ("[.](" m ")[(]([^)]|$)")) say("probe-outside-the-controller", "calls a method named like a probe function")
}
'

# shellcheck disable=SC2016
NAMED='
{ parse($0)
  if (path ~ ENVIRON["PAGE"] && fn == "Status") { st = 1; if (code ~ (ENVIRON["LOOPTEST"] "[(]")) stok = 1 }
  if (path ~ ENVIRON["CTRL"] && fn == "probes") { pr = 1; ptxt = ptxt " " code } }
END {
  if (st && !stok) print "loopback-probe-skips-the-loopback-test\tStatus in pagecheck never calls " ENVIRON["LOOPTEST"]
  if (!pr) print "probes-skips-the-ownership-check\tthe controller has no probes function"
  n = split(ENVIRON["OWNED"], w, " ")
  for (i = 1; pr && i <= n; i++)
    if (ptxt !~ ("(^|[^A-Za-z0-9_])" w[i] "([^A-Za-z0-9_]|$)")) print "probes-skips-the-ownership-check\tprobes does not use " w[i]
}
'

# shellcheck disable=SC2016
ASKING='
BEGIN { three = ENVIRON["PROBES"]; gsub(/ /, "|", three) }
function decl(c,   name, e) {
  sub(/^func[[:space:]]*/, "", c)
  if (c ~ /^\(/) sub(/^\([^)]*\)[[:space:]]*/, "", c)
  if (!match(c, /^[A-Za-z_][A-Za-z0-9_]*/)) return ""
  name = substr(c, 1, RLENGTH); c = substr(c, RLENGTH + 1)
  e = mate(c, 1); if (c !~ /^\(/ || e == 0) return ""
  params[name] = substr(c, 2, e - 2)
  return substr(c, e + 1)
}
function opener(b,   i, d, ch) {
  d = 0
  for (i = length(b); i >= 1; i--) { ch = substr(b, i, 1)
    if (ch ~ /[])}]/) d++
    else if (ch ~ /[([{]/) { if (d == 0) return (ch == "(") ? i : 0; d-- } }
  return 0
}
function classify(b,   h, p, pre, t) {
  if (match(b, /[A-Za-z_][A-Za-z0-9_]*[[:space:]]*(:=|=|:)[[:space:]]*$/)) {
    h = substr(b, RSTART); sub(/[[:space:]]*(:=|=|:)[[:space:]]*$/, "", h); hold[h] = 1; return }
  p = opener(b); if (!p) return
  pre = substr(b, 1, p - 1)
  if (match(pre, /[A-Za-z_][A-Za-z0-9_]*$/)) pend[++np] = substr(pre, RSTART) SUBSEP (top(substr(b, p + 1), t) - 1)
}
function stored(c,   s, off, lead) {
  s = c; off = 0
  while (match(s, "(^|[^A-Za-z0-9_.])(" pk() ")[.](" three ")([^A-Za-z0-9_(]|$)")) {
    lead = (substr(s, RSTART, 1) !~ /[A-Za-z0-9_]/)
    classify(substr(c, 1, off + RSTART - 1 + lead))
    off += RSTART + RLENGTH - 1; s = substr(s, RSTART + RLENGTH) }
}
function low(best, re, b) { if (match(b, re) && (best == 0 || RSTART < best)) return RSTART; return best }
function first_use(b, i,   best, h) {
  best = low(0, "(^|[^A-Za-z0-9_.])(" Q[i] ")[.](" three ")[(]", b)
  if (D[i]) best = low(best, "(^|[^A-Za-z0-9_.])(" three ")[(]", b)
  for (h in hold) best = low(best, "(^|[^A-Za-z0-9_])" h "[(]", b)
  return best
}
{ parse($0); imp()
  if (path !~ ENVIRON["CTRL"]) next
  n++; P[n] = path; N[n] = ln; F[n] = fn; Q[n] = pk(); D[n] = (path in dot)
  B[n] = (code ~ /^func /) ? decl(code) : code
  stored(B[n]) }
END {
  for (i = 1; i <= np; i++) { split(pend[i], x, SUBSEP)
    if ((x[1] in params) && x[2] + 1 <= top(params[x[1]], A)) { h = trim(A[x[2] + 1]); sub(/[[:space:]].*$/, "", h); if (h != "") hold[h] = 1 } }
  for (i = 1; i <= n; i++) {
    if (F[i] == "") continue
    key = P[i] SUBSEP F[i]
    if (match(B[i], /(^|[^A-Za-z0-9_])probes[(]/) && !(key in fp)) fp[key] = i * 1000 + RSTART
    u = first_use(B[i], i)
    if (u && !(key in fu)) { fu[key] = i * 1000 + u; fl[key] = P[i] ":" N[i] " in " F[i] } }
  for (k in fu) if (!(k in fp) || fp[k] > fu[k]) printf "probe-without-asking\t%s uses a probe function with no earlier call of probes\n", fl[k]
}
'

# shellcheck disable=SC2016
BOOK='
function nilcmp(x, f) { return x ~ (f "[[:space:]]*(!=|==)[[:space:]]*nil") || x ~ ("nil[[:space:]]*(!=|==)[[:space:]]*[^[:space:]]*" f) }
function testin(x, f) { return nilcmp(x, f) && x ~ (f "[(]([^)]|$)") }
function flagof(args, f,   i, j, m, k, inner, A, B, v) {
  m = top(args, A)
  for (i = 1; i <= m; i++) if (A[i] ~ ("(^|[^A-Za-z0-9_])" f "[[:space:]]*:")) {
    inner = A[i]; sub(/^[^{]*\{/, "", inner); sub(/\}[^}]*$/, "", inner)
    k = top(inner, B)
    for (j = 1; j <= k; j++) if (B[j] ~ ("^[[:space:]]*" f "[[:space:]]*:")) { v = B[j]; sub(/^[^:]*:/, "", v); return trim(v) } }
  return trim(A[m])
}
function assigned(g, v, li, f,   i, e, k, rhs, pre) {
  for (i = 1; i < li; i++) {
    if (!match(L[g, i], "(^|[^A-Za-z0-9_.])" v "[[:space:]]*:?=[^=]")) continue
    rhs = trim(substr(L[g, i], RSTART + RLENGTH - 1)); sub(/[[:space:]]*\}$/, "", rhs)
    if (rhs == "false") continue
    for (e = i; e < li - 1 && L[g, e] ~ /(&&|\|\||[,(+])[[:space:]]*$/; ) e++
    pre = ""; for (k = 1; k <= e; k++) pre = pre L[g, k] "\n"
    if (testin(pre, f)) return 1 }
  return 0
}
function judge(g, f,   m, i, T, off, s, cpos, cl, li, flag) {
  m = cnt[g]; T = ""
  for (i = 1; i <= m; i++) { off[i] = length(T); T = T L[g, i] "\n" }
  s = 1
  while (match(substr(T, s), /(^|[^A-Za-z0-9_])Check[(]/)) {
    cpos = s + RSTART - 1 + RLENGTH - 6; cl = mate(T, cpos + 5)
    if (cl == 0) return
    li = 1; for (i = 1; i <= m; i++) if (off[i] < cpos) li = i
    flag = flagof(substr(T, cpos + 6, cl - cpos - 6), f)
    if (!testin(flag, f) && !(flag ~ /^[A-Za-z_][A-Za-z0-9_]*$/ && flag !~ /^(true|false|nil)$/ && assigned(g, flag, li, f)))
      printf "route-book-probes-without-the-rule\t%s: Check in %s gets a probing flag that does not ask the %s rule\n", where, g, f
    s = cl + 1 }
}
{ parse($0); where = path; if (fn == "") next
  if (code ~ /^func /) sub(/^func[^{]*\{/, "", code)
  L[fn, ++cnt[fn]] = code }
END { for (g in cnt) judge(g, ENVIRON["RULEFIELD"]) }
'

# report <case>: raise each finding line (case, tab, message) that belongs to the case
report() {
  local c m
  while IFS=$'\t' read -r c m; do
    if [ "${c}" = "$1" ]; then arch_fail "${c}" "${m}"; fi
  done
}

code="$(arch_read_go_functions)" || {
  for c in ${ARCH_CASES}; do arch_fail "${c}" "no Go source found, so nothing can be checked"; done
  arch_done
}
export PKGDIR CTRL PAGE FWD CHK PUBLIC PROBES LOOPONLY LOOPTEST OWNED RULEFIELD SEND NAMES
PKGDIR="$(arch_define pagecheck-package)"
CTRL="$(arch_path_re controller-package)"
PAGE="$(arch_path_re pagecheck-package)"
FWD="$(arch_path_re forward-checker)"
CHK="$(arch_path_re route-checker)"
PUBLIC="$(arch_define public-probe)"
PROBES="$(arch_define probe-functions)"
LOOPONLY="$(arch_define loopback-only-probes)"
LOOPTEST="$(arch_define loopback-test)"
OWNED="$(arch_define ownership-evidence)"
RULEFIELD="$(arch_define route-probe-rule)"
SEND='[.](Do|Get|Head|Post|PostForm|RoundTrip|Dial|DialContext|DialTimeout|DialTLS|DialTLSContext|DialWithDialer)[(]'
# the other exported pagecheck functions that send are probe functions too
NAMES="${PROBES} $(awk "${COMMON}${SENDERS}" <<<"${code}" | tr '\n' ' ')"
outside="$(awk "${COMMON}${OUTSIDE}" <<<"${code}")"
named="$(awk "${COMMON}${NAMED}" <<<"${code}")"
asking="$(awk "${COMMON}${ASKING}" <<<"${code}")"

# probe-outside-the-controller
# loopback-only-probes-may-be-asked-by-the-forward-checker (allowance: the forward checker's Status and Note are not judged here, Reach is)
report probe-outside-the-controller <<<"${outside}"

# loopback-probe-skips-the-loopback-test
report loopback-probe-skips-the-loopback-test <<<"${named}"

# probe-without-asking
# probes-earlier-is-line-order (allowance: a probes call that comes earlier in the lines of the function counts, whatever block it is in)
report probe-without-asking <<<"${asking}"

# probes-skips-the-ownership-check
report probes-skips-the-ownership-check <<<"${named}"

# public-probe-outside-the-route-checker
# route-checker-may-call-the-public-probe (allowance: the route checker file may call it, any number of times)
report public-probe-outside-the-route-checker <<<"${outside}"

# route-book-probes-without-the-rule (a tree with no route book file has nothing to judge here)
book="$(arch_in "$(arch_path_re route-book)" <<<"${code}")"
if [ -n "${book}" ]; then
  report route-book-probes-without-the-rule < <(awk "${COMMON}${BOOK}" <<<"${book}")
fi
arch_done
