#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions once, then awk passes over its lines: one for the pagecheck package (which exported functions send, and what Status does), one for references outside the controller, one for the controller (probes asked before a probe is used, and what probes reads)
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"

# Shared awk prelude: parse one evidence line into path, ln, fn, t (code with strings and trailing comment removed),
# and remember the pagecheck and portcheck import names of each file.
read -r -d '' AWK_PARSE <<'AWK' || true
function parse(   head, h, pkg, name, rest) {
  if (!match($0, /^[^:]*:[0-9]+:\[[^]]*\] ?/)) return 0
  head = substr($0, 1, RLENGTH); t = substr($0, RLENGTH + 1)
  split(head, h, ":"); path = h[1]; ln = h[2] + 0
  fn = h[3]; sub(/^\[/, "", fn); sub(/\].*/, "", fn)
  if (t ~ /^[[:space:]]*(import[[:space:]]+)?([A-Za-z_.][A-Za-z0-9_]*[[:space:]]+)?"[^"]*\/internal\/(pagecheck|portcheck)"/) {
    pkg = (t ~ /\/portcheck"/) ? "portcheck" : "pagecheck"
    name = t; sub(/^[[:space:]]*(import[[:space:]]+)?/, "", name)
    if (name ~ /^"/) name = pkg; else sub(/[[:space:]].*$/, "", name)
    if (name == ".") dot[path] = dot[path] " " pkg
    else if (name != "_") { alist[path] = alist[path] " " name; pkgof[path, name] = pkg }
  }
  gsub(/"[^"]*"/, "\"\"", t); gsub(/`[^`]*`/, "``", t); sub(/[ \t]+\/\/.*$/, "", t)
  decl = t
  if (match(t, /^func ([(][^)]*[)] )?[A-Za-z_][A-Za-z0-9_]*/)) { head = substr(t, 1, RLENGTH); sub(/[A-Za-z_][A-Za-z0-9_]*$/, "", head); t = head substr(t, RLENGTH + 1) }
  return 1
}
function qual(name, al) { return match(t, "(^|[^A-Za-z0-9_.])" al "\\." name "([^A-Za-z0-9_]|$)") }
function bare(name) { return match(t, "(^|[^A-Za-z0-9_.])" name "([^A-Za-z0-9_]|$)") }
AWK

# Pagecheck package: which functions send (a call named Do, Get, Head, Post, RoundTrip, Dial, DialContext or DialTimeout
# on a value, or a call of a function that sends), and Status: it must call the loopback test before anything that sends.
read -r -d '' AWK_PAGECHECK <<'AWK' || true
function note(nm, pre, col) {
  if (pre == "." && index(" Do Get Head Post RoundTrip Dial DialContext DialTimeout ", " " nm " ") > 0) direct[fn] = 1
  else edge[fn SUBSEP nm] = 1
  if (fn == "Status") { nt++; tn[nt] = nm; tp[nt] = pre; tpos[nt] = ln * 10000 + col; tpath[nt] = path }
}
function tokens(   s, base, nm, pre) {
  s = t; base = 0
  while (match(s, /[A-Za-z_][A-Za-z0-9_]*\(/)) {
    nm = substr(s, RSTART, RLENGTH - 1)
    pre = (RSTART > 1) ? substr(s, RSTART - 1, 1) : " "
    note(nm, pre, base + RSTART)
    base += RSTART + RLENGTH - 1
    s = substr(s, RSTART + RLENGTH)
  }
}
function closure(   changed, e, x, f) {
  for (f in fns) if (direct[f]) snd[f] = 1
  changed = 1
  while (changed) {
    changed = 0
    for (e in edge) { split(e, x, SUBSEP); if (fns[x[1]] && !snd[x[1]] && snd[x[2]]) { snd[x[1]] = 1; changed = 1 } }
  }
}
function judge(p,   i, lb, fs) {
  lb = 0; fs = 0
  for (i = 1; i <= nt; i++) {
    if (tpath[i] != p) continue
    if (tn[i] == ENVIRON["LOOP"] && (!lb || tpos[i] < lb)) lb = tpos[i]
    if (tn[i] != "Status" && (snd[tn[i]] || (tp[i] == "." && direct["Status"])) && (!fs || tpos[i] < fs)) fs = tpos[i]
  }
  if (!lb) print "FAIL Status in " p " never calls " ENVIRON["LOOP"]
  else if (fs && fs < lb) print "FAIL Status in " p " sends before it calls " ENVIRON["LOOP"]
}
{ if (!parse()) next
  if (fn != "") { fns[fn] = 1; if (fn == "Status") hasstatus[path] = 1; tokens() }
}
END {
  closure()
  for (f in snd) if (snd[f] == 1 && f ~ /^[A-Z]/) print "SEND " f
  n = 0
  for (p in hasstatus) { n++; judge(p) }
  if (!n) print "FAIL pagecheck has no Status function"
}
AWK

# Sources outside the controller and pagecheck packages: a reference to a probe function.
read -r -d '' AWK_OUTSIDE <<'AWK' || true
function allowed(name) { return (path ~ ENVIRON["FWD_RE"]) && index(" " ENVIRON["ALLOW"] " ", " " name " ") > 0 }
function meth(name) { return match(t, "\\." name "\\(([[:space:]]*[^[:space:])]|[[:space:]]*$)") }
function scan(names, al, dotted,   L, n, k) {
  n = split(names, L, " ")
  for (k = 1; k <= n; k++) if (dotted ? bare(L[k]) : qual(L[k], al)) hit[L[k]] = 1
}
function refs(   al, na, a, pkg, nd, dp) {
  na = split(alist[path], al, " ")
  for (a = 1; a <= na; a++) scan(pkgof[path, al[a]] == "pagecheck" ? PCN : ENVIRON["PROBES"], al[a], 0)
  nd = split(dot[path], dp, " ")
  for (a = 1; a <= nd; a++) scan(dp[a] == "pagecheck" ? PCN : ENVIRON["PROBES"], "", 1)
  na = split(ENVIRON["PROBES"], al, " ")
  for (a = 1; a <= na; a++) if (meth(al[a])) hit[al[a]] = 1
}
BEGIN { PCN = ENVIRON["PROBES"] " " ENVIRON["SENDS"] }
{ if (!parse()) next
  split("", hit)
  refs()
  for (name in hit) if (!allowed(name)) print path ":" ln ": reference to " name
}
AWK

# Controller package: probes asked before a probe is used, and what probes reads.
read -r -d '' AWK_CONTROLLER <<'AWK' || true
function valueref(p,   before, nm, j, ch, depth, commas) {
  before = substr(t, 1, p - 1)
  if (match(before, /[A-Za-z_][A-Za-z0-9_]*[ \t]*(:=|=|:)[ \t]*$/)) {
    nm = substr(before, RSTART, RLENGTH); sub(/[ \t]*(:=|=|:)[ \t]*$/, "", nm); held[nm] = 1; return
  }
  depth = 0; commas = 0
  for (j = length(before); j >= 1; j--) {
    ch = substr(before, j, 1)
    if (ch == ")") depth++
    else if (ch == "(") { if (depth == 0) break; depth-- }
    else if (ch == "," && depth == 0) commas++
  }
  if (j >= 1 && match(substr(before, 1, j - 1), /[A-Za-z_][A-Za-z0-9_]*$/)) {
    np++; pname[np] = substr(before, RSTART, RLENGTH); pidx[np] = commas
  }
}
function probeat(names, al, dotted,   L, n, k, last, p) {
  n = split(names, L, " ")
  for (k = 1; k <= n; k++) {
    if (!(dotted ? bare(L[k]) : qual(L[k], al))) continue
    last = substr(t, RSTART + RLENGTH - 1, 1)
    if (last == "(") continue
    p = RSTART + (substr(t, RSTART, 1) ~ /[A-Za-z0-9_]/ ? 0 : 1)
    valueref(p)
  }
}
function collect(   al, na, a, nd, dp, p) {
  na = split(alist[path], al, " ")
  for (a = 1; a <= na; a++) if (pkgof[path, al[a]] == "pagecheck") probeat("Reach Status Note", al[a], 0)
  nd = split(dot[path], dp, " ")
  for (a = 1; a <= nd; a++) if (dp[a] == "pagecheck") probeat("Reach Status Note", "", 1)
  if (match(t, /\.InspectPublic([^A-Za-z0-9_(]|$)/)) valueref(RSTART + 1)
}
function resolve(   i, k, j, s, d, depth, ch, cur, params, np2, first) {
  for (i = 1; i <= np; i++) for (k = 1; k <= nl; k++) {
    if (LF[k] != pname[i] || LD[k] !~ /^func /) continue
    s = substr(LD[k], index(LD[k], pname[i] "(") + length(pname[i]) + 1)
    depth = 0; cur = ""; np2 = 0; params[0] = ""
    for (j = 1; j <= length(s); j++) {
      ch = substr(s, j, 1)
      if (ch == ")" && depth == 0) break
      if (ch == "(") depth++
      if (ch == ")") depth--
      if (ch == "," && depth == 0) { params[np2++] = cur; cur = ""; continue }
      cur = cur ch
    }
    params[np2] = cur
    first = params[pidx[i]]; sub(/^[ \t]+/, "", first); sub(/[ \t].*$/, "", first)
    if (first != "") held[first] = 1
  }
}
function usepos(   al, na, a, nd, dp, h, best, c) {
  best = 0
  na = split(alist[path], al, " ")
  for (a = 1; a <= na; a++) if (pkgof[path, al[a]] == "pagecheck") best = low(best, "(^|[^A-Za-z0-9_.])" al[a] "\\.(Reach|Status|Note)\\(")
  nd = split(dot[path], dp, " ")
  for (a = 1; a <= nd; a++) {
    if (dp[a] == "pagecheck") best = low(best, "(^|[^A-Za-z0-9_.])(Reach|Status|Note)\\(")
    else best = low(best, "(^|[^A-Za-z0-9_.])InspectPublic\\(")
  }
  best = low(best, "\\.InspectPublic\\(")
  for (h in held) best = low(best, "(^|[^A-Za-z0-9_])" h "\\(")
  return best
}
function low(best, re,   p) {
  if (!match(t, re)) return best
  p = ln * 10000 + RSTART
  return (!best || p < best) ? p : best
}
function askpos() { return match(t, /(^|[^A-Za-z0-9_])probes\(/) ? ln * 10000 + RSTART : 0 }
function judgeorder(   i, key, u, q) {
  for (i = 1; i <= nl; i++) {
    if (LF[i] == "") continue
    t = LT[i]; path = LP[i]; ln = LN[i]; key = path ":" LF[i]
    u = usepos(); q = askpos()
    if (u && (!(key in fu) || u < fu[key])) { fu[key] = u; fl[key] = ln }
    if (q && (!(key in fq) || q < fq[key])) fq[key] = q
  }
  for (key in fu) if (!(key in fq) || fq[key] > fu[key]) print "ASKING " key " line " fl[key] ": uses a probe without calling probes earlier in the function"
}
function judgeown(   i, names, n, k, body, seen) {
  seen = 0; body = ""
  for (i = 1; i <= nl; i++) if (LF[i] == "probes") { seen = 1; body = body "\n" LT[i] }
  if (!seen) { print "OWN the controller package has no probes function"; return }
  n = split(ENVIRON["OWN"], names, " ")
  for (k = 1; k <= n; k++)
    if (body !~ ("(^|[^A-Za-z0-9_])" names[k] "([^A-Za-z0-9_]|$)")) print "OWN probes does not use " names[k]
}
{ if (!parse()) next
  nl++; LP[nl] = path; LN[nl] = ln; LF[nl] = fn; LT[nl] = t; LD[nl] = decl
  collect()
}
END { resolve(); judgeorder(); judgeown() }
AWK

# report <case> <prefix> <evidence>: one arch_fail per evidence line that starts with the prefix.
report() {
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}"
  done < <(grep "^$2 " <<<"$3" | cut -d' ' -f2- | sort)
}

if ! FUNCS="$(arch_read_go_functions)"; then
  for c in ${ARCH_CASES}; do arch_fail "${c}" "no Go source to read"; done
  arch_done
fi
CTRL_RE="$(arch_path_re controller-package)"
PAGE_RE="$(arch_path_re pagecheck-package)"
export FWD_RE PROBES ALLOW LOOP OWN SENDS
FWD_RE="$(arch_path_re forward-checker)"
PROBES="$(arch_define probe-functions)"
ALLOW="$(arch_define loopback-only-probes)"
LOOP="$(arch_define loopback-test)"
OWN="$(arch_define ownership-evidence)"

PAGE_OUT="$(arch_in "${PAGE_RE}" <<<"${FUNCS}" | awk "${AWK_PARSE}${AWK_PAGECHECK}")"
SENDS="$(grep '^SEND ' <<<"${PAGE_OUT}" | cut -d' ' -f2 | tr '\n' ' ')"
OUT_OUT="$(arch_out "${CTRL_RE}" <<<"${FUNCS}" | arch_out "${PAGE_RE}" | awk "${AWK_PARSE}${AWK_OUTSIDE}")"
CTRL_OUT="$(arch_in "${CTRL_RE}" <<<"${FUNCS}" | awk "${AWK_PARSE}${AWK_CONTROLLER}")"

# links-probed-only-when-owned/probe-outside-the-controller
# The allowance loopback-only-probes-may-be-asked-by-the-forward-checker is honored in the awk pass above: a reference
# to Status or Note from the forward checker's path is not reported; a Reach or InspectPublic reference there is.
while IFS= read -r line; do
  [ -n "${line}" ] && arch_fail probe-outside-the-controller "${line}"
done <<<"${OUT_OUT}"

# links-probed-only-when-owned/loopback-only-probes-may-be-asked-by-the-forward-checker
# An allowance: it is never failed.

# links-probed-only-when-owned/loopback-probe-skips-the-loopback-test
report loopback-probe-skips-the-loopback-test FAIL "${PAGE_OUT}"

# links-probed-only-when-owned/probe-without-asking
report probe-without-asking ASKING "${CTRL_OUT}"

# links-probed-only-when-owned/probes-skips-the-ownership-check
report probes-skips-the-ownership-check OWN "${CTRL_OUT}"
arch_done
