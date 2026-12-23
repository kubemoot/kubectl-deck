#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (go-functions) normalized once, then one awk pass per case judges that evidence
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"

# Shared awk functions: argument splitting, declaration heads, token scanning, call context.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
AWKLIB='
function trim(x) { sub(/^[ ]+/, "", x); sub(/[ ]+$/, "", x); return x }
function splitargs(s, arr,   n, i, c, d, cur) {
  n = 0; d = 0; cur = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c ~ /[[({]/) d++
    else if (c ~ /[])}]/) d--
    if (c == "," && d == 0) { arr[++n] = trim(cur); cur = "" } else cur = cur c
  }
  if (trim(cur) != "" || n > 0) arr[++n] = trim(cur)
  return n
}
function inparens(s, start,   i, c, d, r) {
  d = 0; r = ""
  for (i = start; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c ~ /[[({]/) d++
    else if (c ~ /[])}]/) { if (d == 0) break; d-- }
    r = r c
  }
  return r
}
function valueof(s, start,   i, c, d, r) {
  d = 0; r = ""
  for (i = start; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c ~ /[[({]/) d++
    else if (c ~ /[])}]/) { if (d == 0) break; d-- }
    else if ((c == "," || c == ";") && d == 0) break
    r = r c
  }
  return trim(r)
}
function nodecl(t) {
  if (t !~ /^func /) return t
  match(t, /^func (\([^)]*\) )?[A-Za-z0-9_]*/)
  return sprintf("%*s", RLENGTH, "") substr(t, RLENGTH + 1)
}
function addtok(s, re, kind,   r, base, m, cut, off, core, nm) {
  r = s; base = 0
  while (match(r, re)) {
    m = substr(r, RSTART, RLENGTH); cut = RSTART - 1
    match(m, /[A-Za-z_][A-Za-z0-9_]*/)
    off = RSTART
    core = substr(m, off); sub(/[^A-Za-z0-9_]$/, "", core)
    nm = core; sub(/^.*\./, "", nm)
    NT++; TS[NT] = base + cut + off; TN[NT] = nm; TK[NT] = kind; TE[NT] = TS[NT] + length(core)
    r = substr(r, cut + off + length(core)); base += cut + off + length(core) - 1
  }
}
function callee_of(pre,   i, c, d, j, nm) {
  d = 0; CIDX = 0
  for (i = length(pre); i >= 1; i--) {
    c = substr(pre, i, 1)
    if (c ~ /[])}]/) d++
    else if (c ~ /[[{]/) { if (d == 0) return ""; d-- }
    else if (c == "(") { if (d == 0) break; d-- }
    else if (c == "," && d == 0) CIDX++
    else if (c == ";" && d == 0) return ""
  }
  if (i < 1) return ""
  j = i - 1; nm = ""
  while (j >= 1 && substr(pre, j, 1) ~ /[A-Za-z0-9_]/) { nm = substr(pre, j, 1) nm; j-- }
  if (nm ~ /^(func|if|for|switch|return|go|defer)$/) return ""
  return nm
}
'

