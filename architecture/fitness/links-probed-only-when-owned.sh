#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions, judged with grep and awk (import aliases, function bodies, a closure of the functions that send a request)
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"
PROBE_NAMES="$(arch_define probe-functions)"
LOOP_ONLY="$(arch_define loopback-only-probes)"
LOOP_TEST="$(arch_define loopback-test)"
OWN_NAMES="$(arch_define ownership-evidence)"
PUBLIC_PROBE="$(arch_define public-probe)"
RULE_NAME="$(arch_define route-probe-rule)"
PC_PATH="$(arch_define pagecheck-package)"
CTRL_RE="$(arch_path_re controller-package)"
PCK_RE="$(arch_path_re pagecheck-package)"
FWD_RE="$(arch_path_re forward-checker)"
CHK_RE="$(arch_path_re route-checker)"
BOOK_RE="$(arch_path_re route-book)"
export PROBE_NAMES LOOP_ONLY LOOP_TEST OWN_NAMES PUBLIC_PROBE RULE_NAME PC_PATH CTRL_RE PCK_RE FWD_RE CHK_RE

# Shared awk functions. Input lines are ./path:line:[function] text, as arch_read_go_functions prints them.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
PARSE_AWK='
function parse(s,   p, q, r, rest) {
  p = index(s, ":"); P = substr(s, 1, p - 1); rest = substr(s, p + 1)
  q = index(rest, ":"); LN = substr(rest, 1, q - 1); rest = substr(rest, q + 1)
  r = index(rest, "] ")
  if (r == 0) { FNAME = substr(rest, 2, length(rest) - 2); TX = "" }
  else { FNAME = substr(rest, 2, r - 2); TX = substr(rest, r + 2) }
}
function trim(s) { sub(/^[ \t]+/, "", s); sub(/[ \t]+$/, "", s); return s }
function closeat(s, from,   i, c, d) {
  d = 1
  for (i = from; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "(") d++
    else if (c == ")") { d--; if (d == 0) return i }
  }
  return 0
}
function splitargs(s, arr,   i, c, d, n, cur) {
  n = 0; d = 0; cur = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "(" || c == "[" || c == "{") d++
    else if (c == ")" || c == "]" || c == "}") d--
    if (c == "," && d == 0) { arr[++n] = cur; cur = "" } else cur = cur c
  }
  if (trim(cur) != "") arr[++n] = cur
  return n
}
function firstarg(s,   i, c, d) {
  d = 0
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (c == "(" || c == "[" || c == "{") d++
    else if (c == ")" || c == "]" || c == "}") { d--; if (d < 0) return substr(s, 1, i - 1) }
    else if (c == "," && d == 0) return substr(s, 1, i - 1)
  }
  return s
}
'

# report <case> <lines>: one arch_fail per non-empty line.
report() {
  local case_id="$1" line
  while IFS= read -r line; do
    if [ -n "${line}" ]; then arch_fail "${case_id}" "${line}"; fi
  done <<<"$2"
}

# nothing_to_read: the tree holds no Go source, so no case has anything to judge; fail every case that can fail.
nothing_to_read() {
  local c
  for c in ${ARCH_CASES}; do
    case "${c}" in
      *-may-be-asked-by-*|*-may-call-*) ;;
      *) arch_fail "${c}" "the tree holds no Go source to read" ;;
    esac
  done
  arch_done
}

# pagecheck_facts: from the pagecheck package, which functions send a request (a call of the HTTP client, or of a
# function that sends), which exported ones are probes beyond the named ones, and whether Status calls the loopback test.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
pagecheck_facts() {
  printf '%s\n' "${FUNCS}" | arch_in "${PCK_RE}" | awk "${PARSE_AWK}"'
    { parse($0); if (FNAME != "") { body[FNAME] = body[FNAME] "\n" TX; seen[FNAME] = 1 } }
    END {
      direct = "[Cc]lient\\.(Do|Get|Head|Post|PostForm)\\(|http\\.(Get|Head|Post|PostForm)\\(|\\.Do\\(|\\.RoundTrip\\(|net\\.Dial|\\.DialContext\\("
      for (n in seen) if (body[n] ~ direct) snd[n] = 1
      do {
        ch = 0
        for (n in seen) {
          if (n in snd) continue
          for (s in snd) if (body[n] ~ ("(^|[^A-Za-z0-9_])" s "\\(")) { snd[n] = 1; ch = 1; break }
        }
      } while (ch)
      for (n in snd) {
        print "SENDER " n
        if (n ~ /^[A-Z]/ && index(" " ENVIRON["PROBE_NAMES"] " ", " " n " ") == 0) print "EXTRA " n
      }
      if ("Status" in seen) {
        print "STATUS_FOUND"
        if (body["Status"] !~ ("(^|[^A-Za-z0-9_.])" ENVIRON["LOOP_TEST"] "\\(")) print "NOLOOP"
      }
    }'
}

