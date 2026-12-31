#!/usr/bin/env bash
# Rule: discovered-route-carries-no-credential
# ADL: NEVER [discovered-route-carries-no-credential] a route deck discovered carries the entry's login, or counts as a way in when the cluster did not vouch for it: the link made for a route has no login, and a route of another namespace without a grant or one no Gateway accepted is rejected
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources by function), judged with awk over the body of each named function and grep for its calls.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init discovered-route-carries-no-credential "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
opener="$(arch_in "$(arch_path_re route-opener-package)" <<<"${funcs}")"
finder="$(arch_in "$(arch_path_re route-finder-package)" <<<"${funcs}")"

# clean(s, blank): s without its comments; with blank, a string that is not empty reads "_" and a rune reads 0
# shellcheck disable=SC2016 # an awk program
clean_awk='
  function quoted(s, i,    q, j, c) {
    q = substr(s, i, 1)
    for (j = i + 1; j <= length(s); j++) {
      c = substr(s, j, 1)
      if (c == "\\" && q != "`") j++
      else if (c == q) break
    }
    return j - i + 1
  }
  function shown(tok, blank) {
    if (!blank) return tok
    if (substr(tok, 1, 1) == "\047") return "0"
    return length(tok) == 2 ? "\"\"" : "\"_\""
  }
  function clean(s, blank,    out, i, c, n) {
    out = ""
    for (i = 1; i <= length(s); i += n) {
      c = substr(s, i, 1); n = 1
      if (substr(s, i, 2) == "//") break
      if (substr(s, i, 2) == "/*" && index(substr(s, i + 2), "*/")) { n = index(substr(s, i + 2), "*/") + 3; continue }
      if (c == "\"" || c == "`" || c == "\047") { n = quoted(s, i); out = out shown(substr(s, i, n), blank) }
      else out = out c
    }
    return out
  }
'

# body <evidence> <function> <blank>: the code lines of every function of that name, comments removed
body() {
  grep -E "^[^:]+:[0-9]+:\[$2\] " <<<"$1" | sed -E 's/^[^:]+:[0-9]+:\[[^]]*\] //' |
    awk -v blank="$3" "${clean_awk}"'{ print clean($0, blank) }'
}