# Normalize the evidence once: T<TAB>path<TAB>line<TAB>function<TAB>code (strings blanked, trailing comments cut),
# and I<TAB>path<TAB>alias for each import of the pagecheck package.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
NORMALIZE='
{
  i = index($0, ":"); path = substr($0, 1, i - 1); rest = substr($0, i + 1)
  i = index(rest, ":"); ln = substr(rest, 1, i - 1); rest = substr(rest, i + 1)
  j = index(rest, "] "); if (j == 0) next
  fn = substr(rest, 2, j - 2); text = substr(rest, j + 2)
  gsub(/\t/, " ", text)
  if (text ~ /"[^"]*\/pagecheck"[ ]*$/ && text ~ /^[ ]*(import[ ]+)?([A-Za-z_.][A-Za-z_0-9]*[ ]+)?"/) {
    a = text; sub(/^[ ]*(import[ ]+)?/, "", a)
    if (a ~ /^"/) a = "pagecheck"; else sub(/[ ].*/, "", a)
    print "I\t" path "\t" a
    next
  }
  gsub(/"[^"]*"/, "\"\"", text); gsub(/`[^`]*`/, "``", text); sub(/[ ]*\/\/.*/, "", text)
  print "T\t" path "\t" ln "\t" fn "\t" text
}'

# The pagecheck functions that send a request, itself or through a function that does: name and E when exported.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
SENDERS_AWK='
$1 == "T" && $2 ~ ENVIRON["PC_RE"] && $4 != "" {
  f = $4; t = nodecl($5); nm[f] = 1; body[f] = body[f] " " t
  if (t ~ /\.(Do|Get|Head|Post|RoundTrip|Dial[A-Za-z]*)\(/) send[f] = 1
  if ($5 ~ /^func [A-Z]/) ex[f] = 1
}
END {
  do {
    ch = 0
    for (f in nm) if (!(f in send)) for (g in send)
      if (body[f] ~ ("(^|[^A-Za-z0-9_])" g "\\(")) { send[f] = 1; ch = 1; break }
  } while (ch)
  for (f in send) print f, (f in ex) ? "E" : "-"
}'

# Cases 1 and 2: a reference to a probe function outside the controller and pagecheck packages.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
OUTSIDE_AWK='
$1 == "I" { if ($3 == ".") dot[$2] = 1; else if ($3 != "_") qa[$2] = qa[$2] "|" $3; next }
$1 == "T" && $2 !~ ENVIRON["EXCL_RE"] {
  p = $2; t = nodecl($5); NT = 0
  addtok(t, "(^|[^A-Za-z0-9_.])(pagecheck" qa[p] ")\\.(" names ")([^A-Za-z0-9_]|$)", "q")
  if (dot[p]) addtok(t, "(^|[^A-Za-z0-9_.])(" names ")([^A-Za-z0-9_]|$)", "d")
  addtok(t, "[.](" pn ")[(]", "m")
  for (k = 1; k <= NT; k++) {
    if (TK[k] == "m" && substr(t, TE[k]) ~ /^\([ ]*\)/) continue
    if (p ~ ENVIRON["FWD_RE"] && TN[k] ~ ("^(" lonly ")$")) continue
    key = p ":" $3 ":" TN[k]
    if (!(key in seen)) { seen[key] = 1; print key }
  }
}'

# Case 3: Status in the pagecheck package sends without calling the loopback test.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
STATUS_AWK='
$1 == "T" && $2 ~ ENVIRON["PC_RE"] && $4 == "Status" {
  if ($5 ~ /^func /) n++
  if (n == 0) next
  t = nodecl($5)
  if (t ~ ENVIRON["SEND_RE"]) sends[n] = 1
  if (t ~ ("(^|[^A-Za-z0-9_])" lt "\\(")) calls[n] = 1
}
END {
  if (n == 0) print "the pagecheck package has no Status function"
  for (i = 1; i <= n; i++) if (sends[i] && !calls[i]) print "Status sends without calling " lt
}'

# Case 4: a controller function uses a probe, directly or through a name that holds one, with no probes call earlier.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
CONTROLLER_AWK='
function decl(t,   d, nm, a, cnt, i, any, w) {
  d = t; sub(/^func (\([^)]*\) )?/, "", d)
  nm = d; sub(/\(.*/, "", nm); declared[nm] = 1
  sub(/^[^(]*\(/, "", d)
  cnt = splitargs(inparens(d, 1), a); any = 0
  for (i = 1; i <= cnt; i++) if (a[i] ~ / /) any = 1
  for (i = 1; i <= cnt; i++) { w = a[i]; sub(/ .*/, "", w); PAR[nm, i - 1] = any ? w : "" }
}
function markprobes(n, t,   r, base, m, lead, k, key) {
  r = t; base = 0
  while (match(r, /(^|[^A-Za-z0-9_])probes\(/)) {
    m = substr(r, RSTART, RLENGTH); lead = (m ~ /^probes\(/) ? 0 : 1
    key = P[n] SUBSEP F[n]; k = L[n] * 10000 + base + RSTART + lead
    if (!(key in first) || k < first[key]) first[key] = k
    base += RSTART + lead + 5; r = substr(r, RSTART + lead + 6)
  }
}
function scan(n,   h) {
  NT = 0
  addtok(S[n], "(^|[^A-Za-z0-9_.])(" Q[n] ")\\.(" pn ")([^A-Za-z0-9_]|$)", "p")
  if (D[n]) addtok(S[n], "(^|[^A-Za-z0-9_.])(" pn ")([^A-Za-z0-9_]|$)", "p")
  if (HELD != "") addtok(S[n], "(^|[^A-Za-z0-9_])(" HELD ")([^A-Za-z0-9_]|$)", "h")
}
function ctx(n, k,   s, pre, m, cal) {
  s = S[n]
  if (substr(s, TE[k], 1) == "(") return "use"
  pre = substr(s, 1, TS[k] - 1); sub(/[A-Za-z0-9_.]*$/, "", pre)
  if (pre ~ /[A-Za-z_][A-Za-z0-9_]*[ ]*(:=|:|=)[ ]*$/ && pre !~ /[=!<>]=[ ]*$/) {
    m = pre; sub(/[ ]*(:=|:|=)[ ]*$/, "", m); sub(/^.*[^A-Za-z0-9_]/, "", m); HOLD = m; return "hold"
  }
  cal = callee_of(pre)
  if (cal == "") return ""
  if (cal in declared) { HOLD = ((cal SUBSEP CIDX) in PAR) ? PAR[cal, CIDX] : ""; return "hold" }
  return "use"
}
function buildheld(   h) {
  HELD = ""
  for (h in held) HELD = HELD (HELD == "" ? "" : "|") h
}
$1 == "I" { if ($3 == ".") dot[$2] = 1; else if ($3 != "_") qa[$2] = qa[$2] "|" $3; next }
$1 == "T" && $2 ~ ENVIRON["CTRL_RE"] {
  n++; P[n] = $2; L[n] = $3 + 0; F[n] = $4
  if ($5 ~ /^func /) decl($5)
  S[n] = nodecl($5); Q[n] = "pagecheck" qa[$2]; D[n] = dot[$2]
  markprobes(n, S[n])
}
END {
  for (pass = 0; pass < 8; pass++) {
    changed = 0; buildheld()
    for (i = 1; i <= n; i++) {
      scan(i)
      for (k = 1; k <= NT; k++)
        if (ctx(i, k) == "hold" && HOLD != "" && HOLD != "_" && !(HOLD in held)) { held[HOLD] = 1; changed = 1 }
    }
    if (!changed) break
  }
  buildheld()
  for (i = 1; i <= n; i++) {
    if (F[i] == "") continue
    scan(i)
    for (k = 1; k <= NT; k++) {
      if (ctx(i, k) != "use") continue
      key = P[i] SUBSEP F[i]
      if ((key in first) && first[key] < L[i] * 10000 + TS[k]) continue
      out = P[i] ":" L[i] ":" TN[k] " in " F[i]
      if (!(out in seen)) { seen[out] = 1; print out }
    }
  }
}'

# Case 6: the ownership evidence names probes uses, in code, across every probes function of the controller package.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
OWNERSHIP_AWK='
$1 == "T" && $2 ~ ENVIRON["CTRL_RE"] && $4 == "probes" { body = body " " $5 }
END {
  n = split(names, a, " ")
  for (i = 1; i <= n; i++) if (body !~ ("(^|[^A-Za-z0-9_])" a[i] "([^A-Za-z0-9_]|$)")) print a[i]
}'

# Case 8: a reference to the public address probe outside the route checker file.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
PUBLIC_AWK='
$1 == "T" && $2 !~ ENVIRON["RC_RE"] {
  if ($2 != cur) { cur = $2; inif = 0 }
  t = nodecl($5)
  if (inif) {
    if (t ~ /^[ ]*[}]/) inif = 0
    if (t ~ ("^[ ]*" n "\\(")) next
  } else if (t ~ /interface[ ]*[{][ ]*$/) inif = 1
  gsub(/interface[ ]*[{][^}]*[}]/, "", t)
  if (t ~ ("^[ ]*" n "[ ]+func([^A-Za-z0-9_]|$)")) next
  if (t ~ ("(^|[^A-Za-z0-9_])" n "([^A-Za-z0-9_]|$)")) print $2 ":" $3
}'

# Case 11 (declaration): the zero-based position of the parameter named probe in the Check declaration.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
CHECKDECL_AWK='
$1 == "T" && $2 ~ ENVIRON["RC_RE"] && $5 ~ /^func (\([^)]*\) )?Check\(/ {
  t = $5; sub(/^func (\([^)]*\) )?Check\(/, "", t)
  cnt = splitargs(inparens(t, 1), a)
  for (i = 1; i <= cnt; i++) { w = a[i]; sub(/ .*/, "", w); if (w == "probe") { print i - 1; exit } }
}'

# Case 11 (calls): each Check call of the route book passes the probe flag only as the job probe rule test.
# shellcheck disable=SC2016 # awk programs are single quoted on purpose
BOOK_AWK='
function istest(e) {
  return e ~ (field "[ ]*!=[ ]*nil") && e ~ (field "\\([ ]*[^) ]") && e !~ /[|][|]/ && e !~ /(^|[^A-Za-z0-9_])true([^A-Za-z0-9_]|$)/
}
function isguard(h,   r, base, last) {
  r = h; base = 0; last = 0
  while (match(r, /(^|[^A-Za-z0-9_])if /)) { last = base + RSTART; r = substr(r, RSTART + RLENGTH); base += RSTART + RLENGTH - 1 }
  return last > 0 && substr(h, last) ~ (field "\\([ ]*[^) ]")
}
function guarded(s, pos,   i, c, lb, g, sp, st) {
  lb = 0; g = 0; sp = 0
  for (i = 1; i < pos; i++) {
    c = substr(s, i, 1)
    if (c == "{") { st[++sp] = isguard(substr(s, lb + 1, i - lb - 1)); g += st[sp]; lb = i }
    else if (c == "}") { if (sp > 0) g -= st[sp--]; lb = i }
  }
  return g > 0
}
function assigned(s, re,   r, base, rhs, pos, rs, rl) {
  r = s; base = 0
  while (match(r, re)) {
    rs = RSTART; rl = RLENGTH
    pos = base + rs + rl - 1; rhs = valueof(s, pos); NASSIGN++
    if (rhs == "false" || istest(rhs)) { }
    else if (rhs == "true" && guarded(s, pos)) { }
    else BAD = BAD " [" v " = " rhs "]"
    base += rs + rl - 1; r = substr(r, rs + rl)
  }
}
function vartest(s, name) {
  v = name; NASSIGN = 0; BAD = ""
  assigned(s, "(^|[^A-Za-z0-9_.])" name "[ ]*:?=[^=]")
  assigned(s, "(^|[^A-Za-z0-9_.])var " name "[^=;{}]*=[^=]")
  if (NASSIGN == 0) return "the variable " name " is never assigned the probe rule test"
  return BAD == "" ? "" : "the variable " name " is assigned something other than the test:" BAD
}
function verdict(e, s) {
  if (e == "false") return ""
  if (e == "true") return "passes the constant true"
  if (istest(e)) return ""
  if (e ~ /^[A-Za-z_][A-Za-z0-9_]*$/) return vartest(s, e)
  return "passes a value that does not ask the probe rule: " e
}
function judge(s, open,   cnt, a, j, flag, named, pos) {
  cnt = splitargs(inparens(s, open + 1), a); flag = ""; named = 0
  for (j = 1; j <= cnt; j++)
    if (match(a[j], "(^|[^A-Za-z0-9_.])" field "[ ]*:")) { flag = valueof(a[j], RSTART + RLENGTH); named = 1 }
  if (!named) { pos = (idx == "") ? cnt : idx + 1; flag = (pos <= cnt) ? a[pos] : "" }
  return verdict(flag, s)
}
$1 == "T" && $2 ~ ENVIRON["RB_RE"] && $4 != "" {
  x = trim(nodecl($5)); if (x == "") next
  k = $2 SUBSEP $4
  if (!(k in B)) { B[k] = x; last[k] = x; next }
  B[k] = B[k] ((last[k] ~ /[]A-Za-z0-9_)}"`]$/) ? " ; " : " ") x; last[k] = x
}
END {
  for (k in B) {
    r = B[k]; base = 0
    while (match(r, /(^|[^A-Za-z0-9_])Check\(/)) {
      rs = RSTART; rl = RLENGTH
      why = judge(B[k], base + rs + rl - 1)
      if (why != "") { split(k, kk, SUBSEP); print kk[1] " " kk[2] ": " why }
      base += rs + rl - 1; r = substr(r, rs + rl)
    }
  }
}'

# Run one awk program with the shared functions over the normalized evidence on stdin.
ax() {
  local prog="$1"
  shift
  awk -F'\t' "$@" "${AWKLIB}"$'\n'"${prog}"
}
# alt: names one per line or space separated, joined as a regular expression alternation.
alt() { tr '\n' ' ' | sed 's/^ *//; s/ *$//; s/  */|/g'; }
# report <case> <what> <lines>: one failure per evidence line.
report() {
  local l
  while IFS= read -r l; do
    [ -n "${l}" ] && arch_fail "$1" "$2 ${l}"
  done <<<"$3"
}

RAW="$(arch_read_go_functions)" || RAW=""
if [ -z "${RAW}" ]; then
  for c in probe-outside-the-controller loopback-probe-skips-the-loopback-test probe-without-asking \
    probes-skips-the-ownership-check public-probe-outside-the-route-checker; do
    arch_fail "${c}" "the tree holds no Go source to read"
  done
  arch_done
fi
NORM="$(awk "${NORMALIZE}" <<<"${RAW}")"

CTRL_RE="$(arch_path_re controller-package)"
PC_RE="$(arch_path_re pagecheck-package)"
FWD_RE="$(arch_path_re forward-checker)"
RC_RE="$(arch_path_re route-checker)"
RB_RE="$(arch_path_re route-book)"
EXCL_RE="${CTRL_RE}|${PC_RE}"
export CTRL_RE PC_RE FWD_RE RC_RE RB_RE EXCL_RE
PROBES="$(arch_define probe-functions)"
PN="$(alt <<<"${PROBES}")"
LONLY="$(arch_define loopback-only-probes | alt)"
LTEST="$(arch_define loopback-test)"
OWN="$(arch_define ownership-evidence)"
PUB="$(arch_define public-probe)"
FIELD="$(arch_define route-probe-rule)"

SENDERS="$(ax "${SENDERS_AWK}" <<<"${NORM}")"
SEND_ALL="$(awk '{ print $1 }' <<<"${SENDERS}" | alt)"
SEND_EXP="$(awk '$2 == "E" { print $1 }' <<<"${SENDERS}" | alt)"
SEND_RE='\.(Do|Get|Head|Post|RoundTrip|Dial[A-Za-z]*)\('
[ -z "${SEND_ALL}" ] || SEND_RE="${SEND_RE}|(^|[^A-Za-z0-9_])(${SEND_ALL})\\("
export SEND_RE

# probe-outside-the-controller (and the forward checker allowance loopback-only-probes-may-be-asked-by-the-forward-checker,
# honored here: Status and Note are skipped in the forward checker, Reach is not)
out="$(ax "${OUTSIDE_AWK}" -v "names=${PN}${SEND_EXP:+|${SEND_EXP}}" -v "pn=${PN}" -v "lonly=${LONLY}" <<<"${NORM}")"
report probe-outside-the-controller "refers to a probe function:" "${out}"

# loopback-probe-skips-the-loopback-test
out="$(ax "${STATUS_AWK}" -v "lt=${LTEST}" <<<"${NORM}")"
report loopback-probe-skips-the-loopback-test "in the pagecheck package:" "${out}"

# probe-without-asking (probes-earlier-is-line-order is how earlier is judged: by line and column, not by flow)
out="$(ax "${CONTROLLER_AWK}" -v "pn=${PN}" <<<"${NORM}")"
report probe-without-asking "uses a probe with no call of probes earlier:" "${out}"

# probes-skips-the-ownership-check (probes-of-the-controller-package-only: only probes of the controller package is read)
out="$(ax "${OWNERSHIP_AWK}" -v "names=${OWN}" <<<"${NORM}")"
report probes-skips-the-ownership-check "probes does not use, in code, the ownership evidence name" "${out}"

# public-probe-outside-the-route-checker (public-probe-declaration-is-not-a-reference: a method spec in an interface is skipped;
# route-checker-may-call-the-public-probe: the route checker file is not read)
out="$(ax "${PUBLIC_AWK}" -v "n=${PUB}" <<<"${NORM}")"
report public-probe-outside-the-route-checker "refers to ${PUB}:" "${out}"

# route-book-probes-without-the-rule (route-book-may-pass-false: a constant false is honored;
# route-book-flag-from-a-nested-test: a true set inside ifs that call the rule is honored;
# route-book-flag-falls-back-to-last: with no Check declaration the last argument is the flag)
IDX="$(ax "${CHECKDECL_AWK}" <<<"${NORM}")"
out="$(ax "${BOOK_AWK}" -v "field=${FIELD}" -v "idx=${IDX}" <<<"${NORM}")"
report route-book-probes-without-the-rule "the Check call of the route book:" "${out}"
arch_done
