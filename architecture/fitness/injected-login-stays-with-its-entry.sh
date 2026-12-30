#!/usr/bin/env bash
# Rule: injected-login-stays-with-its-entry
# ADL: NEVER [injected-login-stays-with-its-entry] the login deck adds to requests as a header reaches anything but the port-forward of its own entry, is added for a request that did not come from the browser session deck opened, or is kept anywhere but in memory
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (those lines with their function), judged with awk: struct literal and call parsing, a branch-and-return gate tracker, a small evaluator of the cross site check over sample requests, and taint tracking of the credential value.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init injected-login-stays-with-its-entry "${1:-}"

NEVER_CASES="sends-to-another-host serves-without-the-session-cookie serves-cross-site-requests token-used-twice credential-logged-or-stored cookie-sent-upstream follows-redirects"

report() { # case: one failure per finding on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}"
  done
}

run_case() { # case, command...: the findings of the command, and a failure of the case when the command itself fails
  local c="$1" out
  shift
  out="$("$@")" || arch_fail "${c}" "the check could not read its evidence"
  report "${c}" <<<"${out}"
}

fail_all() { # message: every case that reads the source fails, naming what was missing
  local c
  for c in ${NEVER_CASES}; do arch_fail "${c}" "$1"; done
}

funcs="$(arch_read_go_functions)" || { fail_all "no Go source found, so nothing can be checked"; arch_done; }
pkg="$(arch_in "$(arch_path_re login-proxy-package)" <<<"${funcs}")"
gate="$(arch_in "$(arch_path_re login-gate-file)" <<<"${funcs}")"
value_file="$(arch_in "$(arch_path_re login-value-file)" <<<"${funcs}")"
loop="$(arch_in "$(arch_path_re loopback-package)" <<<"${funcs}")"
[ -n "${pkg}" ] || { fail_all "the login proxy package $(arch_define login-proxy-package) holds no Go source"; arch_done; }

session_check="$(arch_define session-check)"
cross_check="$(arch_define cross-site-check)"
taker="$(arch_define token-taker)"
redeemer="$(arch_define token-redeemer)"
stripper="$(arch_define cookie-stripper)"
forward_address="$(arch_define forward-address)"
forward_transport="$(arch_define forward-transport)"
reveal="$(arch_define secret-reveal)"
apply="$(arch_define login-apply)"
login_header="$(arch_define login-header)"
loopback_path="$(arch_define loopback-package)"

# Shared awk helpers: the parts of a reader line, strings and comments, and splitting at the top level of an expression.
# shellcheck disable=SC2016 # awk programs are in single quotes on purpose
AWK_LIB='
function trim(s) { sub(/^[[:space:]]+/, "", s); sub(/[[:space:]]+$/, "", s); return s }
function where(l,  a) { a = l; sub(/:\[.*$/, "", a); return a }
function fn_of(l,  s) { s = l; sub(/^[^[]*\[/, "", s); sub(/\].*$/, "", s); return s }
function path_of(l,  s) { s = l; sub(/:.*$/, "", s); return s }
function code_of(l,  s) { s = l; sub(/^[^]]*\]/, "", s); return trim(nocomment(s)) }
function nocomment(s,   i, c, q) {
  q = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (q != "") { if (c == "\\" && q != "`") { i++; continue } if (c == q) q = ""; continue }
    if (c == "\"" || c == "`" || c == "\047") { q = c; continue }
    if (c == "/" && substr(s, i + 1, 1) == "/") return substr(s, 1, i - 1)
  }
  return s
}
function bare(s,   i, c, q, out) {
  out = ""; q = ""
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (q != "") { if (c == "\\" && q != "`") { i++; continue } if (c == q) { q = ""; out = out c } continue }
    if (c == "\"" || c == "`" || c == "\047") q = c
    out = out c
  }
  return out
}
function braces(s,  t, o) { t = bare(s); o = gsub(/\{/, "", t); return o - gsub(/\}/, "", t) }
function parens(s,  t, o) { t = bare(s); o = gsub(/[([]/, "", t); return o - gsub(/[])]/, "", t) }
function opener(c) { return c == "(" || c == "[" || c == "{" }
function closer_ch(c) { return c == ")" || c == "]" || c == "}" }
function splittop(s, sep, arr,   i, c, q, d, n, start, L) {
  delete arr
  n = 0; d = 0; q = ""; start = 1; L = length(sep)
  for (i = 1; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (q != "") { if (c == "\\" && q != "`") { i++; continue } if (c == q) q = ""; continue }
    if (c == "\"" || c == "`" || c == "\047") { q = c; continue }
    if (opener(c)) d++
    else if (closer_ch(c)) d--
    else if (d == 0 && substr(s, i, L) == sep) { arr[++n] = trim(substr(s, start, i - start)); start = i + L; i += L - 1 }
  }
  arr[++n] = trim(substr(s, start))
  return n
}
# match_close(s, i): the index of the bracket that closes the one at i, or 0.
function match_close(s, i,   c, q, d) {
  d = 0; q = ""
  for (; i <= length(s); i++) {
    c = substr(s, i, 1)
    if (q != "") { if (c == "\\" && q != "`") { i++; continue } if (c == q) q = ""; continue }
    if (c == "\"" || c == "`" || c == "\047") { q = c; continue }
    if (opener(c)) d++
    else if (closer_ch(c)) { d--; if (d == 0) return i }
  }
  return 0
}
# unwrap(s): s without parentheses that enclose all of it.
function unwrap(s) { s = trim(s); while (substr(s, 1, 1) == "(" && match_close(s, 1) == length(s)) s = trim(substr(s, 2, length(s) - 2)); return s }
# params(sig, names): the parameter names of the first parameter list in sig (after the receiver); returns the count,
# and the types in PTYPE.
function params(sig, names,   i, j, list, n, parts, k, w, t, pending, m) {
  delete names; delete PTYPE
  i = index(sig, "(")
  if (sig ~ /^func \(/) { j = match_close(sig, i); i = j + index(substr(sig, j + 1), "(") }
  j = match_close(sig, i)
  if (i == 0 || j == 0) return 0
  list = substr(sig, i + 1, j - i - 1)
  PRESULT = trim(substr(sig, j + 1))
  if (trim(list) == "") return 0
  n = splittop(list, ",", parts)
  m = 0; pending = 0
  for (k = 1; k <= n; k++) {
    w = parts[k]
    if (match(w, /^[A-Za-z_][A-Za-z0-9_]*[[:space:]]+/)) {
      names[k] = trim(substr(w, 1, RLENGTH)); t = trim(substr(w, RLENGTH + 1))
      for (; pending > 0; pending--) PTYPE[k - pending] = t
      PTYPE[k] = t
    } else if (w ~ /^[A-Za-z_][A-Za-z0-9_]*$/) { names[k] = w; pending++ }
    else { names[k] = "_"; PTYPE[k] = w }
  }
  return n
}
function word_re(w) { gsub(/\./, "\\.", w); return "(^|[^A-Za-z0-9_.])" w "([^A-Za-z0-9_]|$)" }
'

# Import names of a package in the login proxy package: the default name and any alias. Prints a regex alternation.
qualifiers() { # import path, default name
  local aliases
  aliases="$(grep -E "^[^:]+:[0-9]+:\[\] (import +)?([A-Za-z_][A-Za-z0-9_]* +)?\"$1\"" <<<"${pkg}" |
    sed -nE "s#^[^]]*\] (import +)?([A-Za-z_][A-Za-z0-9_]*) +\"$1\".*#\\2#p" | sort -u | paste -sd '|')"
  printf '%s\n' "$2${aliases:+|${aliases}}"
}
http_q="$(qualifiers 'net/http' http)"
httputil_q="$(qualifiers 'net/http/httputil' httputil)"
net_q="$(qualifiers 'net' net)"
tls_q="$(qualifiers 'crypto/tls' tls)"
loop_q="$(qualifiers "[^\"]*/${loopback_path}" "${loopback_path##*/}")"

