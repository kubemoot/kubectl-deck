#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-functions and go-code readers; awk passes that resolve pagecheck imports and balanced call arguments judge the evidence
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"

FUNCS="$(arch_read_go_functions)" || { arch_fail "no Go source to read"; arch_done; }
CTRL_RE="$(arch_path_re controller-package)"
PC_RE="$(arch_path_re pagecheck-package)"
FWD_RE="$(arch_path_re forward-checker)"
US=$'\037'

# tabbed: ./path:line:[fn] text  ->  path US line US fn US text (US is the unit separator, as a Go line may start with tabs), a trailing comment dropped.
tabbed() { sed -E 's/^([^:]+):([0-9]+):\[([^]]*)\] ?/\1\x1f\2\x1f\3\x1f/; s/[[:space:]]\/\/.*$//'; }
# in_tree <filter...>: the function lines that pass the path filters, tabbed.
in_tree() { printf '%s\n' "${FUNCS}" | "$@" | tabbed; }
# report <case>: one failure per line on standard input.
report() { local line; while IFS= read -r line; do [ -z "${line}" ] || arch_fail "$1" "${line}"; done; }
# has_word <text> <name> [suffix]: the name stands as a whole word in the text.
has_word() { grep -Eq "(^|[^A-Za-z0-9_])$2${3:-([^A-Za-z0-9_]|\$)}" <<<"$1"; }
# body_of <function>: the lines of the named function in the tabbed rows on standard input.
body_of() { awk -F"${US}" -v f="$1" '$3 == f { print $4 }'; }

