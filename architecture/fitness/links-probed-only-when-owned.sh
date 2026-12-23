#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions read once; one awk pass per question judges that text (no linter fits these rules)
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"

# The shared awk helpers. parse() splits one reader line into P (path), N (line), F (function), T (code without a
# trailing comment), B (T without a function header) and K (the key of the function it is in). splitargs() splits the
# text after an opening bracket at its top-level commas and sets ENDPOS (where the bracket closes, 0 if it does not).
# shellcheck disable=SC2016
AWK_LIB='
BEGIN { SQ = "\047" }
function trim(s) { sub(/^[[:space:]]+/, "", s); sub(/[[:space:]]+$/, "", s); return s }
function parse(s,   i) {
  i = index(s, ":"); P = substr(s, 1, i - 1); s = substr(s, i + 1)
  i = index(s, ":"); N = substr(s, 1, i - 1) + 0; s = substr(s, i + 1)
  i = index(s, "] "); F = substr(s, 2, i - 2); T = substr(s, i + 2)
  sub(/[[:space:]]+\/\/.*$/, "", T)
  B = T
  if (T ~ /^func /) { K = P ":" N; sub(/^func [^{]*(\{|$)/, "", B) } else if (F == "") K = ""
}
function splitargs(s, out,   i, c, d, k, cur, q, len) {
  split("", out); d = 0; k = 0; cur = ""; q = ""; ENDPOS = 0; NCOMMA = 0; len = length(s)
  for (i = 1; i <= len; i++) {
    c = substr(s, i, 1)
    if (q != "") {
      cur = cur c
      if (c == "\\" && q != "`") { i++; cur = cur substr(s, i, 1) } else if (c == q) q = ""
      continue
    }
    if (c == "\"" || c == "`" || c == SQ) { q = c; cur = cur c; continue }
    if (c ~ /[([{]/) d++
    else if (c ~ /[]})]/) { if (d == 0) { ENDPOS = i; break } d-- }
    else if (c == "," && d == 0) { NCOMMA++; out[++k] = cur; cur = ""; continue }
    cur = cur c
  }
  if (cur ~ /[^[:space:]]/) out[++k] = cur
  return k
}
function imp(t,   a) {
  a = t; sub(/^[[:space:]]*(import[[:space:]]+)?/, "", a)
  if (a ~ /^[A-Za-z_.][A-Za-z0-9_]*[[:space:]]+"/) { sub(/[[:space:]].*$/, "", a); if (a == ".") dot[P] = 1; else if (a != "_") al[P] = a }
}
'

# The pagecheck functions that send: a call named Do, Get, Head, Post, RoundTrip, Dial, DialContext or DialTimeout,
# itself or through a function that does. Prints the exported ones.
# shellcheck disable=SC2016
P_SENDS='
{ parse($0); if (F != "") { body[F] = body[F] "\n" B; fns[F] = 1 } }
END {
  re = "\\.(Do|Get|Head|Post|RoundTrip|Dial|DialContext|DialTimeout)\\("
  for (f in fns) if (body[f] ~ re) hit[f] = 1
  do {
    ch = 0
    for (f in fns) {
      if (f in hit) continue
      for (g in hit) if (body[f] ~ ("(^|[^[:alnum:]_])" g "\\(")) { hit[f] = 1; ch = 1; break }
    }
  } while (ch)
  for (f in hit) if (f ~ /^[A-Z]/) print f
}
'

# probe-outside-the-controller: a reference to a probe function by package name, import alias or dot import, or a
# method call named like one that passes an argument. The forward checker may call the loopback-only probes.
# shellcheck disable=SC2016
P_OUTSIDE='
function scan(re,   s, m) {
  s = T
  while (match(s, re)) {
    m = substr(s, RSTART, RLENGTH); s = substr(s, RSTART + RLENGTH - 1)
    sub(/^.*\./, "", m); sub(/^[^A-Za-z0-9_]+/, "", m); sub(/[^A-Za-z0-9_].*$/, "", m)
    if (P ~ ENVIRON["FW"] && index(" " ENVIRON["LOOPONLY"] " ", " " m " ")) continue
    if ((P ":" N ":" m) in seen) continue
    seen[P ":" N ":" m] = 1
    print P ":" N ": " m " is a probe function used outside the controller"
  }
}
{
  parse($0)
  if (index(T, "/" ENVIRON["PCP"] "\"")) imp(T)
  pk = "pagecheck"; if (al[P] != "") pk = "(pagecheck|" al[P] ")"
  scan("(^|[^[:alnum:]_.])" pk "\\.(" ENVIRON["NAMES"] ")([^[:alnum:]_]|$)")
  if (dot[P] && T !~ /^func /) scan("(^|[^[:alnum:]_.])(" ENVIRON["NAMES"] ")([^[:alnum:]_]|$)")
  scan("\\.(" ENVIRON["THREE"] ")[[:space:]]*\\([[:space:]]*([^)[:space:]]|$)")
}
'

# loopback-probe-skips-the-loopback-test: every Status function of the package calls the loopback test in its body.
# shellcheck disable=SC2016
P_STATUS='
{
  parse($0)
  if (F != "Status") next
  if (T ~ /^func /) inst[K] = P ":" N
  if (B ~ ("(^|[^[:alnum:]_])" ENVIRON["TEST"] "[[:space:]]*\\(")) ok[K] = 1
}
END {
  if (length(inst) == 0) print "the pagecheck package has no Status function"
  for (k in inst) if (!(k in ok)) print inst[k] ": Status sends without calling " ENVIRON["TEST"]
}
'

# probes-skips-the-ownership-check: the code of every function named probes, taken together, uses each name.
# shellcheck disable=SC2016
P_OWN='
{ parse($0); if (F == "probes") body = body "\n" B }
END {
  k = split(ENVIRON["OWN"], w, " ")
  for (i = 1; i <= k; i++) if (body !~ ("(^|[^[:alnum:]_])" w[i] "([^[:alnum:]_]|$)")) print "probes does not use " w[i]
}
'

# public-probe-outside-the-route-checker: a reference to the public address probe. A declaration that only names it
# (the function itself, or a method spec in an interface) is not a reference.
# shellcheck disable=SC2016
P_PUBLIC='
{
  parse($0); nm = ENVIRON["NAME"]
  if (T ~ ("^func (\\([^)]*\\) )?" nm "\\(")) next
  if (T ~ ("^[[:space:]]*" nm "\\(") || T ~ ("interface[[:space:]]*\\{[[:space:]]*" nm "\\(")) next
  if (T ~ ("(^|[^[:alnum:]_])" nm "([^[:alnum:]_]|$)")) print P ":" N ": " nm " is referenced outside the route checker"
}
'

# probe-without-asking: for every use of a probe in a controller function, a call of probes must come earlier in the
# source text of that function (line by line, left to right). A use is a call of a probe function (named through the
# pagecheck package, any import form) or of a held name, or a probe function passed to anything but a plain function of
# the package. A held name is one a probe or a held name is assigned or passed to, anywhere in the package.
# shellcheck disable=SC2016
P_ASK='
function setparams(name,   i, s, j, c, k, pc, m) {
  i = plain[name]; s = pt[i]; sub(/^func [A-Za-z_][A-Za-z0-9_]*[[:space:]]*\(/, "", s)
  j = i; c = splitargs(s, pc)
  while (ENDPOS == 0 && j < n && pk[j + 1] == pk[i] && j - i < 30) { j++; s = s " " pt[j]; c = splitargs(s, pc) }
  for (k = 1; k <= c; k++) { m = trim(pc[k]); sub(/[[:space:]].*$/, "", m); pname[name, k] = m }
}
function cand(i) { return ph[i] ~ CRE || (al[pa[i]] != "" && index(ph[i], al[pa[i]]) > 0) }
function events(i,   t, off, pos, tk, k, seg, last, pre, kind) {
  nev = 0; t = ph[i]; off = 0
  while (match(t, /[A-Za-z_][A-Za-z0-9_.]*/)) {
    pos = off + RSTART; tk = substr(t, RSTART, RLENGTH); pre = (RSTART > 1) ? substr(t, RSTART - 1, 1) : ""
    t = substr(t, RSTART + RLENGTH); off = pos + RLENGTH - 1
    k = split(tk, seg, "."); last = seg[k]; kind = ""
    if (pre != "." && k == 2 && (seg[1] == "pagecheck" || seg[1] == al[pa[i]]) && index(N3, " " last " ")) kind = "P"
    else if (pre != "." && k == 1 && dot[pa[i]] && index(N3, " " last " ")) kind = "P"
    else if (last in H) kind = "H"
    if (kind == "") continue
    nev++; es[nev] = pos; ee[nev] = pos + length(tk) - 1; ek[nev] = kind
  }
}
function classify(i, s, e,   t, a, b, d, c, j, callee, arr, nm) {
  t = ph[i]; a = substr(t, e + 1); b = substr(t, 1, s - 1)
  if (a ~ /^[[:space:]]*\(/) return "C"
  if (b ~ /^[[:space:]]*var[[:space:]]+[A-Za-z_][A-Za-z0-9_]*[^=]*=[[:space:]]*$/) {
    nm = b; sub(/^[[:space:]]*var[[:space:]]+/, "", nm); sub(/[^A-Za-z0-9_].*$/, "", nm); return "S:" nm
  }
  if (match(b, /[A-Za-z_][A-Za-z0-9_.]*[[:space:]]*:?=[[:space:]]*$/)) {
    nm = substr(b, RSTART, RLENGTH); sub(/[[:space:]]*:?=[[:space:]]*$/, "", nm); sub(/^.*\./, "", nm); return "S:" nm
  }
  if (match(b, /[A-Za-z_][A-Za-z0-9_]*:[[:space:]]*$/)) { nm = substr(b, RSTART, RLENGTH); sub(/:.*$/, "", nm); return "S:" nm }
  d = 0
  for (j = length(b); j >= 1; j--) {
    c = substr(b, j, 1)
    if (c ~ /[]})]/) d++
    else if (c ~ /[[({]/) { if (d == 0) break; d-- }
  }
  if (j >= 1 && substr(b, j, 1) == "(") {
    callee = substr(b, 1, j - 1)
    if (match(callee, /[A-Za-z_][A-Za-z0-9_.]*[[:space:]]*$/)) {
      callee = substr(callee, RSTART, RLENGTH); sub(/[[:space:]]+$/, "", callee)
      if (callee in plain) { splitargs(substr(b, j + 1), arr); return "A:" callee ":" (NCOMMA + 1) }
      return "X"
    }
  }
  return "U"
}
function learn(r,   q, w) {
  if (r ~ /^S:/) w = substr(r, 3)
  else if (r ~ /^A:/) { split(r, q, ":"); w = pname[q[2], q[3]] }
  else return 0
  if (w == "" || (w in H)) return 0
  H[w] = 1; return 1
}
function judge(i, pos,   k) {
  k = pk[i]
  if ((k in fpi) && (fpi[k] < i || (fpi[k] == i && fpc[k] < pos))) return
  print pa[i] ":" pn[i] ": " pf[i] " uses a probe without calling probes earlier in its source text"
}
{
  parse($0); n++
  pa[n] = P; pn[n] = N; pf[n] = F; pk[n] = K; pt[n] = T; ph[n] = B
  if (index(T, "/" ENVIRON["PCP"] "\"")) imp(T)
  if (T ~ /^func [A-Za-z_][A-Za-z0-9_]*[[:space:]]*\(/) { fnm = T; sub(/^func /, "", fnm); sub(/[^A-Za-z0-9_].*$/, "", fnm); plain[fnm] = n }
  if (F != "" && !(K in fpi) && match(B, /(^|[^[:alnum:]_])probes[[:space:]]*\(/)) { fpi[K] = n; fpc[K] = RSTART }
}
END {
  N3 = " " ENVIRON["THREE"] " "
  for (fnm in plain) setparams(fnm)
  do {
    ch = 0; CRE = "pagecheck|" ENVIRON["THREEALT"]
    for (h in H) CRE = CRE "|" h
    for (i = 1; i <= n; i++) {
      if (!cand(i)) continue
      events(i)
      for (v = 1; v <= nev; v++) ch += learn(classify(i, es[v], ee[v]))
    }
  } while (ch)
  for (i = 1; i <= n; i++) {
    if (pf[i] == "" || !cand(i)) continue
    events(i)
    for (v = 1; v <= nev; v++) {
      r = classify(i, es[v], ee[v])
      if (r == "C" || r == "X" || (r == "U" && ek[v] == "P")) judge(i, es[v])
    }
  }
}
'

# route-book-probes-without-the-rule: each Check call of the route book passes a probing flag that is the job rule:
# false, the test (Probe compared with nil and called with the address, joined by &&), or a variable every assignment
# of which in the function is one of those (or true inside ifs whose conditions nil check and call the Probe field).
# shellcheck disable=SC2016
P_BOOK='
function norm(s) { gsub(/[[:space:]]+/, "", s); return s }
function unparen(s,   tmp) {
  s = trim(s)
  while (substr(s, 1, 1) == "(") {
    splitargs(substr(s, 2), tmp)
    if (ENDPOS != length(s) - 1) break
    s = trim(substr(s, 2, ENDPOS - 1))
  }
  return s
}
function probecalls(x, a,   k) {
  k = 0
  while (match(x, "\\." PF "\\(")) {
    x = substr(x, RSTART + RLENGTH)
    if (index(x, ")") == 0 || substr(x, 1, index(x, ")") - 1) != a) return 0
    k++
  }
  return k
}
function nilcheck(x) { return x ~ ("\\." PF "!=nil") }
function istest(e, addr,   x) {
  x = norm(unparen(e))
  return nilcheck(x) && x ~ /&&/ && x !~ /\|\|/ && probecalls(x, norm(addr)) > 0
}
function track(t,   own, c, j) {
  if (t ~ /^func /) sp = 0
  own = ""
  if (t ~ /^[[:space:]]*if[[:space:]]/) { own = t; sub(/^[[:space:]]*if[[:space:]]+/, "", own); sub(/\{.*$/, "", own) }
  CUR = own
  for (j = 1; j <= sp; j++) CUR = CUR " " stk[j]
  if (t ~ /^[[:space:]]*\}/ && sp > 0) sp--
  if (t ~ /\{[[:space:]]*$/) {
    c = ""
    if (t ~ /^[[:space:]]*(\}[[:space:]]*else[[:space:]]+)?if[[:space:]]/) {
      c = t; sub(/^[[:space:]]*(\}[[:space:]]*else[[:space:]]+)?if[[:space:]]+/, "", c); sub(/[[:space:]]*\{[[:space:]]*$/, "", c)
    }
    stk[++sp] = c
  }
}
function assigned(i, v,   t, r) {
  t = ph[i]
  if (t ~ ("^[[:space:]]*var[[:space:]]+" v "([[:space:]]|$)")) { if (index(t, "=") == 0) return "\001"; return trim(substr(t, index(t, "=") + 1)) }
  if (!match(t, "(^|[^[:alnum:]_.])" v "[[:space:]]*:?=([^=]|$)")) return "\001"
  r = substr(t, RSTART); return trim(substr(r, index(r, "=") + 1))
}
function varok(v, k0, ci, addr,   i, rhs, cnt, bad) {
  cnt = 0; bad = 0
  for (i = 1; i <= n; i++) {
    if (pk[i] != k0 || pa[i] !~ RB) continue
    rhs = assigned(i, v)
    if (rhs == "\001") continue
    cnt++
    if (rhs == "false") continue
    if (i > ci) { bad = 1; continue }
    if (istest(rhs, addr)) continue
    if (rhs == "true" && nilcheck(norm(cnd[i])) && probecalls(norm(cnd[i]), norm(addr)) > 0) continue
    bad = 1
  }
  return cnt > 0 && !bad
}
function flagok(f, k0, ci, addr) {
  f = trim(f)
  if (f == "false" || istest(f, addr)) return 1
  if (f ~ /^[A-Za-z_][A-Za-z0-9_]*$/ && f != "true" && f != "nil") return varok(f, k0, ci, addr)
  return 0
}
function decl(   i, s, j, c, k, m, w, pc) {
  for (i = 1; i <= n; i++) if (pa[i] ~ RC && pt[i] ~ /^func (\([^)]*\) )?Check[[:space:]]*\(/) break
  if (i > n) return
  hasdecl = 1; s = pt[i]; sub(/^func (\([^)]*\) )?Check[[:space:]]*\(/, "", s)
  j = i; c = splitargs(s, pc)
  while (ENDPOS == 0 && j < n && pk[j + 1] == pk[i] && j - i < 30) { j++; s = s " " pt[j]; c = splitargs(s, pc) }
  for (k = 1; k <= c; k++) {
    m = trim(pc[k]); w = m; sub(/[[:space:]].*$/, "", w); if (w == "probe") pidx = k
    sub(/^.*[[:space:]]/, "", m); if (m == "Route") ridx = k
  }
}
function flagarg(args, na,   a, tmp, pos) {
  for (a = 1; a <= na; a++) {
    if (args[a] ~ /\{/ && match(args[a], "(^|[^[:alnum:]_])" PF "[[:space:]]*:")) {
      splitargs(substr(args[a], RSTART + RLENGTH), tmp); return tmp[1]
    }
  }
  pos = pidx ? pidx : na
  return (pos <= na) ? args[pos] : ""
}
function routeaddr(args, na,   a, r) {
  r = ""
  if (ridx > 0 && ridx <= na) r = trim(args[ridx])
  else {
    for (a = 1; a <= na; a++) if (trim(args[a]) ~ /\.Route$/) r = trim(args[a])
    if (r == "" && na >= 2) r = trim(args[2])
  }
  sub(/\.Route$/, "", r)
  return r ".URL"
}
function calls(i,   s, j, na, args, f) {
  match(ph[i], /(^|[^[:alnum:]_])Check[[:space:]]*\(/)
  s = substr(ph[i], RSTART + RLENGTH); j = i; na = splitargs(s, args)
  while (ENDPOS == 0 && j < n && pk[j + 1] == pk[i] && j - i < 30) { j++; s = s " " ph[j]; na = splitargs(s, args) }
  if (hasdecl && pidx == 0) {
    if (!reported) print pa[i] ":" pn[i] ": the Check declaration has no parameter named probe, so the flag cannot be identified"
    reported = 1; return
  }
  f = flagarg(args, na)
  if (!flagok(f, pk[i], i, routeaddr(args, na))) print pa[i] ":" pn[i] ": Check is called with probing on (" trim(f) ") without the probe rule of the job"
}
BEGIN { RB = ENVIRON["RB"]; RC = ENVIRON["RC"]; PF = ENVIRON["PF"] }
{ parse($0); n++; pa[n] = P; pn[n] = N; pk[n] = K; pt[n] = T; ph[n] = B; track(T); cnd[n] = CUR }
END {
  decl()
  for (i = 1; i <= n; i++) if (pa[i] ~ RB && ph[i] ~ /(^|[^[:alnum:]_])Check[[:space:]]*\(/) calls(i)
}
'

# Print each line read as a finding of one case.
report() {
  local line
  while IFS= read -r line; do
    if [ -n "${line}" ]; then arch_fail "$1" "${line}"; fi
  done
}

CODE="$(arch_read_go_functions)" || { arch_fail probe-outside-the-controller "no Go source to read"; arch_done; }
# code_in <path-regex> / code_out <path-regex>: the lines of the one reading that are in, or out of, those paths.
code_in() { printf '%s\n' "${CODE}" | arch_in "$1"; }
code_out() { printf '%s\n' "${CODE}" | arch_out "$1"; }

ctrl_re="$(arch_path_re controller-package)"
pc_re="$(arch_path_re pagecheck-package)"
three="$(arch_define probe-functions)"
three_alt="$(tr -s ' ' '|' <<<"${three}")"
pc_path="$(arch_define pagecheck-package)"
sends="$(code_in "${pc_re}" | awk "${AWK_LIB}${P_SENDS}")"
names="$({ tr -s ' ' '\n' <<<"${three}"; printf '%s\n' "${sends}"; } | sort -u | grep . | paste -sd'|')"

# probe-outside-the-controller
# loopback-only-probes-may-be-asked-by-the-forward-checker: honored in the same block, for Status and Note in the forward checker only
code_out "${ctrl_re}" | arch_out "${pc_re}" |
  NAMES="${names}" THREE="${three_alt}" LOOPONLY="$(arch_define loopback-only-probes)" FW="$(arch_path_re forward-checker)" PCP="${pc_path}" \
    awk "${AWK_LIB}${P_OUTSIDE}" | report probe-outside-the-controller

# loopback-probe-skips-the-loopback-test
code_in "${pc_re}" | TEST="$(arch_define loopback-test)" awk "${AWK_LIB}${P_STATUS}" | report loopback-probe-skips-the-loopback-test

# probe-without-asking
# probes-earlier-is-line-order: honored in the same block, a call of probes in an if block that closed before the use counts as earlier
code_in "${ctrl_re}" | THREE="${three}" THREEALT="${three_alt}" PCP="${pc_path}" awk "${AWK_LIB}${P_ASK}" | report probe-without-asking

# probes-skips-the-ownership-check
# probes-of-the-controller-package-only: honored by reading only the controller package
code_in "${ctrl_re}" | OWN="$(arch_define ownership-evidence)" awk "${AWK_LIB}${P_OWN}" | report probes-skips-the-ownership-check

# public-probe-outside-the-route-checker
# public-probe-declaration-is-not-a-reference: honored in the same block, a declaration only names the function
# route-checker-may-call-the-public-probe: honored by reading no line of the route checker file
code_out "$(arch_path_re route-checker)" | NAME="$(arch_define public-probe)" awk "${AWK_LIB}${P_PUBLIC}" | report public-probe-outside-the-route-checker

# route-book-probes-without-the-rule
# route-book-flag-from-a-nested-test, route-book-may-pass-false, route-book-flag-falls-back-to-last: honored in the same block
if [ -f "$(arch_define route-book)" ]; then
  { code_in "$(arch_path_re route-book)"; code_in "$(arch_path_re route-checker)"; } |
    RB="$(arch_path_re route-book)" RC="$(arch_path_re route-checker)" PF="$(arch_define route-probe-rule)" \
      awk "${AWK_LIB}${P_BOOK}" | report route-book-probes-without-the-rule
fi

arch_done