# literal_text: the text of a composite literal that opens at line i, column c of the stored lines, joined into one line.
# shellcheck disable=SC2016 # awk programs are in single quotes on purpose
AWK_LITERAL='
function literal_text(i, c,   t, d, k, s) {
  s = substr(S[i], c); t = ""; d = 0
  for (k = i; k <= N; k++) {
    if (k > i) s = S[k]
    t = t (t == "" ? "" : " ") s
    d += braces(s)
    if (d <= 0 && k > i) break
    if (k == i && d <= 0) break
  }
  LIT_END = k
  return t
}
# field(text, key): the value of key: in the literal text that starts with its opening brace; FIELD_SET says whether it is there.
function field(text, key,   inner, n, parts, k, v) {
  FIELD_SET = 0
  k = index(text, "{")
  inner = substr(text, k + 1, match_close(text, k) - k - 1)
  n = splittop(inner, ",", parts)
  for (k = 1; k <= n; k++) if (match(parts[k], "^" key "[[:space:]]*:")) { FIELD_SET = 1; v = trim(substr(parts[k], RLENGTH + 1)); return v }
  return ""
}
'

# sends-to-another-host
# Honors own-redirect-is-rewritten: rewriting the Location of an answer sends nothing, so only the reverse proxies, the
# forward transport and the dials of the package are judged.
check_sends_to_another_host() {
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  awk -v ft="${forward_transport}" -v fa="${forward_address}" -v hq="${http_q}" -v huq="${httputil_q}" \
    -v nq="${net_q}" -v tq="${tls_q}" -v lq="${loop_q}" -v ldir="./${loopback_path}/" "${AWK_LIB}${AWK_LITERAL}"'
    {
      N++; S[N] = code_of($0); F[N] = fn_of($0); W[N] = where($0); P[N] = path_of($0)
      L[N] = (index(P[N], ldir) == 1)
      if (S[N] ~ /^func / && !L[N]) { SIG[F[N]] = S[N]; START[F[N]] = N }
      if (L[N] && F[N] == "" && match(S[N], "^(const +|var +)?[A-Za-z_][A-Za-z0-9_]* *= *" fa "$")) { a = S[N]; sub(/^(const +|var +)/, "", a); sub(/[ =].*/, "", a); FAS = FAS "|" a }
    }
    function loop_names(   i, re) {
      re = "(^|[^A-Za-z0-9_.])(" fa FAS ")([^A-Za-z0-9_]|$)"
      for (i = 1; i <= N; i++) if (L[i] && F[i] != "" && S[i] ~ re) LFUN[F[i]] = 1
    }
    function is_ft_call(v) { return v ~ ("^([A-Za-z_][A-Za-z0-9_]*\\.)?" ft "\\(") && match_close(v, index(v, "(")) == length(v) }
    function check_proxy(i, c,   text, v, n, names, k, found) {
      made++
      text = literal_text(i, c)
      v = field(text, "Transport")
      if (!FIELD_SET) { print W[i] ": a reverse proxy literal sets no Transport"; return }
      if (is_ft_call(v)) return
      n = params(SIG[F[i]], names)
      for (k = 1; k <= n; k++) if (names[k] == v) found = k
      if (found) { PEND[F[i]] = found; PENDW[F[i]] = W[i]; return }
      print W[i] ": the Transport of a reverse proxy is " v ", not what " ft " returns"
    }
    function scan_proxies(i,   s, re, off, pre, post) {
      s = S[i]; re = "(" huq ")\\.ReverseProxy"; off = 0
      if (s ~ ("(^|[^A-Za-z0-9_])(" huq ")\\.NewSingleHostReverseProxy\\(")) print W[i] ": makes a reverse proxy with NewSingleHostReverseProxy, not a struct literal with the forward transport"
      while (match(substr(s, off + 1), re)) {
        pre = substr(s, 1, off + RSTART - 1); post = substr(s, off + RSTART + RLENGTH, 1)
        off += RSTART + RLENGTH - 1
        if (pre ~ /[A-Za-z0-9_.]$/) continue
        if (post == "{") { check_proxy(i, off + 1); continue }
        if (pre ~ /\*$/) continue
        if (pre ~ /new\($/) { made++; print W[i] ": makes a reverse proxy with new, not a struct literal"; continue }
        if (S[i] ~ /^func /) continue
        made++; print W[i] ": holds a reverse proxy value that is not a struct literal"
      }
    }
    function check_callers(g, k,   i, s, off, a, j, args, n) {
      for (i = 1; i <= N; i++) {
        if (L[i] || i == START[g]) continue
        s = S[i]; off = 0
        while (match(substr(s, off + 1), "(^|[^A-Za-z0-9_])([A-Za-z_][A-Za-z0-9_]*\\.)?" g "\\(")) {
          a = off + RSTART + RLENGTH - 1; off = a
          j = match_close(s, a)
          if (!j) { print W[i] ": a call of " g " could not be read"; continue }
          n = splittop(substr(s, a + 1, j - a - 1), ",", args)
          if (!is_ft_call(args[k])) print W[i] ": " g " is given " args[k] " for the Transport of its reverse proxy, not a call of " ft
        }
      }
    }
    function dial_body(v,   name, i, t) {
      if (v ~ /^func[[:space:]]*\(/) return v
      name = v; sub(/^.*\./, "", name)
      if (!(name in START)) return ""
      t = ""
      for (i = START[name]; i <= N && F[i] == name && !L[i]; i++) { t = t " " S[i]; ALLOWED_FN[name] = 1 }
      return trim(t)
    }
    function dials_forward(body,   f, re) {
      if (body ~ ("(^|[^A-Za-z0-9_])(" lq ")\\.(" fa FAS ")([^A-Za-z0-9_]|$)")) return 1
      for (f in LFUN) if (body ~ ("(^|[^A-Za-z0-9_])(" lq ")\\." f "\\(")) return 1
      return 0
    }
    function check_dial_context(v, at,   body, n, names, addr) {
      body = dial_body(v)
      if (body == "") { print at ": the DialContext of " ft " is " v ", which dials no address this package can show"; return }
      if (!dials_forward(body)) print at ": the DialContext of " ft " does not dial the forward address " fa " of the loopback package"
      n = params(body, names)
      addr = n ? names[n] : "_"
      if (addr != "_" && addr != "" && body ~ ("Dial[A-Za-z]*\\([^)]*" word_re(addr))) print at ": the DialContext of " ft " dials the address the request names"
    }
    function check_transport(   i, s, text, v, var, returned, at, k) {
      for (i = START[ft]; i <= N && F[i] == ft && !L[i]; i++) {
        s = S[i]
        if (match(s, "(" hq ")\\.Transport\\{")) {
          at = W[i]
          if (s ~ /^return /) returned = 1
          else if (match(s, /^[A-Za-z_][A-Za-z0-9_]* :?= /)) { var = s; sub(/ .*/, "", var) }
          text = literal_text(i, index(s, "Transport{") + 9)
          i = LIT_END
        } else if (var != "" && s ~ ("^return " var "$")) returned = 1
        if (var != "" && s ~ ("^" var "\\.(Proxy|Dial|DialContext|DialTLS|DialTLSContext)[[:space:]]*=")) print W[i] ": " ft " sets " s " after its Transport literal"
      }
      if (text == "" || !returned) { print (at != "" ? at : "the login proxy package") ": " ft " does not return a Transport literal"; return }
      v = field(text, "Proxy")
      if (FIELD_SET && v != "nil") print at ": the Transport of " ft " sets a proxy: " v
      split("Dial DialTLS DialTLSContext", other, " ")
      for (k = 1; k <= 3; k++) { field(text, other[k]); if (FIELD_SET) print at ": the Transport of " ft " sets " other[k] ", which dials elsewhere" }
      v = field(text, "DialContext")
      if (!FIELD_SET) { print at ": the Transport of " ft " sets no DialContext, so it dials what each request names"; return }
      check_dial_context(v, at)
    }
    END {
      loop_names()
      for (i = 1; i <= N; i++) {
        if (L[i]) continue
        scan_proxies(i)
        if (S[i] ~ /\.Transport[[:space:]]*=([^=]|$)/) print W[i] ": a Transport is assigned after the literal"
        if (S[i] ~ /\.Proxy[[:space:]]*=([^=]|$)/) print W[i] ": sets a proxy on a transport"
      }
      if (!made) print "the login proxy package makes no reverse proxy literal with the forward transport"
      for (g in PEND) check_callers(g, PEND[g])
      if (!(ft in START)) print "the login proxy package has no forward transport " ft
      else check_transport()
      dre = "(^|[^A-Za-z0-9_])((" nq "|" tq ")\\.Dial[A-Za-z]*|[A-Za-z_][A-Za-z0-9_]*\\.(Dial|DialContext|DialTLS|DialTLSContext|DialTimeout))\\("
      for (i = 1; i <= N; i++) if (!L[i] && S[i] ~ dre && F[i] != ft && !(F[i] in ALLOWED_FN)) print W[i] ": dials outside the DialContext of " ft
    }
  ' <<<"${pkg}"$'\n'"${loop}"
}
run_case sends-to-another-host check_sends_to_another_host

# The gate: walks one function and says whether each pass (a line matching passre) comes after a refusal of the check
# that returns, at the level of the pass or above, or inside a branch that the check admits. mode neg: the check refuses
# when it is false; pos: when it is true; nil: the call returns a token, and refuses when the token is nil or not ok.
# shellcheck disable=SC2016 # awk programs are in single quotes on purpose
GATE_AWK='
function reset() {
  delete blk; delete ret; delete adm; delete sw; delete tagless; delete sw_ok; delete cur; delete chain_ok
  guard = 99; aliases = ""; oks = ""; pend = ""
}
BEGIN { reset(); passre = ENVIRON["PASSRE"]; callre = "([A-Za-z_][A-Za-z0-9_]*\\.)*" check "\\(.*\\)" }
function alt(list) { return "(" list ")" }
function term_is(t, kind,   a, o, c) {
  t = unwrap(t)
  if (splittop(t, "&&", tmp) > 1 || splittop(t, "||", tmp) > 1) return 0
  c = callre; a = aliases == "" ? "\001" : alt(aliases); o = oks == "" ? "\001" : alt(oks)
  if (mode == "neg" && kind == "ref") return t ~ ("^(!" c "|" c " == false|false == " c "|!" a "|" a " == false)$")
  if (mode == "neg" && kind == "adm") return t ~ ("^(" c "|" c " == true|" a "|" a " == true)$")
  if (mode == "pos" && kind == "ref") return t ~ ("^(" c "|" c " == true|" a "|" a " == true)$")
  if (mode == "pos" && kind == "adm") return t ~ ("^(!" c "|" c " == false|!" a "|" a " == false)$")
  if (mode == "nil" && kind == "ref") return t ~ ("^(" a " == nil|nil == " a "|!" o "|" o " == false)$")
  if (mode == "nil" && kind == "adm") return t ~ ("^(" a " != nil|nil != " a "|" o "|" o " == true)$")
  return 0
}
function is_ref(cond,   n, parts, k) { n = splittop(cond, "||", parts); for (k = 1; k <= n; k++) if (term_is(parts[k], "ref")) return 1; return 0 }
function is_adm(cond,   n, parts, k) {
  if (splittop(cond, "||", parts) > 1) return 0
  n = splittop(cond, "&&", parts); for (k = 1; k <= n; k++) if (term_is(parts[k], "adm")) return 1; return 0
}
function alias_from(st,   lhs, n, parts) {
  if (st !~ ("^(var )?[A-Za-z_][A-Za-z0-9_]*(, *[A-Za-z_][A-Za-z0-9_]*)? :?= " callre "$")) return
  lhs = st; sub(/^var /, "", lhs); sub(/ :?= .*/, "", lhs)
  n = splittop(lhs, ",", parts)
  if (parts[1] != "_") aliases = aliases (aliases == "" ? "" : "|") parts[1]
  if (n > 1 && parts[2] != "_") oks = oks (oks == "" ? "" : "|") parts[2]
}
function set_guard(c) { if (c < guard) guard = c; if (c == 1) guard_top = 1; guard_seen = 1 }
function finish(B,   c) {
  c = B - 1
  if (blk[B] == "ref") { if (ret[B]) set_guard(c); else print w ": carries on when " what " refuses" }
  if (blk[B] != "") chain_ok[c] = chain_ok[c] && ret[B]
}
function branch(B, cond, ok) {
  blk[B] = (ok && is_ref(cond)) ? "ref" : "if"; adm[B] = is_adm(cond); ret[B] = 0
  if (adm[B]) adm_seen = 1
}
function cond_of(h,   n, parts) {
  sub(/^if /, "", h); sub(/[[:space:]]*\{$/, "", h)
  n = splittop(h, ";", parts)
  if (n > 1) { alias_from(parts[1]); return parts[2] }
  return parts[1]
}
function end_case(B) {
  if (cur[B] == "ref") { if (ret[B]) set_guard(B - 1); else print w ": carries on when " what " refuses" }
  if (cur[B] != "") sw_ok[B] = sw_ok[B] && ret[B]
  cur[B] = ""; adm[B] = 0; ret[B] = 0
}
function new_case(B, s,   cond, n, parts, k, r) {
  end_case(B)
  if (s == "default:") { cur[B] = "other"; return }
  cond = s; sub(/^case /, "", cond); sub(/:$/, "", cond)
  cur[B] = "other"
  if (!tagless[B]) return
  n = splittop(cond, ",", parts); r = 0
  for (k = 1; k <= n; k++) if (is_ref(parts[k])) r = 1
  if (r && sw_ok[B]) cur[B] = "ref"
  if (n == 1 && is_adm(cond)) { adm[B] = 1; adm_seen = 1 }
}
function close_body(D, s,   c) {
  c = D - 1
  if (sw[D]) { end_case(D); sw[D] = 0 } else finish(D)
  adm[D] = 0; blk[D] = ""; ret[D] = 0
  if (s ~ /^\} else if .*\{$/) { h = s; sub(/^\} else /, "", h); branch(D, cond_of(h), chain_ok[c]) }
  else if (s ~ /^\} else \{$/) { blk[D] = "else"; ret[D] = 0 }
}
function admitted(D,   k) { for (k = 1; k <= D; k++) if (adm[k]) return 1; return 0 }
function is_pass(s) {
  if (passre != "" && s ~ passre) return 1
  return recv != "" && s ~ ("^" recv "\\.[A-Za-z_][A-Za-z0-9_.]*(\\[.*\\])? *(=|\\+=|-=)([^=]|$)")
}
{
  s = code_of($0); w = where($0)
  if (pend != "") { s = pend " " s; w = pendw; pend = "" }
  if (s != "" && s !~ /^(const|var|import|type) *\($/ && (parens(s) > 0 || s ~ /(\|\||&&|,|\+|\()$/)) { pend = s; pendw = w; next }
}
s ~ /^func / {
  reset(); started = 1; depth = braces(s); recv = ""
  if (match(s, /^func \([A-Za-z_][A-Za-z0-9_]* /)) { recv = substr(s, 7, RLENGTH - 7) }
  next
}
!started || s == "" { next }
{
  D = depth
  if (s ~ /^\}/) close_body(D, s)
  else if (sw[D] && s ~ /^(case .*|default):$/) new_case(D, s)
  else if (s ~ /^if .*\{$/) { chain_ok[D] = 1; branch(D + 1, cond_of(s), 1) }
  else if (s ~ /^switch( .*)?\{$/) {
    h = s; sub(/^switch[[:space:]]*/, "", h); sub(/[[:space:]]*\{$/, "", h)
    n = splittop(h, ";", parts); if (n > 1) { alias_from(parts[1]); h = parts[2] }
    sw[D + 1] = 1; tagless[D + 1] = (h == ""); sw_ok[D + 1] = 1; cur[D + 1] = ""; ret[D + 1] = 0
  } else {
    alias_from(s)
    if (s ~ /^(return([[:space:]]|$)|panic\()/) ret[D] = 1
  }
  if (s ~ ("(^|[^A-Za-z0-9_.])" callre)) took = 1
  if (s !~ /^func / && is_pass(s)) {
    passes++
    if (D < guard && !admitted(D)) print w ": " passmsg " before " what " has refused"
  }
  depth = D + braces(s)
  if (depth < guard) guard = 99
}
END {
  if (!started) { print "there is no " fname " to read"; exit }
  if (mode != "nil" && !passes) print fname " never " passmsg ", so nothing shows " what " comes first"
  if (mode == "nil" && !took) print fname " never calls " check
  else if (mode == "nil" && !guard_top) print fname " does not refuse, at its top level and joined only by or, whenever " what " found no token"
}
'

fn_lines() { # lines, function name: the lines of that function
  local name="$2"
  awk -v n="${name}" '{ f = $0; sub(/^[^[]*\[/, "", f); sub(/\].*$/, "", f); if (f == n) print }' <<<"$1"
}

# passers: functions of the package, other than ServeHTTP of the gate, that pass a request to a reverse proxy.
passers="$(awk '{ f = $0; sub(/^[^[]*\[/, "", f); sub(/\].*$/, "", f); s = $0; sub(/^[^]]*\] /, "", s) }
  f != "" && f != "ServeHTTP" && s !~ /^func / && s ~ /\.ServeHTTP\(/ { print f }' <<<"${pkg}" | sort -u | paste -sd '|')"
pass_re="\\.ServeHTTP\\(${passers:+|(^|[^A-Za-z0-9_])(${passers})\\(}"
serve="$(fn_lines "${gate}" ServeHTTP)"

gate_check() { # mode, check, what
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  PASSRE="${pass_re}" awk -v mode="$1" -v check="$2" -v what="$3" -v passmsg="passes the request to the reverse proxy" \
    -v fname="ServeHTTP of the gate file" "${AWK_LIB}${GATE_AWK}" <<<"${serve}"
}

# serves-without-the-session-cookie
# Honors one-time-address-needs-no-cookie: the redeemer and a not-found answer send nothing to the forward, so they are
# not passes and may come before the session check.
run_case serves-without-the-session-cookie gate_check neg "${session_check}" "the session check ${session_check}"

# The cross site check, run on sample requests by a small evaluator of the Go it is written in: if, else, switch, for
# range, return, assignments and boolean, comparison and string expressions, with calls into the functions of the
# package. A value is a string with a type mark: S string, B1 B0 bool, N number, L list, Z nil, H headers, R request,
# Y a string it cannot compute (the listener's own origin among them), U undecided. An undecided answer fails the case.
# shellcheck disable=SC2016 # awk programs are in single quotes on purpose
XS_AWK='
{
  s = code_of($0); f = fn_of($0)
  if (pend != "") { s = pend " " s; pend = "" }
  if (s != "" && s !~ /^(const|var|import|type) *\($/ && (parens(s) > 0 || s ~ /(\|\||&&|,|\+|\()$/)) { pend = s; next }
  if (f == "") {
    if (match(s, /^(const +|var +)?[A-Za-z_][A-Za-z0-9_]*( +[A-Za-z_][A-Za-z0-9_]*)? *= *"[^"]*"$/)) {
      name = s; sub(/^(const +|var +)/, "", name); sub(/[ =].*/, "", name)
      v = s; sub(/^[^"]*"/, "", v); sub(/"$/, "", v); CV[name] = v
    }
    ALL = ALL " " s
    next
  }
  ALL = ALL " " s
  if (s ~ /^func /) {
    if (f in SIG) { skip = 1; next }
    skip = 0; SIG[f] = s; NL[f] = 0; d = braces(s)
    if (d == 0 && s ~ /\}$/ && match(s, /\) *[^(){}]*\{ /)) { NL[f] = 1; LN[f, 1] = trim(substr(s, RSTART + RLENGTH, length(s) - RSTART - RLENGTH)); DP[f, 1] = 1 }
    next
  }
  if (skip) next
  if (d == 1 && s == "}") { d = 0; next }
  NL[f]++; LN[f, NL[f]] = s; DP[f, NL[f]] = d
  d += braces(s)
}
function bodydepth(F, k) { return DP[F, k] + (LN[F, k] ~ /^\}/ ? 0 : 1) }
function closer(F, k,   j, b) { b = bodydepth(F, k); for (j = k + 1; j <= NL[F]; j++) if (LN[F, j] ~ /^\}/ && DP[F, j] == b) return j; return NL[F] + 1 }
function fail_u(msg) { if (UREASON == "") UREASON = msg; return "U" }
# --- expressions
function tokenize(s,   i, c, n, j, t) {
  n = 0; i = 1
  while (i <= length(s)) {
    c = substr(s, i, 1)
    if (c ~ /[ \t]/) { i++; continue }
    if (c == "\"") {
      j = i + 1; t = ""
      while (j <= length(s) && substr(s, j, 1) != "\"") { if (substr(s, j, 1) == "\\") { t = t substr(s, j + 1, 1); j += 2; continue } t = t substr(s, j, 1); j++ }
      TK[LV, ++n] = "\"" t; i = j + 1; continue
    }
    if (c == "`") { j = index(substr(s, i + 1), "`"); TK[LV, ++n] = "\"" substr(s, i + 1, j - 1); i += j + 1; continue }
    if (c ~ /[A-Za-z_]/) { match(substr(s, i), /^[A-Za-z_][A-Za-z0-9_]*/); TK[LV, ++n] = substr(s, i, RLENGTH); i += RLENGTH; continue }
    if (c ~ /[0-9]/) { match(substr(s, i), /^[0-9]+/); TK[LV, ++n] = "#" substr(s, i, RLENGTH); i += RLENGTH; continue }
    t = substr(s, i, 2)
    if (t == "||" || t == "&&" || t == "==" || t == "!=" || t == "<=" || t == ">=" || t == ":=") { TK[LV, ++n] = t; i += 2; continue }
    TK[LV, ++n] = c; i++
  }
  NT[LV] = n; PP[LV] = 1
}
function peek() { return PP[LV] <= NT[LV] ? TK[LV, PP[LV]] : "" }
function take_tok() { return PP[LV] <= NT[LV] ? TK[LV, PP[LV]++] : "" }
function text(a, b,   k, t, x) { t = ""; for (k = a; k <= b; k++) { x = TK[LV, k]; if (x ~ /^"/) x = x "\""; if (x ~ /^#/) x = substr(x, 2); t = t (t == "" ? "" : " ") x } return t }
function eval(s,   v) {
  LV++; tokenize(s); BAD[LV] = 0
  v = e_or()
  if (PP[LV] <= NT[LV] || BAD[LV]) v = fail_u("cannot read the expression " s)
  LV--
  return v
}
function or3(a, b) { if (a == "B1" || b == "B1") return "B1"; if (a == "B0" && b == "B0") return "B0"; return "U" }
function and3(a, b) { if (a == "B0" || b == "B0") return "B0"; if (a == "B1" && b == "B1") return "B1"; return "U" }
function not3(a) { return a == "B1" ? "B0" : a == "B0" ? "B1" : "U" }
function e_or(  a) { a = e_and(); while (peek() == "||") { PP[LV]++; a = or3(a, e_and()) } return a }
function e_and(  a) { a = e_cmp(); while (peek() == "&&") { PP[LV]++; a = and3(a, e_cmp()) } return a }
function e_cmp(  a, op) {
  a = e_add(); op = peek()
  if (op == "==" || op == "!=" || op == "<" || op == ">" || op == "<=" || op == ">=") { PP[LV]++; return compare(a, op, e_add()) }
  return a
}
function e_add(  a, b, st) {
  st = PP[LV]; a = e_un()
  while (peek() == "+") {
    PP[LV]++; b = e_un()
    if (a ~ /^S/ && b ~ /^S/) a = a substr(b, 2)
    else if (a ~ /^[SY]/ && b ~ /^[SY]/) a = "Y" text(st, PP[LV] - 1)
    else a = "U"
  }
  return a
}
function e_un() { if (peek() == "!") { PP[LV]++; return not3(e_un()) } return e_post() }
function e_post(   v, t, st, nm, rv, cid, n, k) {
  st = PP[LV]; t = take_tok(); rv = ""; nm = ""
  if (t == "(") { v = e_or(); if (take_tok() != ")") BAD[LV] = 1 }
  else if (t ~ /^"/) v = "S" substr(t, 2)
  else if (t ~ /^#/) v = "N" substr(t, 2)
  else if (t == "[") { v = slice_lit() }
  else if (t ~ /^[A-Za-z_]/) { nm = t; v = (peek() == "(") ? "F" : ident(t) }
  else { BAD[LV] = 1; return "U" }
  while (1) {
    t = peek()
    if (t == ".") {
      PP[LV]++; rv = v; nm = take_tok()
      if (peek() != "(") v = sel(rv, nm, st)
      continue
    }
    if (t == "(") {
      PP[LV]++; cid = ++CID; n = 0
      while (peek() != ")" && peek() != "") { ARG[cid, ++n] = e_or(); if (peek() == ",") PP[LV]++ }
      if (take_tok() != ")") BAD[LV] = 1
      ARGN[cid] = n
      v = call(rv, nm, cid, st)
      rv = ""; nm = ""
      continue
    }
    if (t == "[") { PP[LV]++; k = e_or(); if (take_tok() != "]") BAD[LV] = 1; v = index_of(v, k); continue }
    break
  }
  return v
}
function slice_lit(   id, n, v) {
  if (take_tok() != "]") { BAD[LV] = 1; return "U" }
  while (peek() != "{" && peek() != "") PP[LV]++
  PP[LV]++
  id = ++LID; n = 0
  while (peek() != "}" && peek() != "") { v = e_or(); LST[id, ++n] = v; if (peek() == ",") PP[LV]++ }
  PP[LV]++
  LSTN[id] = n
  return "L" id
}
function ident(t) {
  if ((FR SUBSEP t) in ENV) return ENV[FR, t]
  if (t == "true") return "B1"
  if (t == "false") return "B0"
  if (t == "nil") return "Z"
  if (t in CV) return "S" CV[t]
  return "Y" t
}
function sel(rv, nm, st) {
  if (rv == "R" && nm == "Header") return "H"
  if (rv == "R" && nm == "Method") return "S" METHOD
  if (rv ~ /^Y/ && substr(rv, 2) ~ ("^(" hq ")$") && nm ~ /^Method[A-Z]/) return "S" toupper(substr(nm, 7))
  if (rv ~ /^[YR]/) return "Y" text(st, PP[LV] - 1)
  return "U"
}
function header(name, kind,   k, j) {
  name = tolower(name)
  if (kind == "list") { k = ++LID; LSTN[k] = HN[name]; for (j = 1; j <= HN[name]; j++) LST[k, j] = "S" HV[name, j]; return "L" k }
  return HN[name] ? "S" HV[name, 1] : "S"
}
function sarg(cid, k) { return substr(ARG[cid, k], 2) }
function call(rv, nm, cid, st,   q, a, b, n) {
  n = ARGN[cid]; a = ARG[cid, 1]; b = ARG[cid, 2]
  if (rv == "H" && n == 1 && a ~ /^S/) { if (nm == "Get") return header(sarg(cid, 1), "one"); if (nm == "Values") return header(sarg(cid, 1), "list") }
  if (rv == "" && nm == "len") { if (a ~ /^L/) return "N" LSTN[substr(a, 2)]; if (a ~ /^S/) return "N" length(a) - 1; if (a == "Z") return "N0"; return "U" }
  if (rv == "" && nm == "string" && a ~ /^[SY]/) return a
  q = (rv ~ /^Y/) ? substr(rv, 2) : ""
  if (q == "strings") return strfn(nm, a, b, st)
  if (q == "slices" && nm == "Contains") return contains(a, b)
  if ((rv == "" || rv ~ /^Y/) && (nm in SIG) && q !~ ("^(" hq "|strings|slices|fmt|net|strconv)$")) return invoke(nm, cid, rv)
  if (rv ~ /^[YRSH]/ || rv == "") return "Y" text(st, PP[LV] - 1)
  return "U"
}
function strfn(nm, a, b, st) {
  if (nm == "ToLower" || nm == "ToUpper" || nm == "TrimSpace") { if (a ~ /^S/) return "S" (nm == "ToUpper" ? toupper(substr(a, 2)) : nm == "ToLower" ? tolower(substr(a, 2)) : trim(substr(a, 2))); if (a ~ /^Y/) return a; return "U" }
  if (nm == "EqualFold") { if (a ~ /^S/ && b ~ /^S/) return tolower(a) == tolower(b) ? "B1" : "B0"; return compare(a, "==", b) }
  if (a ~ /^S/ && b ~ /^S/) {
    a = substr(a, 2); b = substr(b, 2)
    if (nm == "HasPrefix") return index(a, b) == 1 ? "B1" : "B0"
    if (nm == "HasSuffix") return (length(b) <= length(a) && substr(a, length(a) - length(b) + 1) == b) ? "B1" : "B0"
    if (nm == "Contains") return index(a, b) ? "B1" : "B0"
  }
  return fail_u("cannot decide strings." nm)
}
function contains(l, x,   id, k, r, c) {
  if (l !~ /^L/) return "U"
  id = substr(l, 2); r = "B0"
  for (k = 1; k <= LSTN[id]; k++) { c = compare(LST[id, k], "==", x); if (c == "B1") return "B1"; if (c == "U") r = "U" }
  return r
}
function index_of(v, k) {
  if (v == "H" && k ~ /^S/) return header(substr(k, 2), "list")
  if (v ~ /^L/ && k ~ /^N/) { k = substr(k, 2) + 1; return k <= LSTN[substr(v, 2)] ? LST[substr(v, 2), k] : fail_u("an index out of range") }
  return "U"
}
function origin_like(s) { return s ~ /^(http|null$|@OWN)/ }
function compare(a, op, b,   r, ta, tb) {
  ta = substr(a, 1, 1); tb = substr(b, 1, 1); r = "U"
  if (op != "==" && op != "!=") {
    if (ta == "N" && tb == "N") {
      a = substr(a, 2) + 0; b = substr(b, 2) + 0
      return ((op == "<" && a < b) || (op == ">" && a > b) || (op == "<=" && a <= b) || (op == ">=" && a >= b)) ? "B1" : "B0"
    }
    return "U"
  }
  if (ta == tb && ta ~ /[SNB]/) r = (a == b) ? "B1" : "B0"
  else if (ta == "S" && tb == "Y" && origin_like(substr(a, 2))) { YREC[substr(b, 2)] = 1; r = substr(a, 2) == "@OWN" ? "B1" : "B0" }
  else if (ta == "Y" && tb == "S" && origin_like(substr(b, 2))) { YREC[substr(a, 2)] = 1; r = substr(b, 2) == "@OWN" ? "B1" : "B0" }
  else if (a == "Z" && b == "Z") r = "B1"
  else if ((ta == "L" && b == "Z") || (a == "Z" && tb == "L")) r = (LSTN[substr(ta == "L" ? a : b, 2)] == 0) ? "B1" : "B0"
  if (r == "U") return fail_u("cannot compare " a " with " b)
  return op == "!=" ? not3(r) : r
}
# --- statements
function invoke(F, cid, rv,   n, names, k, save, st, res) {
  if (++CALLS > 4000 || DEPTH >= 8) return fail_u("calls too deep")
  n = params(SIG[F], names)
  save = FR; FR = ++FRN; DEPTH++
  if (SIG[F] ~ /^func \(/ && match(SIG[F], /^func \([A-Za-z_][A-Za-z0-9_]*/)) ENV[FR, substr(SIG[F], 7, RLENGTH - 6)] = (rv == "" ? "Yrecv" : rv)
  for (k = 1; k <= n; k++) ENV[FR, names[k]] = (cid ? ARG[cid, k] : bind_type(PTYPE[k], names[k]))
  st = exec(F, 1, NL[F]); res = RES
  FR = save; DEPTH--
  if (st == "ret") return res
  return fail_u(F " ends without an answer")
}
function bind_type(t, name) { if (t ~ ("^\\*(" hq ")\\.Request$")) return "R"; if (t ~ ("^(" hq ")\\.Header$")) return "H"; return "Y" name }
function assign(s,   lhs, rhs, n, parts, k, v) {
  if (!match(s, /^(var +)?[A-Za-z_][A-Za-z0-9_]*(, *[A-Za-z_][A-Za-z0-9_]*)*( +[^=:]+)? *:?= /)) return
  lhs = substr(s, 1, RLENGTH); rhs = substr(s, RLENGTH + 1)
  sub(/^var +/, "", lhs); sub(/ *:?= $/, "", lhs)
  n = splittop(lhs, ",", parts)
  if (n == 1) { sub(/ .*/, "", parts[1]); ENV[FR, parts[1]] = eval(rhs); return }
  for (k = 1; k <= n; k++) ENV[FR, parts[k]] = "U"
}
function exec(F, a, b,   k, s, st, e) {
  for (k = a; k <= b; k++) {
    s = LN[F, k]
    if (s == "" || s ~ /^\}$/) continue
    if (s ~ /^return( |$)/) { RES = eval(substr(s, 8)); return "ret" }
    if (s == "break" || s == "continue") return s
    if (s == "fallthrough" || s ~ /^goto /) return fail_u("cannot follow " s)
    if (s ~ /^if .*\{$/) { e = chain_end(F, k); st = run_if(F, k); if (st != "") return st; k = e; continue }
    if (s ~ /^switch( .*)?\{$/) { e = closer(F, k); st = run_switch(F, k, e); if (st != "" && st != "break") return st; k = e; continue }
    if (s ~ /^for .*\{$/) { e = closer(F, k); st = run_for(F, k, e); if (st != "") return st; k = e; continue }
    if (s ~ /\{$/) return fail_u("cannot follow " s)
    assign(s)
  }
  return ""
}
function chain_end(F, k,   j) { j = closer(F, k); while (LN[F, j] ~ /^\} else/) j = closer(F, j); return j }
function run_if(F, k,   h, n, parts, v, c) {
  h = LN[F, k]
  while (1) {
    sub(/^(\} else )?if /, "", h); sub(/[[:space:]]*\{$/, "", h)
    n = splittop(h, ";", parts)
    if (n > 1) assign(parts[1])
    v = eval(parts[n]); c = closer(F, k)
    if (v == "B1") return exec(F, k + 1, c - 1)
    if (v != "B0") return fail_u("cannot decide " parts[n])
    if (LN[F, c] ~ /^\} else if .*\{$/) { k = c; h = LN[F, c]; continue }
    if (LN[F, c] ~ /^\} else \{$/) return exec(F, c + 1, closer(F, c) - 1)
    return ""
  }
}
function run_switch(F, k, e,   h, n, parts, tv, b, j, nc, cl, def, m, i, list, ln, x, v) {
  h = LN[F, k]; sub(/^switch[[:space:]]*/, "", h); sub(/[[:space:]]*\{$/, "", h)
  n = splittop(h, ";", parts)
  if (n > 1) { assign(parts[1]); h = parts[2] }
  tv = (h == "") ? "" : eval(h)
  b = bodydepth(F, k); nc = 0; def = 0
  for (j = k + 1; j < e; j++) if (DP[F, j] == b && LN[F, j] ~ /^(case .*|default):$/) { cl[++nc] = j; if (LN[F, j] == "default:") def = nc }
  cl[nc + 1] = e
  m = 0
  for (i = 1; i <= nc && !m; i++) {
    if (i == def) continue
    list = LN[F, cl[i]]; sub(/^case /, "", list); sub(/:$/, "", list)
    ln = splittop(list, ",", x)
    for (j = 1; j <= ln && !m; j++) {
      v = eval(x[j])
      if (tv != "") v = compare(tv, "==", v)
      if (v == "B1") m = i
      else if (v != "B0") return fail_u("cannot decide case " x[j])
    }
  }
  if (!m) m = def
  if (!m) return ""
  return exec(F, cl[m] + 1, cl[m + 1] - 1)
}
function run_for(F, k, e,   h, var, l, id, j, st) {
  h = LN[F, k]
  if (!match(h, /^for +(_|[A-Za-z_][A-Za-z0-9_]*)(, *[A-Za-z_][A-Za-z0-9_]*)? *:?= *range /)) return fail_u("cannot follow " h)
  var = substr(h, 1, RLENGTH); sub(/^for +/, "", var); sub(/ *:?= *range $/, "", var)
  l = substr(h, RLENGTH + 1); sub(/[[:space:]]*\{$/, "", l)
  l = eval(l)
  if (l == "Z") return ""
  if (l !~ /^L/) return fail_u("cannot range over " h)
  id = substr(l, 2)
  for (j = 1; j <= LSTN[id]; j++) {
    if (var ~ /,/) { split(var, vv, /, */); ENV[FR, vv[1]] = "N" (j - 1); ENV[FR, vv[2]] = LST[id, j] }
    else ENV[FR, var] = "N" (j - 1)
    st = exec(F, k + 1, e - 1)
    if (st == "break") break
    if (st == "ret" || st == "U") return st
  }
  return ""
}
# --- the sample requests
function request(site, origins, upgrade, method,   n, o, k) {
  delete HN; delete HV
  if (site != "-") { HN["sec-fetch-site"] = 1; HV["sec-fetch-site", 1] = site }
  n = split(origins, o, " ")
  HN["origin"] = n; for (k = 1; k <= n; k++) HV["origin", k] = o[k]
  if (upgrade != "") { HN["upgrade"] = 1; HV["upgrade", 1] = upgrade; HN["connection"] = 1; HV["connection", 1] = "Upgrade" }
  METHOD = method
}
function judge(site, origins, upgrade, method, what,   v) {
  request(site, origins, upgrade, method)
  UREASON = ""; FR = 0; FRN = 0; CALLS = 0; DEPTH = 0
  v = invoke(check, 0, "")
  if (v == "B1") return
  if (++found > 6) return
  if (v == "B0") print at ": " check " lets pass " what
  else print at ": " check " cannot decide " what (UREASON != "" ? " (" UREASON ")" : "")
}
function own_built(t,   x, k, name, round) {
  x = t
  for (round = 1; round <= 2; round++)
    for (name in SIG) if (x ~ ("(^|[^A-Za-z0-9_])" name " *\\(")) for (k = 1; k <= NL[name]; k++) x = x " " LN[name, k]
  if (match(t, /[A-Za-z_][A-Za-z0-9_]* *\. *[A-Za-z_][A-Za-z0-9_]*$/)) { name = substr(t, RSTART, RLENGTH); sub(/^.*\. */, "", name); x = x " " fieldsets(name) }
  return x ~ /http:\/\// && x ~ /(JoinHostPort|":"|":" *\+|:%[dsv])/
}
function fieldsets(name,   n, parts, k, out) {
  n = split(ALL, parts, /[ \t]+(\}|\{)?/)
  if (match(ALL, ("(^|[^A-Za-z0-9_])" name "(:| *=[^=])[^,}]*"))) out = substr(ALL, RSTART, RLENGTH)
  return out
}
END {
  if (!(check in SIG)) { print "the login proxy package has no cross site check " check; exit }
  at = "the cross site check"
  split("same-site cross-site bogus-value", sites, " ")
  split("-|@OWN|null", origins, "|")
  for (i = 1; i <= 3; i++) for (j = 1; j <= 3; j++) {
    o = origins[j] == "-" ? "" : origins[j]
    w = "a request with Sec-Fetch-Site " sites[i] (o == "" ? " and no Origin" : " and Origin " (o == "@OWN" ? "its own" : o))
    judge(sites[i], o, "", "GET", w " (GET)")
    judge(sites[i], o, "", "POST", w " (POST)")
    judge(sites[i], o, "websocket", "GET", w " (a WebSocket upgrade)")
  }
  judge("-", "null", "", "GET", "a request with no Sec-Fetch-Site and Origin null (GET)")
  judge("-", "null", "", "POST", "a request with no Sec-Fetch-Site and Origin null (POST)")
  judge("-", "http://elsewhere.example", "", "GET", "a request with no Sec-Fetch-Site and Origin of another site (GET)")
  judge("-", "http://elsewhere.example", "", "POST", "a request with no Sec-Fetch-Site and Origin of another site (POST)")
  judge("-", "", "websocket", "GET", "a WebSocket upgrade with no Sec-Fetch-Site and no Origin")
  split("POST PUT DELETE PATCH OPTIONS", methods, " ")
  for (i = 1; i <= 5; i++) judge("-", "", "", methods[i], "a " methods[i] " with no Sec-Fetch-Site and no Origin")
  for (t in YREC) if (!own_built(t)) print at ": " check " compares Origin with " t ", which is not built from http:// and the host and port of the listener"
}
'

check_cross_site_evaluation() {
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  awk -v check="${cross_check}" -v hq="${http_q}" "${AWK_LIB}${XS_AWK}" <<<"${pkg}"
}

# serves-cross-site-requests
# Honors cross-site-check-in-any-form: the check is judged by what it answers for each sample request, whatever its form.
cross_findings() {
  gate_check pos "${cross_check}" "the cross site check ${cross_check}" || return 1
  check_cross_site_evaluation
}
run_case serves-cross-site-requests cross_findings

# token-used-twice
# The taker removes the token from what the listener holds: a delete, a removal call, or a field of the receiver
# assigned a slice of itself or nil.
check_taker_removes() {
  local lines
  lines="$(fn_lines "${pkg}" "${taker}")"
  [ -n "${lines}" ] || { echo "the login proxy package has no token taker ${taker}"; return 0; }
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  awk -v taker="${taker}" "${AWK_LIB}"'
    { s = code_of($0) }
    s ~ /^func / { if (match(s, /^func \([A-Za-z_][A-Za-z0-9_]* /)) recv = substr(s, 7, RLENGTH - 7); next }
    s ~ /(^|[^A-Za-z0-9_.])(delete|clear)\(|slices\.Delete(Func)?\(|\.(LoadAndDelete|Delete|Remove|CompareAndDelete)\(/ { removed = 1 }
    recv != "" && s ~ ("^" recv "\\.[A-Za-z_][A-Za-z0-9_.]* *= .*(\\[[^]]*:[^]]*\\]|append\\()") { removed = 1 }
    recv != "" && s ~ ("^" recv "\\.[A-Za-z_][A-Za-z0-9_.]*\\[[^]]*\\] *= *nil$") { removed = 1 }
    END { if (!removed) print "the token taker " taker " does not remove the token from the tokens the listener holds" }
  ' <<<"${lines}"
}

# Honors redeemer-may-refuse-more: the no-token refusal may be joined to other refusals by or.
check_redeemer_refuses() {
  local lines
  lines="$(fn_lines "${pkg}" "${redeemer}")"
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  PASSRE='(^|[^A-Za-z0-9_])http\.SetCookie\(|"Set-Cookie"' awk -v mode=nil -v check="${taker}" \
    -v what="the token taker ${taker}" -v passmsg="makes a session" -v fname="the token redeemer ${redeemer}" \
    "${AWK_LIB}${GATE_AWK}" <<<"${lines}"
}

token_findings() {
  check_taker_removes || return 1
  check_redeemer_refuses
}
run_case token-used-twice token_findings

# credential-logged-or-stored
# Taint: the value secret reveal returns, the login header read back, and the headers login apply was given; carried
# through assignments, range, return values and the parameters of functions of the sources. A line that holds a tainted
# value and writes (a logger, print, a writer, a file, an error, a panic, or the response) writes the credential.
# Honors other-text-is-answered: text that holds no tainted value is never a finding.
check_credential() {
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  awk -v reveal="${reveal}" -v apply="${apply}" -v lh="${login_header}" -v hq="${http_q}" "${AWK_LIB}"'
    {
      N++; S[N] = code_of($0); F[N] = fn_of($0); W[N] = where($0)
      if (F[N] == "" && match(S[N], /^(const +|var +)?[A-Za-z_][A-Za-z0-9_]*( +[A-Za-z_][A-Za-z0-9_]*)? *= *"[^"]*"$/)) {
        v = S[N]; sub(/^[^"]*"/, "", v); sub(/"$/, "", v)
        if (tolower(v) == tolower(lh)) { c = S[N]; sub(/^(const +|var +)/, "", c); sub(/[ =].*/, "", c); HC = HC "|" c }
      }
      if (S[N] ~ /^func /) func_line(N)
    }
    function func_line(i,   n, names, k, f) {
      f = F[i]; n = params(S[i], names); NP[f] = n
      for (k = 1; k <= n; k++) {
        PN[f, k] = names[k]
        if (PTYPE[k] ~ /ResponseWriter$/ || PTYPE[k] ~ ("^\\*(" hq ")\\.Response$")) RESP[f, names[k]] = 1
        if (f == apply && PTYPE[k] ~ ("^(" hq ")\\.Header$")) taint(f, names[k])
      }
    }
    function esc(s) { gsub(/[.[\]()*+?^$|{}\\]/, "\\\\&", s); return s }
    function taint(f, x,   root) {
      x = trim(x)
      if (x == "" || x == "_" || x !~ /^[A-Za-z_][A-Za-z0-9_.]*$/ || ((f, x) in T)) return
      T[f, x] = 1; CHANGED = 1
      TR[f] = TR[f] (TR[f] == "" ? "" : "|") "(^|[^A-Za-z0-9_.])" esc(x) "([^A-Za-z0-9_]|$)"
      if (x ~ /\./) { root = x; sub(/\..*/, "", root); TR[f] = TR[f] "|(^|[^A-Za-z0-9_.])" root "([^A-Za-z0-9_.]|$)" }
    }
    function tainted(f, s,   g) {
      if (s ~ ("\\." reveal "\\(\\)")) return 1
      if (s ~ ("\\.(Get|Values)\\((\"" lh "\"" HC ")\\)|\\[(\"" lh "\"" HC ")\\]")) return 1
      if (TR[f] != "" && s ~ TR[f]) return 1
      for (g in RET) if (s ~ ("(^|[^A-Za-z0-9_])" g "\\(") && s !~ /^func /) return 1
      return 0
    }
    function is_resp(f, x,   r) { x = trim(x); r = x; sub(/[.(\[].*/, "", r); return ((f, r) in RESP) && x !~ ("^" r "\\.Request([^A-Za-z0-9_]|$)") }
    function mentions_resp(f, s,   k) { for (k in RESP) { split(k, kk, SUBSEP); if (kk[1] == f && s ~ ("(^|[^A-Za-z0-9_.])" kk[2] "([^A-Za-z0-9_]|$)") && s !~ ("(^|[^A-Za-z0-9_.])" kk[2] "\\.Request([^A-Za-z0-9_]|$)")) return 1 } return 0 }
    function apply_args(i, f, s,   off, a, j) {
      off = 0
      while (match(substr(s, off + 1), "\\." apply "\\(")) {
        a = off + RSTART + RLENGTH - 1; off = a; j = match_close(s, a)
        APPLY_ARG = trim(substr(s, a + 1, j - a - 1))
        taint(f, APPLY_ARG)
        if (is_resp(f, APPLY_ARG)) SINK[i] = "applies the login to the headers of the response"
      }
    }
    function assigns(i, f, s,   lhs, rhs, n, parts, k) {
      if (match(s, /^for +[A-Za-z_][A-Za-z0-9_]*(, *[A-Za-z_][A-Za-z0-9_]*)? *:?= *range /)) { lhs = substr(s, 5, RLENGTH - 4); sub(/ *:?= *range $/, "", lhs); rhs = substr(s, RLENGTH + 1) }
      else if (match(s, /^(var +)?[A-Za-z_][A-Za-z0-9_.]*(, *[A-Za-z_][A-Za-z0-9_.]*)*( +[^=:]+)? *(:=|=|\+=) /)) { lhs = substr(s, 1, RLENGTH); rhs = substr(s, RLENGTH + 1); sub(/^var +/, "", lhs); sub(/ *(:=|=|\+=) $/, "", lhs) }
      else return
      n = splittop(lhs, ",", parts)
      if (tainted(f, rhs)) for (k = 1; k <= n; k++) { sub(/ .*/, "", parts[k]); taint(f, parts[k]) }
      if (n == 1 && parts[1] ~ /^[A-Za-z_][A-Za-z0-9_]*$/ && is_resp(f, rhs) && rhs ~ /^[A-Za-z_][A-Za-z0-9_]*(\.Header(\(\))?)?$/ && !((f, parts[1]) in RESP)) { RESP[f, parts[1]] = 1; CHANGED = 1 }
    }
    function calls(f, s,   g, off, a, j, n, args, k) {
      for (g in NP) {
        off = 0
        while (match(substr(s, off + 1), "(^|[^A-Za-z0-9_])" g "\\(")) {
          a = off + RSTART + RLENGTH - 1; off = a; j = match_close(s, a)
          if (s ~ /^func /) break
          n = splittop(substr(s, a + 1, j - a - 1), ",", args)
          for (k = 1; k <= n && k <= NP[g]; k++) if (tainted(f, args[k])) taint(g, PN[g, k])
        }
      }
    }
    END {
      wre = "(^|[^A-Za-z0-9_])(fmt\\.(Print|Println|Printf|Fprint|Fprintf|Fprintln|Errorf)|errors\\.New|log\\.[A-Za-z]+|slog\\.[A-Za-z]+|os\\.(WriteFile|Setenv)|ioutil\\.WriteFile|io\\.(WriteString|Copy)|panic|print|println)\\(|os\\.(Stdout|Stderr)|\\.(Write|WriteString|WriteAt|Print|Printf|Println|Fatal|Fatalf|Fatalln|Panic|Panicf|Panicln|Info|Infof|Debug|Debugf|Warn|Warnf|Warning|Error|Errorf|Log|Logf|Encode|InfoContext|DebugContext|WarnContext|ErrorContext|LogAttrs|Output)\\("
      for (round = 1; round <= 10; round++) {
        CHANGED = 0
        for (i = 1; i <= N; i++) {
          f = F[i]; s = S[i]
          if (f == "") continue
          apply_args(i, f, s)
          assigns(i, f, s)
          calls(f, s)
          if (s ~ /^return / && tainted(f, substr(s, 8)) && !(f in RET)) { RET[f] = 1; CHANGED = 1 }
        }
        if (!CHANGED) break
      }
      for (i = 1; i <= N; i++) {
        f = F[i]; s = S[i]
        if (i in SINK) { print W[i] ": " SINK[i]; continue }
        if (f == "" || s ~ /^func / || !tainted(f, s)) continue
        if (s ~ wre) print W[i] ": writes the credential value"
        else if (mentions_resp(f, s)) print W[i] ": puts the credential value in the response to the browser"
      }
    }
  ' <<<"${pkg}"$'\n'"${value_file}"
}
run_case credential-logged-or-stored check_credential

# cookie-sent-upstream
# Every function of the package that takes a ProxyRequest, and every Director (a function, named or literal, whose one
# parameter is a request and that returns nothing), calls the cookie stripper on the headers of the outgoing request.
# Honors application-cookies-go-on: only the call is judged, not what the stripper keeps.
check_cookie_stripped() {
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  awk -v strip="${stripper}" -v hq="${http_q}" -v huq="${httputil_q}" "${AWK_LIB}"'
    { N++; S[N] = code_of($0); F[N] = fn_of($0); W[N] = where($0); P[N] = path_of($0) }
    function candidate(a, b, param, out, name, at) { C++; CA[C] = a; CB[C] = b; CP[C] = param; CO[C] = out; CN[C] = name; CW[C] = at }
    function named(i,   n, names, k, pr, req, j) {
      n = params(S[i], names); pr = ""; req = ""
      for (k = 1; k <= n; k++) if (PTYPE[k] ~ ("^\\*(" huq ")\\.ProxyRequest$")) pr = names[k]
      if (n == 1 && PTYPE[1] ~ ("^\\*(" hq ")\\.Request$") && PRESULT ~ /^\{/) req = names[1]
      if (pr == "" && req == "") return
      for (j = i + 1; j <= N && F[j] == F[i] && P[j] == P[i] && S[j] !~ /^func /; j++);
      candidate(i, j - 1, pr != "" ? pr : req, pr != "" ? pr ".Out" : req, F[i], W[i])
    }
    function literals(i,   s, off, a, pm, ty, d, j) {
      s = S[i]; off = 0
      while (match(substr(s, off + 1), "func\\([A-Za-z_][A-Za-z0-9_]* \\*(" hq "|" huq ")\\.(Request|ProxyRequest)\\) *\\{")) {
        a = off + RSTART; off = a + RLENGTH - 1
        pm = substr(s, a + 5); sub(/ .*/, "", pm)
        ty = substr(s, a, RLENGTH); if (ty ~ /ProxyRequest/) ty = pm ".Out"; else ty = pm
        d = braces(substr(s, a)); j = i
        while (d > 0 && j < N) { j++; d += braces(S[j]) }
        candidate(i, j, pm, ty, "a function literal in " F[i], W[i])
      }
    }
    function strips(c,   R, H, i, s, lhs, rhs, off, a, j, arg) {
      R[CO[c]] = 1; H[CO[c] ".Header"] = 1
      for (i = CA[c]; i <= CB[c]; i++) {
        s = S[i]
        if (match(s, /^[A-Za-z_][A-Za-z0-9_]* :?= [A-Za-z_][A-Za-z0-9_.]*$/)) {
          lhs = s; sub(/ .*/, "", lhs); rhs = s; sub(/^[^=]*= /, "", rhs)
          if (rhs in R) { R[lhs] = 1; H[lhs ".Header"] = 1 }
          if (rhs in H) H[lhs] = 1
        }
        off = 0
        while (match(substr(s, off + 1), "(^|[^A-Za-z0-9_.])([A-Za-z_][A-Za-z0-9_]*\\.)?" strip "\\(")) {
          a = off + RSTART + RLENGTH - 1; off = a; j = match_close(s, a)
          arg = trim(substr(s, a + 1, j - a - 1))
          if (arg in H) return 1
        }
      }
      return 0
    }
    END {
      for (i = 1; i <= N; i++) { if (S[i] ~ /^func /) named(i); else if (S[i] ~ /func\(/) literals(i) }
      if (!C) { print "the login proxy package has no rewrite of the outgoing request (a function that takes a ProxyRequest, or a Director)"; exit }
      for (c = 1; c <= C; c++) if (!strips(c)) print CW[c] ": " CN[c] " does not call the cookie stripper " strip " on the headers of the outgoing request"
    }
  ' <<<"${pkg}"
}
run_case cookie-sent-upstream check_cookie_stripped

# follows-redirects
check_no_client() {
  # shellcheck disable=SC2016 # awk programs are in single quotes on purpose
  awk -v hq="${http_q}" "${AWK_LIB}"'
    { s = code_of($0) }
    s ~ ("(^|[^A-Za-z0-9_.])(" hq ")\\.(Client|DefaultClient|Get|Head|Post|PostForm)([^A-Za-z0-9_]|$)") {
      print where($0) ": makes a request of its own that would follow a redirect: " s
    }
  ' <<<"${pkg}"
}
run_case follows-redirects check_no_client
arch_done