# calls <code> <name>: true when the code, its declaration lines aside, calls the name
calls() {
  local n
  n="$(grep -v '^func ' <<<"$1" | grep -cE "(^|[^A-Za-z0-9_])$2[(]")"
  [ "${n}" -gt 0 ]
}

# link-keeps-the-login
# fields-may-be-cleared-in-any-assignment: an allowance, honored by reading every assignment, single or multiple, in any order
link_fn="$(arch_define route-link-function)"
link_code="$(body "${opener}" "${link_fn}" 1)"
# shellcheck disable=SC2016 # an awk program
link_awk='
  function trim(s) { gsub(/^[ \t]+|[ \t]+$/, "", s); return s }
  # split s at the commas outside every bracket
  function parts(s, out,    i, c, d, n, cur) {
    n = 0; d = 0; cur = ""
    for (i = 1; i <= length(s); i++) {
      c = substr(s, i, 1)
      if (c ~ /[([{]/) d++
      if (c ~ /[])}]/) d--
      if (c == "," && d == 0) { out[++n] = trim(cur); cur = "" } else cur = cur c
    }
    if (trim(cur) != "") out[++n] = trim(cur)
    return n
  }
  function empty(f, v) {
    if (f == mark) return v == "true"
    if (f == "Credential") return v == "nil"
    return v == "\"\"" || v == "``"
  }
  # record that variable v has field f set to val, in the current block
  function setfield(v, f, val) {
    if (!(f in want)) return
    if (!empty(f, val)) { print "sets " f " of " v " to " val; return }
    done[v, f, path] = 1
  }
  function forget(v,    k, a) { for (k in done) { split(k, a, SUBSEP); if (a[1] == v) delete done[k] } }
  # a whole value given to v: a literal sets the fields it names, anything else leaves every field as it was found
  function whole(v, val,    inner, n, p, i, at) {
    forget(v)
    if (val !~ /^&?[A-Za-z0-9_.]+[{].*[}]$/) return
    inner = val; sub(/^[^{]*[{]/, "", inner); sub(/[}]$/, "", inner)
    n = parts(inner, p)
    for (i = 1; i <= n; i++) {
      at = index(p[i], ":")
      if (at) setfield(v, trim(substr(p[i], 1, at - 1)), trim(substr(p[i], at + 1)))
    }
  }
  function assign(lhs, rhs,    l, r, n, m, i, t, at) {
    n = parts(lhs, l); m = parts(rhs, r)
    for (i = 1; i <= n; i++) {
      t = l[i]; sub(/^var /, "", t); sub(/ .*/, "", t); at = index(t, ".")
      if (at) setfield(substr(t, 1, at - 1), substr(t, at + 1), n == m ? r[i] : "another value")
      else if (t in linkvar) whole(t, n == m ? r[i] : "")
    }
  }
  # is field f of v set in this block or one around it
  function covered(v, f,    p) {
    for (p = path; p != ""; sub(/[^\/]*\/$/, "", p)) if ((v, f, p) in done) return 1
    return 0
  }
  function judge(v,    f) { for (f in want) if (!covered(v, f)) print "returns " v " without setting " f }
  function returned(s,    r, n, v) {
    sub(/^return */, "", s); n = parts(s, r)
    if (n && r[n] == "false") return
    v = n ? r[1] : named
    if (v ~ /[{(]/) { whole("(returned value)", v); v = "(returned value)" }
    judge(v); links++
  }
  # the first pass names the link variables: the first result of every return that is not a failure
  function learn(s,    r, n) {
    if (s ~ /^func / && match(s, /\) \([A-Za-z_][A-Za-z0-9_]* /)) { named = substr(s, RSTART + 3, RLENGTH - 4) }
    if (s !~ /^return( |$)/) return
    sub(/^return */, "", s); n = parts(s, r)
    if (n == 0) linkvar[named] = 1
    else if (r[n] != "false") linkvar[r[1]] = 1
  }
  function statement(s,    at) {
    if (s ~ /^return( |$)/) { returned(s); return }
    at = match(s, /(^|[^=!<>+*\/|&-])(:=|=)([^=]|$)/)
    if (!at) return
    at = index(substr(s, RSTART), "=") + RSTART - 1
    assign(trim(substr(s, 1, at - (substr(s, at - 1, 1) == ":" ? 2 : 1))), trim(substr(s, at + 1)))
  }
  # open and close the blocks a statement holds
  function blocks(s,    i, c) {
    for (i = 1; i <= length(s); i++) {
      c = substr(s, i, 1)
      if (c == "{") path = path (++id) "/"
      if (c == "}") sub(/[^\/]*\/$/, "", path)
    }
  }
  function depth(s,    t, u) { t = s; u = s; return gsub(/[([{]/, "", t) - gsub(/[])}]/, "", u) }
  # a statement goes on over lines that end in a comma or =, and over an open literal
  function more(s) { return s ~ /(,|=|[(])$/ || (s ~ /[A-Za-z0-9_][{]/ && s !~ /^(func|if|for|switch) / && depth(s) > 0) }
  { line = trim($0); cur = cur == "" ? line : cur " " line
    if (more(cur)) next
    all[++count] = cur; cur = "" }
  END {
    n = split(fields " " mark, w, " "); for (i = 1; i <= n; i++) want[w[i]] = 1
    for (i = 1; i <= count; i++) learn(all[i])
    for (i = 1; i <= count; i++) {
      if (all[i] ~ /^func /) { path = ""; for (k in done) delete done[k] }
      statement(all[i]); blocks(all[i])
    }
    if (!links) print "returns no link"
  }
'
if [ -z "${link_code}" ]; then
  arch_fail link-keeps-the-login "the route link function ${link_fn} is missing from the opener package"
else
  found="$(awk -v fields="$(arch_define route-login-fields)" -v mark="$(arch_define route-link-mark)" "${link_awk}" <<<"${link_code}" | LC_ALL=C sort -u)"
  [ -z "${found}" ] || while IFS= read -r hit; do arch_fail link-keeps-the-login "${link_fn} ${hit}"; done <<<"${found}"
fi

# cross-namespace-counted-without-grant
lister="$(arch_define route-lister)"
judge="$(arch_define grant-judge)"
matcher="$(arch_define grant-matcher)"
rejecter="$(arch_define route-rejecter)"
lister_code="$(body "${finder}" "${lister}" 1)"
judge_code="$(body "${finder}" "${judge}" 1)"
calls "${lister_code}" "${judge}" || arch_fail cross-namespace-counted-without-grant "${lister} of the finder package does not call ${judge}, or is missing"
calls "${judge_code}" "${matcher}" || arch_fail cross-namespace-counted-without-grant "${judge} does not call ${matcher}, or is missing"
calls "${judge_code}" "${rejecter}" || arch_fail cross-namespace-counted-without-grant "${judge} does not call ${rejecter}, or is missing"

# unaccepted-route-counted: the rejecter is called directly in a block entered whenever the acceptance check is false
builder="$(arch_define httproute-builder)"
check="$(arch_define acceptance-check)"
# shellcheck disable=SC2016 # an awk program
guard_awk='
  # the position of the brace that opens the block of the condition starting at i
  function opening(s, i,    c, d) {
    for (d = 0; i <= length(s); i++) {
      c = substr(s, i, 1)
      if (c ~ /[([]/) d++
      if (c ~ /[])]/) d--
      if (c == "{" && d == 0) return i
    }
    return 0
  }
  # the text of the block opened at i that is not inside a block nested in it
  function direct(s, i,    c, d, out) {
    for (d = 0; i <= length(s); i++) {
      c = substr(s, i, 1)
      if (c == "{") d++
      if (c == "}" && --d == 0) break
      if (d == 1) out = out c
    }
    return out
  }
  # true when one of the alternatives of the condition is the negated call and nothing else
  function negated(cond,    i, c, d, alt) {
    sub(/^.*;/, "", cond); gsub(/[ \t]/, "", cond); cond = cond "||"
    for (i = 1; i <= length(cond); i++) {
      c = substr(cond, i, 1)
      if (c == "(") d++
      if (c == ")") d--
      if (d == 0 && substr(cond, i, 2) == "||") {
        if (alt ~ ("^[(]*![(]*" check "[(].*[)]$") && alt !~ /&&/) return 1
        alt = ""; i++
      } else alt = alt c
    }
    return 0
  }
  { s = s " " $0 }
  END {
    while (match(s, /(^|[^A-Za-z0-9_])if /)) {
      s = substr(s, RSTART + RLENGTH)
      at = opening(s, 1)
      if (at && negated(substr(s, 1, at - 1)) && direct(s, at) ~ ("(^|[^A-Za-z0-9_])" rejecter "[(]")) { print "guarded"; exit }
    }
  }
'
guarded="$(body "${finder}" "${builder}" 1 | awk -v check="${check}" -v rejecter="${rejecter}" "${guard_awk}")"
[ -n "${guarded}" ] || arch_fail unaccepted-route-counted "${builder} does not call ${rejecter} on !${check}(...), or is missing"

# declared <string>: the names of the package level constants of the finder package declared with the string
declared() {
  grep -E '^[^:]+:[0-9]+:\[\] ' <<<"${finder}" | sed -E 's/^[^:]+:[0-9]+:\[\] //' | awk -v want="\"$1\"" "${clean_awk}"'
    function spec(s,    at, names, values, n, i) {
      at = index(s, "="); if (!at) return
      names = substr(s, 1, at - 1); n = split(substr(s, at + 1), values, ",")
      for (i = 1; i <= n; i++) {
        gsub(/^[ \t]+|[ \t]+$/, "", values[i])
        if (values[i] == want) { split(names, parts, ","); name = parts[i]; sub(/^[ \t]+/, "", name); sub(/[ \t].*/, "", name); print name }
      }
    }
    { s = clean($0, 0) }
    s ~ /^const [(]/ { block = 1; next }
    block && s ~ /^[)]/ { block = 0 }
    block { spec(s) }
    s ~ /^const [A-Za-z_]/ { sub(/^const /, "", s); spec(s) }
  '
}

check_text="$(body "${finder}" "${check}" 0)"
check_code="$(body "${finder}" "${check}" 1 | grep -v '^func ')"
if [ -z "${check_text}" ]; then
  arch_fail unaccepted-route-counted "the acceptance check ${check} is missing"
else
  for condition in $(arch_define acceptance-conditions); do
    names="$(declared "${condition}" | paste -sd'|')"
    literal="$(grep -cE "\"${condition}\"|\`${condition}\`" <<<"${check_text}")"
    constant=0
    [ -z "${names}" ] || constant="$(grep -cE "(^|[^A-Za-z0-9_.])(${names})([^A-Za-z0-9_]|\$)" <<<"${check_code}")"
    [ "$((literal + constant))" -gt 0 ] || arch_fail unaccepted-route-counted "${check} does not read the condition ${condition}"
  done
fi
arch_done
