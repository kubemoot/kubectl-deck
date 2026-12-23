#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources by function), judged with awk over each function's code lines; one awk pass per case.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

# Shared awk helpers: parse an evidence line, follow the pagecheck import of each file (alias, dot import), mark the
# references to probe names as SOH name STX, and scan one top-level element of a Go argument list.
read -r -d '' awklib <<'AWK_EOF'
function parse(r,   i) {
  i = index(r, ":"); path = substr(r, 1, i - 1); r = substr(r, i + 1)
  i = index(r, ":"); ln = substr(r, 1, i - 1) + 0; r = substr(r, i + 1)
  i = index(r, "]"); fn = substr(r, 2, i - 2); text = substr(r, i + 2)
}
function track(   pre) {
  if (path != curfile) { curfile = path; base = pkg; sub(/^.*\//, "", base); ares = base; dot = 0 }
  if (match(text, "\"([^\"]*/)?" pkg "\"")) {
    pre = substr(text, 1, RSTART - 1)
    sub(/[ \t]+$/, "", pre); sub(/^.*[ \t]/, "", pre)
    if (pre == ".") dot = 1
    else if (pre != "" && pre != "import" && pre != "_") ares = ares "|" pre
  }
}
function mark(t, re,   out, m, lead, trail, nm) {
  out = ""
  while (match(t, re)) {
    m = substr(t, RSTART, RLENGTH)
    lead = (m ~ /^[A-Za-z0-9_]/) ? "" : substr(m, 1, 1)
    trail = (m ~ /[A-Za-z0-9_]$/) ? "" : substr(m, length(m), 1)
    nm = substr(m, 1 + length(lead), length(m) - length(lead) - length(trail))
    sub(/^.*[.]/, "", nm)
    out = out substr(t, 1, RSTART - 1) lead "\001" nm "\002" trail
    t = substr(t, RSTART + RLENGTH)
  }
  return out t
}
function norm(t) {
  t = mark(t, "(^|[^A-Za-z0-9_.])(" ares ")[.](" pnames ")([^A-Za-z0-9_]|$)")
  if (dot) t = mark(t, "(^|[^A-Za-z0-9_.\001])(" pnames ")([^A-Za-z0-9_]|$)")
  return t
}
function scan(s, i,   d, c, q) {
  d = 0; q = ""
  for (; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (q != "") { if (c == "\\" && q == "\"") i++; else if (c == q) q = ""; continue }
    if (c == "\"" || c == "`") { q = c; continue }
    if (c ~ /[(\[{]/) d++
    else if (c ~ /[)\]}]/) { if (d == 0) return i; d-- }
    else if (c == "," && d == 0) return i
  }
  return i
}
AWK_EOF

# report <case>: one arch_fail per non-empty line of standard input
lawk() { local prog="$1"; shift; awk "$@" "${awklib}"$'\n'"${prog}"; }
report() { local l; while IFS= read -r l; do [ -z "${l}" ] || arch_fail "$1" "${l}"; done; }
pkg="$(arch_define pagecheck-package)"
ctl_re="$(arch_path_re controller-package)"
pc_re="$(arch_path_re pagecheck-package)"
probes_names="$(arch_define probe-functions)"

# probe-outside-the-controller
# loopback-only-probes-may-be-asked-by-the-forward-checker: Status and Note are honored in the forward checker
senders="$(arch_in "${pc_re}" <<<"${funcs}" | lawk '
  { parse($0); body[fn] = body[fn] " " text }
  END {
    for (f in body) if (body[f] ~ /[.]Do[(]|http[.](Get|Head|Post|PostForm|NewRequest|NewRequestWithContext)/) send[f] = 1
    do { grew = 0
      for (f in body) if (!(f in send)) for (s in send) if (body[f] ~ ("(^|[^A-Za-z0-9_])" s "[(]")) { send[f] = 1; grew = 1; break }
    } while (grew)
    for (f in send) if (f ~ /^[A-Z]/) print f }')"
names="$(printf '%s\n%s\n' "${probes_names// /$'\n'}" "${senders}" | sort -u | grep -v '^$' | paste -sd'|')"
outside="$(arch_out "${ctl_re}" <<<"${funcs}" | arch_out "${pc_re}")"
ARCH_FC="$(arch_path_re forward-checker)"
export ARCH_FC
report probe-outside-the-controller < <(lawk '
  function hit(nm) {
    if (path ~ ENVIRON["ARCH_FC"] && nm ~ ("^(" lo ")$")) return
    if (!((path ln nm) in seen)) { seen[path ln nm] = 1; print path ":" ln ": refers to the probe function " nm }
  }
  { parse($0); track(); t = norm(text)
    while (match(t, "\001[A-Za-z]+\002")) { hit(substr(t, RSTART + 1, RLENGTH - 2)); t = substr(t, RSTART + RLENGTH) }
    u = text
    while (match(u, "[.](" lo ")[(][^)]")) { nm = substr(u, RSTART + 1, RLENGTH - 3); hit(nm); u = substr(u, RSTART + RLENGTH) } }' \
  -v pkg="${pkg}" -v pnames="${names}" -v lo="$(arch_define loopback-only-probes | tr ' ' '|')" <<<"${outside}")

# loopback-probe-skips-the-loopback-test
status="$(arch_in "${pc_re}" <<<"${funcs}" | grep -E ':[0-9]+:\[Status\] ')"
if [ -z "${status}" ]; then
  arch_fail loopback-probe-skips-the-loopback-test "the pagecheck package has no Status function"
elif ! grep -Eq "(^|[^A-Za-z0-9_])$(arch_define loopback-test)[(]" <<<"${status}"; then
  arch_fail loopback-probe-skips-the-loopback-test "Status in the pagecheck package does not call $(arch_define loopback-test)"
fi

# probe-without-asking
report probe-without-asking < <(arch_in "${ctl_re}" <<<"${funcs}" | lawk '
  function learn(i,   m, s, t, nm, st, j, c, k) {
    m = M[i]
    while (match(m, "[A-Za-z_][A-Za-z0-9_]*[ \t]*(:=|=|:)[ \t]*\001")) {
      s = substr(m, RSTART, RLENGTH); sub(/[ \t]*(:=|=|:).*$/, "", s); hold[s] = 1; m = substr(m, RSTART + RLENGTH) }
    m = M[i]
    while (match(m, "[A-Za-z_][A-Za-z0-9_]*[(]([^()\001]*,[ \t]*)?\001")) {
      s = substr(m, RSTART, RLENGTH); nm = s; sub(/[(].*$/, "", nm)
      sub(/^[^(]*[(]/, "", s); sub(/\001$/, "", s); pass[nm] = pass[nm] " " gsub(/,/, ",", s); m = substr(m, RSTART + RLENGTH) }
    if (T[i] !~ /^func /) return
    t = T[i]; sub(/^func ([(][^)]*[)] )?/, "", t); nm = t; sub(/[(\[].*$/, "", nm); sub(/^[^(]*[(]/, "", t)
    k = 0; st = 1
    do { j = scan(t, st); s = substr(t, st, j - st); gsub(/^[ \t]+/, "", s); sub(/[ \t].*$/, "", s); sig[nm, k++] = s; c = substr(t, j, 1); st = j + 1 } while (c == ",")
  }
  function ask1(i,   m, key, pos) {
    m = M[i]; key = P[i] SUBSEP F[i]
    if (!(key in first) && match(m, "(^|[^A-Za-z0-9_])probes[(]")) first[key] = L[i] * 10000 + RSTART
    pos = 0
    if (match(m, "\001[A-Za-z]+\002[(]")) pos = RSTART
    if (T[i] !~ /^func /) for (h in hold) if (match(m, "(^|[^A-Za-z0-9_])" h "[(]") && (pos == 0 || RSTART < pos)) pos = RSTART
    if (pos > 0 && (!(key in first) || first[key] >= L[i] * 10000 + pos))
      print P[i] ":" L[i] ": function " F[i] " uses a probe without calling probes before it"
  }
  { parse($0); track(); n++; P[n] = path; L[n] = ln; F[n] = fn; T[n] = text; M[n] = norm(text) }
  END {
    for (i = 1; i <= n; i++) learn(i)
    for (f in pass) { c = split(pass[f], a, " "); for (j = 1; j <= c; j++) if ((f SUBSEP a[j]) in sig) hold[sig[f, a[j]]] = 1 }
    for (i = 1; i <= n; i++) ask1(i) }' -v pkg="${pkg}" -v pnames="${probes_names// /|}")

# probes-skips-the-ownership-check
report probes-skips-the-ownership-check < <(arch_in "${ctl_re}" <<<"${funcs}" | grep -E ':[0-9]+:\[probes\] ' |
  awk -v names="$(arch_define ownership-evidence)" '
  { body = body " " $0 }
  END { n = split(names, a, " ")
    for (i = 1; i <= n; i++) if (body !~ ("(^|[^A-Za-z0-9_])" a[i] "([^A-Za-z0-9_]|$)")) print "the probes function does not use " a[i] }')

# public-probe-outside-the-route-checker
# route-checker-may-call-the-public-probe: the route checker file is left out of the search, however often it calls
report public-probe-outside-the-route-checker < <(arch_out "$(arch_path_re route-checker)" <<<"${funcs}" |
  awk -v name="$(arch_define public-probe)" '
  { sub(/^[^]]*\] /, "", $0) }
  { t = $0 }
  t ~ ("^func ([(][^)]*[)] )?" name "[(]") || t ~ ("^[ \t]*" name "[(]") { next }
  t ~ ("(^|[^A-Za-z0-9_])" name "([^A-Za-z0-9_]|$)") { print "refers to the public address probe " name }')

# route-book-probes-without-the-rule
book="$(arch_define route-book)"
if [ -f "${book}" ]; then
  report route-book-probes-without-the-rule < <(arch_in "$(arch_path_re route-book)" <<<"${funcs}" |
    lawk '
    function okflag(e) { return e ~ ("(^|[^A-Za-z0-9_])" pr "[ \t]*[!=]=[ \t]*nil") && e ~ ("(^|[^A-Za-z0-9_])" pr "[(]") }
    function flagok(f, s,   l, n, i, id) {
      if (okflag(f)) return 1
      id = f; gsub(/^[ \t\n!(]+|[ \t\n)]+$/, "", id)
      if (id !~ /^[A-Za-z_][A-Za-z0-9_]*$/) return 0
      n = split(s, l, "\n")
      for (i = 1; i <= n; i++) if (match(l[i], "^[ \t]*(var[ \t]+)?" id "[ \t]*:?=") && okflag(substr(l[i], RSTART + RLENGTH))) return 1
      return 0
    }
    function judge(f, s,   k, i, j, c, a, n, x, t, flag) {
      while ((k = index(s, ".Check(")) > 0) {
        i = k + 7; n = 0
        do { j = scan(s, i); a[++n] = substr(s, i, j - i); c = substr(s, j, 1); i = j + 1 } while (c == ",")
        flag = a[n]
        for (x = 1; x <= n; x++) if (match(a[x], "(^|[^A-Za-z0-9_])" pr "[ \t]*:")) {
          t = substr(a[x], RSTART + RLENGTH); flag = substr(t, 1, scan(t, 1) - 1) }
        if (!flagok(flag, s)) { gsub(/[ \t\n]+/, " ", flag); print path ": function " f " passes " flag " to Check without asking the job probe rule" }
        s = substr(s, k + 7)
      }
    }
    { parse($0); body[fn] = body[fn] text "\n" }
    END { for (f in body) judge(f, body[f]) }' -v pr="$(arch_define route-probe-rule)")
fi
arch_done