# probe_events: every reference to a probe function (REF, with kind pkg when the file imports the pagecheck package and
# method for a call that passes arguments in a file that does not), every call of probes (ASK) and every call of a probe
# held in a field, variable or parameter of function type (HELD), as ./path:line:KIND:function:name:kind.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
probe_events() {
  printf '%s\n' "${FUNCS}" | awk "${PARSE_AWK}"'
    function qualbody(a, nm) { return ((a == ".") ? "" : a "\\.") nm "([^A-Za-z0-9_]|$)" }
    function usable(a) { return (a != "" && a != "_") }
    function addheld(s) { if (s != "" && s != "return" && s != "go" && s != "defer" && s != "case") held[s] = 1 }
    function heldscan(i,   t, a, k, re, s) {
      t = Ta[i]; a = (Pa[i] in A) ? A[Pa[i]] : BASE
      if (usable(a)) for (k = 1; k <= np; k++) {
        re = IDENT "[ \t]*(:=|=|:)[ \t]*" qualbody(a, pn[k])
        if (match(t, re)) { s = substr(t, RSTART, RLENGTH); sub(/[ \t]*(:=|=|:).*/, "", s); sub(/^.*[^A-Za-z0-9_]/, "", s); addheld(s) }
      }
      if (match(t, TYPED)) { s = substr(t, RSTART, RLENGTH); sub(/[ \t]+func\(.*/, "", s); addheld(s) }
    }
    function propagate(   i, h, re, s, k, add) {
      for (i = 1; i <= n; i++) {
        if (Pa[i] !~ CTRL) continue
        for (h in held) {
          re = IDENT "[ \t]*(:=|=)[ \t]*([A-Za-z_][A-Za-z0-9_]*\\.)*" h "([^A-Za-z0-9_(]|$)"
          if (match(Ta[i], re)) { s = substr(Ta[i], RSTART, RLENGTH); sub(/[ \t]*(:=|=).*/, "", s); sub(/^.*[^A-Za-z0-9_]/, "", s); add[s] = 1 }
        }
      }
      for (k in add) addheld(k)
    }
    function refs(i,   t, a, q, k, nm, hit, kind, isdef) {
      t = Ta[i]; q = (Pa[i] in A) ? A[Pa[i]] : BASE; a = (Pa[i] in A) ? A[Pa[i]] : ""; isdef = (t ~ /^func /)
      for (k = 1; k <= np; k++) {
        nm = pn[k]; hit = 0; kind = usable(a) ? "pkg" : "method"
        if (nm in isloop) {
          if (!isdef && t ~ ("\\." nm "\\([ \t]*[^ \t)]")) hit = 1
          if (!isdef && a == "." && t ~ ("(^|[^A-Za-z0-9_.])" nm "\\([ \t]*[^ \t)]")) hit = 1
        } else if (usable(q) && t ~ ("(^|[^A-Za-z0-9_.])" qualbody(q, nm))) { hit = 1; kind = "pkg" }
        if (hit) print Pa[i] ":" La[i] ":REF:" Fa[i] ":" nm ":" kind
      }
    }
    function helds(i,   t, h) {
      t = Ta[i]
      if (Pa[i] !~ CTRL) return
      for (h in held) {
        if (t ~ ("^func (\\([^)]*\\) )?" h "\\(")) continue
        if (t ~ ("(^|[^A-Za-z0-9_])" h "\\(")) print Pa[i] ":" La[i] ":HELD:" Fa[i] ":" h ":call"
      }
    }
    BEGIN {
      m = split(ENVIRON["PC_PATH"], bp, "/"); BASE = bp[m]; CTRL = ENVIRON["CTRL_RE"]
      np = split(ENVIRON["PROBE_NAMES"] " " ENVIRON["EXTRA_NAMES"], pn, " ")
      nl = split(ENVIRON["LOOP_ONLY"], lo, " ")
      for (i = 1; i <= nl; i++) isloop[lo[i]] = 1
      IDENT = "[A-Za-z_][A-Za-z0-9_]*"
      TYPED = IDENT "[ \t]+func\\((" IDENT "[ \t]+)?context\\.Context,[ \t]*(" IDENT "[ \t]+)?string\\)[ \t]*(int|string)"
    }
    {
      parse($0); n++; Pa[n] = P; La[n] = LN; Fa[n] = FNAME; Ta[n] = TX
      if (index(TX, ENVIRON["PC_PATH"] "\"") > 0 && TX ~ /^[ \t]*(import[ \t]+)?([A-Za-z_.][A-Za-z0-9_]*[ \t]+)?"/) {
        t = TX; sub(/^[ \t]*(import[ \t]+)?/, "", t)
        if (substr(t, 1, 1) == "\"") A[P] = BASE; else { sub(/[ \t].*/, "", t); A[P] = t }
      }
    }
    END {
      for (i = 1; i <= n; i++) if (Pa[i] ~ CTRL) heldscan(i)
      propagate(); propagate()
      for (i = 1; i <= n; i++) {
        refs(i); helds(i)
        if (Ta[i] !~ /^func / && Ta[i] ~ /(^|[^A-Za-z0-9_])probes\(/) print Pa[i] ":" La[i] ":ASK:" Fa[i] ":probes:call"
      }
    }'
}

# route_flag_param: the position and name of the boolean parameter of the Check function of the route checker.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
route_flag_param() {
  printf '%s\n' "${FUNCS}" | arch_in "${CHK_RE}" | awk "${PARSE_AWK}"'
    { parse($0) }
    FNAME == "Check" && TX ~ /^func / {
      i = index(TX, "Check("); rest = substr(TX, i + 6); rest = substr(rest, 1, closeat(rest, 1) - 1)
      c = splitargs(rest, a)
      for (k = 1; k <= c; k++) if (trim(a[k]) ~ /[ \t]bool$/) { w = trim(a[k]); sub(/[ \t].*/, "", w); print k, w; exit }
    }'
}

# route_book_calls <position> <name>: each Check call of the route book whose probing flag does not ask the rule of the job.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
route_book_calls() {
  printf '%s\n' "${FUNCS}" | arch_in "${BOOK_RE}" | IDX="$1" FLAG="$2" awk "${PARSE_AWK}"'
    function lineat(q,   k) { for (k = nl; k > 1; k--) if (off[k] <= q) break; return lnum[k] }
    { parse($0); nl++; off[nl] = length(s) + 1; lnum[nl] = LN; s = s TX " " }
    END {
      nm = ENVIRON["RULE_NAME"]
      nilchk = nm "[ \t]*!=[ \t]*nil|nil[ \t]*!=[ \t]*[A-Za-z0-9_.]*" nm
      pos = 1; calls = 0
      while ((p = index(substr(s, pos), ".Check(")) > 0) {
        start = pos + p - 1 + 7; calls++
        inner = substr(s, start, closeat(s, start) - start)
        expr = ""
        if (match(tolower(inner), "(^|[^a-z0-9_.])" tolower(ENVIRON["FLAG"]) "[ \t]*:")) expr = firstarg(substr(inner, RSTART + RLENGTH))
        else { c = splitargs(inner, a); expr = (ENVIRON["IDX"] == "last") ? a[c] : a[ENVIRON["IDX"] + 0] }
        if (!(expr ~ nilchk && expr ~ (nm "\\("))) print "line " lineat(start) ": the route book passes the probing flag as " trim(expr) ", not a test of " nm " that the job has a rule and that it allowed the address"
        pos = start
      }
      if (calls == 0) print "the route book holds no call of the checker Check, so nothing shows the flag asking the rule of the job"
    }'
}

if ! FUNCS="$(arch_read_go_functions)"; then nothing_to_read; fi

FACTS="$(pagecheck_facts)"
EXTRA_NAMES="$(sed -n 's/^EXTRA //p' <<<"${FACTS}" | tr '\n' ' ')"
export EXTRA_NAMES
EVENTS="$(probe_events)"

# probe-outside-the-controller
# loopback-only-probes-may-be-asked-by-the-forward-checker: honored here, the forward checker's Status and Note are not
# findings, and its Reach is.
OUTSIDE="$(grep ':REF:' <<<"${EVENTS}" | arch_out "${CTRL_RE}" | arch_out "${PCK_RE}" |
  awk -F: '
    BEGIN { n = split(ENVIRON["LOOP_ONLY"], a, " "); for (i = 1; i <= n; i++) lo[a[i]] = 1 }
    $1 ~ ENVIRON["FWD_RE"] && ($5 in lo) { next }
    { print $1 ":" $2 " refers to the probe function " $5 }' | sort -u)" || true
report probe-outside-the-controller "${OUTSIDE}"

# loopback-probe-skips-the-loopback-test
if ! grep -q '^STATUS_FOUND$' <<<"${FACTS}"; then
  arch_fail loopback-probe-skips-the-loopback-test "no Status function in the pagecheck package to read"
elif grep -q '^NOLOOP$' <<<"${FACTS}"; then
  arch_fail loopback-probe-skips-the-loopback-test "Status in the pagecheck package does not call ${LOOP_TEST}"
fi

# probe-without-asking
UNASKED="$(grep -E ':(REF:[^:]*:[^:]*:pkg|HELD:.*)$|:ASK:' <<<"${EVENTS}" | arch_in "${CTRL_RE}" |
  awk -F: '
    $4 == "" { next }
    $3 == "ASK" { ask[$1 ":" $4] = 1; next }
    { k = $1 ":" $4; if (!(k in use)) { use[k] = $1 ":" $2; nm[k] = $5; fnm[k] = $4 } }
    END { for (k in use) if (!(k in ask)) print use[k] " the controller function " fnm[k] " uses " nm[k] " and never calls probes" }' | sort -u)" || true
report probe-without-asking "${UNASKED}"

# probes-skips-the-ownership-check
OWNERSHIP="$(printf '%s\n' "${FUNCS}" | arch_in "${CTRL_RE}" | awk "${PARSE_AWK}"'
  { parse($0); if (FNAME == "probes") { body[P] = body[P] "\n" TX } }
  END {
    n = split(ENVIRON["OWN_NAMES"], own, " ")
    c = 0
    for (p in body) {
      c++
      for (i = 1; i <= n; i++) if (body[p] !~ ("(^|[^A-Za-z0-9_])" own[i] "([^A-Za-z0-9_]|$)")) print p " probes does not use " own[i]
    }
    if (c == 0) print "the controller package has no probes function to read"
  }' | sort -u)" || true
report probes-skips-the-ownership-check "${OWNERSHIP}"

# public-probe-outside-the-route-checker
# route-checker-may-call-the-public-probe: honored here, every line of the route checker file is skipped.
PUBLIC_OUT="$(printf '%s\n' "${FUNCS}" | awk "${PARSE_AWK}"'
  { parse($0) }
  P ~ ENVIRON["CHK_RE"] { next }
  TX ~ ("^func (\\([^)]*\\) )?" ENVIRON["PUBLIC_PROBE"] "\\(") { next }
  TX ~ ("(^|[^A-Za-z0-9_])" ENVIRON["PUBLIC_PROBE"] "([^A-Za-z0-9_]|$)") { print P ":" LN " refers to the public address probe " ENVIRON["PUBLIC_PROBE"] }' | sort -u)" || true
report public-probe-outside-the-route-checker "${PUBLIC_OUT}"

# route-book-probes-without-the-rule
if [ -z "$(printf '%s\n' "${FUNCS}" | arch_in "${BOOK_RE}")" ]; then
  : # a tree without a route book has no Check call to judge
else
  # The flag is the boolean parameter of Check in the route checker; without that file it is the last argument, or a field named probe.
  FLAG_PARAM="$(route_flag_param)"
  : "${FLAG_PARAM:=last probe[a-z]*}"
  read -r FLAG_POS FLAG_NAME <<<"${FLAG_PARAM}"
  report route-book-probes-without-the-rule "$(route_book_calls "${FLAG_POS}" "${FLAG_NAME}")"
fi

arch_done