# The pagecheck imports of each file, and the references they allow: a reference by package name, alias or dot import.
IFS= read -r -d '' COMMON <<'AWK'
function newfile() { cur = $1; delete quals; quals["pagecheck"] = 1; dot = 0 }
function imports(t,   a) {
  if (t !~ /"[^"]*\/pagecheck"/) return
  sub(/^[[:space:]]*import[[:space:]]+/, "", t)
  if (!match(t, /^[[:space:]]*(\.|[A-Za-z_][A-Za-z0-9_]*)[[:space:]]+"/)) return
  a = substr(t, RSTART, RLENGTH); gsub(/[[:space:]"]/, "", a)
  if (a == ".") dot = 1; else quals[a] = 1
}
function qref(t, names,   q, m, nx) {
  for (q in quals) {
    if (!match(t, "(^|[^A-Za-z0-9_.])" q "\\.(" names ")")) continue
    m = substr(t, RSTART, RLENGTH); nx = substr(t, RSTART + RLENGTH, 1)
    if (nx ~ /[A-Za-z0-9_]/) continue
    NAME = m; sub(/^.*\./, "", NAME); CALL = (nx == "("); return RSTART
  }
  return 0
}
function dref(t, names,   m) {
  if (!dot || t ~ /^func /) return 0
  if (!match(t, "(^|[^A-Za-z0-9_.])(" names ")([(,)]|$)")) return 0
  m = substr(t, RSTART, RLENGTH); CALL = (m ~ /\($/)
  NAME = m; gsub(/[^A-Za-z0-9_]/, "", NAME); return RSTART
}
function ref(t, names,   c) { c = qref(t, names); return c ? c : dref(t, names) }
function mcall(t, names) {
  if (!match(t, "\\.(" names ")\\([[:space:]]*($|[^[:space:])])")) return 0
  NAME = substr(t, RSTART + 1, RLENGTH - 1); sub(/\(.*$/, "", NAME); return RSTART
}
AWK

# The exported pagecheck functions that send a request, directly or through a function that does.
IFS= read -r -d '' SENDS_AWK <<'AWK'
$3 == "" { next }
$4 ~ /^func [A-Z]/ { exported[$3] = 1 }
$4 ~ /\.Do\(|http\.(Get|Head|Post|PostForm)\(/ { sends[$3] = 1 }
{ t = $4; while (match(t, /[A-Za-z_][A-Za-z0-9_]*\(/)) { calls[$3 SUBSEP substr(t, RSTART, RLENGTH - 1)] = 1; t = substr(t, RSTART + RLENGTH) } }
END {
  do {
    grew = 0
    for (k in calls) { split(k, p, SUBSEP); if (sends[p[2]] && !sends[p[1]]) { sends[p[1]] = 1; grew = 1 } }
  } while (grew)
  for (f in exported) if (sends[f]) print f
}
AWK

# References to a probe function outside the controller and pagecheck packages; the forward checker may use Status and Note.
IFS= read -r -d '' REFS_AWK <<'AWK'
BEGIN {
  FS = "\037"; s = ENVIRON["S"]; sx = (s == "" ? "" : "|" s)
  all = "Reach|Status|Note" sx; fwdnames = "Reach" sx
}
$1 != cur { newfile() }
{
  imports($4)
  fw = ($1 ~ ENVIRON["FWD"])
  if (ref($4, fw ? fwdnames : all) || mcall($4, fw ? "Reach" : "Reach|Status|Note")) print $1 ":" $2 ": " $4
}
AWK

# The controller: every use of a probe function, held or named, needs a call of probes earlier in the same function.
IFS= read -r -d '' CTRL_AWK <<'AWK'
function store(t, c,   pre, k, g, args) {
  pre = substr(t, 1, c)
  if (match(pre, /[A-Za-z_][A-Za-z0-9_]*[[:space:]]*(:=|=|:)[[:space:]]*$/)) {
    k = substr(pre, RSTART, RLENGTH); sub(/[[:space:]]*(:=|=|:)[[:space:]]*$/, "", k); held[k] = 1
  } else if (match(pre, /[A-Za-z_][A-Za-z0-9_]*\(([^()]*,)?[[:space:]]*$/)) {
    k = substr(pre, RSTART, RLENGTH); g = k; sub(/\(.*$/, "", g); args = k; sub(/^[^(]*\(/, "", args)
    passed[g, gsub(/,/, ",", args)] = 1
  }
}
function pname(sig, fname, idx,   i, d, c, k, seg) {
  if (!match(sig, "^func (\\([^)]*\\) )?" fname "\\(")) return ""
  d = 1; k = 0; seg = ""
  for (i = RSTART + RLENGTH; i <= length(sig) && d > 0; i++) {
    c = substr(sig, i, 1)
    if (c ~ /[([{]/) d++; else if (c ~ /[])}]/) d--
    if (d == 1 && c == ",") { k++; continue }
    if (k == idx && d > 0) seg = seg c
  }
  sub(/^[[:space:]]+/, "", seg); sub(/[[:space:]].*$/, "", seg); return seg
}
function hcall(t,   k, best, re) {
  best = 0
  if (t ~ /^func /) return 0
  for (k in held) {
    re = "(^|[^A-Za-z0-9_" (k ~ /^(Reach|Status|Note)$/ ? "." : "") "])" k "\\("
    if (match(t, re) && (best == 0 || RSTART < best)) best = RSTART
  }
  return best
}
BEGIN { FS = "\037" }
$1 != cur { newfile() }
{
  n++; P[n] = $1; L[n] = $2; F[n] = $3; T[n] = $4; imports($4)
  c = ref($4, "Reach|Status|Note")
  if (c && CALL) QC[n] = c; else if (c) store($4, c)
  if ($3 != "" && $4 ~ /^func /) decl[$3] = $4
  if (match($4, /(^|[^A-Za-z0-9_])probes\(/)) { k = P[n] SUBSEP F[n]; p = L[n] * 1000 + RSTART; if (!(k in first) || p < first[k]) first[k] = p }
}
END {
  for (key in passed) { split(key, a, SUBSEP); if (a[1] in decl) held[pname(decl[a[1]], a[1], a[2])] = 1 }
  for (i = 1; i <= n; i++) {
    u = QC[i]; h = hcall(T[i])
    if (h && (!u || h < u)) u = h
    if (!u) continue
    k = P[i] SUBSEP F[i]
    if (!(k in first) || first[k] >= L[i] * 1000 + u) print P[i] ":" L[i] ": " F[i] " uses a probe function without calling probes first: " T[i]
  }
}
AWK

# The route book: the probing flag of each Check call must test the job's probe rule and call it.
IFS= read -r -d '' BOOK_AWK <<'AWK'
function trim(s) { gsub(/^[[:space:]]+|[[:space:]]+$/, "", s); return s }
function between(s, i,   d, c, j) {
  d = 0
  for (j = i; j <= length(s); j++) {
    c = substr(s, j, 1)
    if (c ~ /[([{]/) d++; else if (c ~ /[])}]/ && --d == 0) return substr(s, i + 1, j - i - 1)
  }
  return ""
}
function split_top(s, out,   i, c, d, n, cur) {
  n = 1; d = 0; cur = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c ~ /[([{]/) d++; else if (c ~ /[])}]/) d--
    if (c == "," && d == 0) { out[n++] = cur; cur = ""; continue }
    cur = cur c
  }
  out[n] = cur; return n
}
function field(arg,   v, i, c, d) {
  if (arg !~ /\{/ || !match(arg, "(^|[^A-Za-z0-9_.])" rule "[[:space:]]*:")) return ""
  v = ""; d = 0
  for (i = RSTART + RLENGTH; i <= length(arg); i++) {
    c = substr(arg, i, 1)
    if (c ~ /[([{]/) d++; else if (c ~ /[])}]/ && --d < 0) break
    if (c == "," && d == 0) break
    v = v c
  }
  return trim(v)
}
function resolve(v, f,   b, out) {
  if (v !~ /^[A-Za-z_][A-Za-z0-9_]*$/ || v == "true" || v == "false") return v
  b = body[f]; out = v
  while (match(b, "(^|[^A-Za-z0-9_.])" v "[[:space:]]*:?=[^=\n][^\n]*")) { out = out " " substr(b, RSTART, RLENGTH); b = substr(b, RSTART + RLENGTH) }
  return out
}
function flagexpr(a, f,   n, i, parts, v) {
  n = split_top(a, parts)
  for (i = 1; i <= n; i++) if ((v = field(parts[i])) != "") return resolve(v, f)
  return resolve(trim(parts[n]), f)
}
function asks(e,   tested, called) {
  tested = (e ~ ("(^|[^A-Za-z0-9_])" rule "[[:space:]]*[!=]=[[:space:]]*nil|nil[[:space:]]*[!=]=[[:space:]]*[A-Za-z0-9_.]*" rule))
  called = (e ~ ("(^|[^A-Za-z0-9_])" rule "\\("))
  return tested && called
}
function judge(f,   b, p, flag) {
  b = body[f]
  while ((p = index(b, ".Check(")) > 0) {
    flag = flagexpr(between(b, p + 6), f)
    b = substr(b, p + 7)
    if (!asks(flag)) { gsub(/\n/, " ", flag); print file[f] ": " f " calls Check with probing that does not test and ask the job's " rule " rule: " flag }
  }
}
BEGIN { FS = "\037"; rule = ENVIRON["RULE_NAME"] }
$3 != "" { body[$3] = body[$3] "\n" $4; file[$3] = $1 }
END { for (f in body) judge(f) }
AWK

SENDING="$(in_tree arch_in "${PC_RE}" | awk -F"${US}" "${SENDS_AWK}" | paste -sd'|')"

# [probe-outside-the-controller]: a reference outside the controller and pagecheck packages, by package name, alias, dot
# import, method call with an argument, or another exported pagecheck function that sends.
# [loopback-only-probes-may-be-asked-by-the-forward-checker]: honored here, the forward checker's Status and Note are left out.
printf '%s\n' "${FUNCS}" | arch_out "${CTRL_RE}" | arch_out "${PC_RE}" | tabbed |
  FWD="${FWD_RE}" S="${SENDING}" awk "${COMMON}${REFS_AWK}" | report probe-outside-the-controller

# [loopback-probe-skips-the-loopback-test]: Status in pagecheck calls the loopback test.
loopback_test="$(arch_define loopback-test)"
status="$(in_tree arch_in "${PC_RE}" | body_of Status)"
if [ -z "${status}" ]; then
  arch_fail loopback-probe-skips-the-loopback-test "the pagecheck package has no Status function"
elif ! has_word "${status}" "${loopback_test}" '\('; then
  arch_fail loopback-probe-skips-the-loopback-test "Status in the pagecheck package does not call ${loopback_test}"
fi

# [probe-without-asking]: a controller function uses a probe function without calling probes earlier in its text.
CTRL_ROWS="$(in_tree arch_in "${CTRL_RE}")"
awk "${COMMON}${CTRL_AWK}" <<<"${CTRL_ROWS}" | report probe-without-asking

# [probes-skips-the-ownership-check]: the probes function uses every ownership evidence name.
probes="$(body_of probes <<<"${CTRL_ROWS}")"
read -ra evidence <<<"$(arch_define ownership-evidence)"
if [ -z "${probes}" ]; then
  arch_fail probes-skips-the-ownership-check "the controller package has no probes function"
else
  for name in "${evidence[@]}"; do
    has_word "${probes}" "${name}" || arch_fail probes-skips-the-ownership-check "probes does not use ${name}"
  done
fi

# [public-probe-outside-the-route-checker]: the public address probe is named only in the route checker file.
# [route-checker-may-call-the-public-probe]: honored here, the route checker file is not read.
public_probe="$(arch_define public-probe)"
arch_read_go_code "(^|[^A-Za-z0-9_])${public_probe}([^A-Za-z0-9_]|\$)" | arch_out "$(arch_path_re route-checker)" |
  sed -E 's/[[:space:]]\/\/.*$//' | grep -E "(^|[^A-Za-z0-9_])${public_probe}([^A-Za-z0-9_]|\$)" |
  grep -Ev '^[^:]+:[0-9]+:func ' | report public-probe-outside-the-route-checker

# [route-book-probes-without-the-rule]: not judged where there is no route book file.
book="$(in_tree arch_in "$(arch_path_re route-book)")"
if [ -n "${book}" ]; then
  RULE_NAME="$(arch_define route-probe-rule)" awk "${BOOK_AWK}" <<<"${book}" | report route-book-probes-without-the-rule
fi
arch_done
