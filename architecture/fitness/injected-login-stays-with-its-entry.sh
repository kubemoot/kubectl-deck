#!/usr/bin/env bash
# Rule: injected-login-stays-with-its-entry
# ADL: NEVER [injected-login-stays-with-its-entry] the login deck adds to requests as a header reaches anything but the port-forward of its own entry, is added for a request that did not come from the browser session deck opened, or is kept anywhere but in memory
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (Go lines with their function), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init injected-login-stays-with-its-entry "${1:-}"

NEVER_CASES="sends-to-another-host serves-without-the-session-cookie token-used-twice credential-logged-or-stored cookie-sent-upstream follows-redirects"

# The awk helpers every case shares: parse() splits a reader line into path, at (path:line), fn and code s, with an
# end-of-line comment dropped; braces() is the change in brace depth of a text; word() asks whether a text names w.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
AWK_LIB='
function parse() {
  at = $0; sub(/:\[.*/, "", at); path = at; sub(/:[0-9]+$/, "", path)
  fn = $0; sub(/^[^\[]*\[/, "", fn); sub(/\].*/, "", fn)
  s = $0; sub(/^[^\]]*\] ?/, "", s); sub(/[[:space:]]+\/\/.*$/, "", s)
}
function braces(x,    t, o) { t = x; o = gsub(/\{/, "", t); return o - gsub(/\}/, "", t) }
function word(x, w) { return x ~ ("(^|[^A-Za-z0-9_.])" w "([^A-Za-z0-9_]|$)") }
function trim(x) { sub(/^[[:space:]]+/, "", x); sub(/[[:space:]]+$/, "", x); return x }
# args(x, start, out): split the call whose open parenthesis is at start into out[1..n] by top-level commas; returns n.
function args(x, start, out,    i, c, d, cur, n) {
  d = 0; cur = ""; n = 0
  for (i = start + 1; i <= length(x); i++) {
    c = substr(x, i, 1)
    if (c ~ /[([{]/) d++
    if (c ~ /[)\]}]/) { if (d == 0) break; d-- }
    if (c == "," && d == 0) { out[++n] = trim(cur); cur = ""; continue }
    cur = cur c
  }
  if (trim(cur) != "") out[++n] = trim(cur)
  return n
}
'

report() { # case: one failure per finding on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}"
  done
}

fail_all() { # message: the evidence was missing, so every case that reads it fails
  local c
  for c in ${NEVER_CASES}; do arch_fail "${c}" "$1"; done
}

funcs="$(arch_read_go_functions)" || { fail_all "no Go source found, so nothing can be checked"; arch_done; }
pkg="$(arch_in "$(arch_path_re login-proxy-package)" <<<"${funcs}")"
gate="$(arch_in "$(arch_path_re login-gate-file)" <<<"${funcs}")"
value_file="$(arch_in "$(arch_path_re login-value-file)" <<<"${funcs}")"
[ -n "${pkg}" ] || { fail_all "the login proxy package $(arch_define login-proxy-package) holds no Go source"; arch_done; }

# sends-to-another-host
check_sends_to_another_host() {
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  awk -v tr="$(arch_define forward-transport)" -v addr="$(arch_define forward-address)" "${AWK_LIB}"'
    function literal_text(i,    d, t, j) { d = 0; t = ""; for (j = i; j <= n; j++) { t = t " " code[j]; d += braces(code[j]); if (d <= 0 && j > i) break; if (d <= 0 && index(code[j], "{") > 0 && j == i) break }; return t }
    function field(t, name,    p, rest, out) { p = match(t, "(^|[^A-Za-z0-9_])" name ":"); if (!p) return "\001"; rest = substr(t, RSTART + RLENGTH); rest = "(" rest; args(rest, 1, out); return out[1] }
    function param_index(f, v,    k) { for (k = 1; k <= np[f]; k++) if (pname[f, k] == v) return k; return 0 }
    {
      parse(); s = trim(s); n++; code[n] = s; where[n] = at; fname[n] = fn
      if (s ~ /^func /) {
        sig = s; sub(/^func (\([^)]*\) )?[A-Za-z_0-9]+\(/, "", sig); sub(/\).*/, "", sig)
        np[fn] = split(sig, ps, ",")
        for (k = 1; k <= np[fn]; k++) { v = trim(ps[k]); sub(/ .*/, "", v); pname[fn, k] = v }
      }
    }
    END {
      for (i = 1; i <= n; i++) {
        s = code[i]; f = fname[i]
        if (s ~ /httputil\.NewSingleHostReverseProxy\(/) print where[i] ": makes a reverse proxy that is not a struct literal with the forward transport"
        if (s ~ /\.Transport[[:space:]]*=([^=]|$)/) print where[i] ": assigns a Transport after the reverse proxy literal"
        if (s ~ /\.Proxy[[:space:]]*=([^=]|$)/) print where[i] ": sets a proxy on a transport"
        if (s ~ /http\.Transport\{/ && f != tr) print where[i] ": makes a transport outside the forward transport " tr
        if (s ~ /Dial[A-Za-z]*\(/ && !(f == tr && word(s, "loopback\\." addr))) print where[i] ": dials somewhere other than the forward address loopback." addr
        if (s ~ /httputil\.ReverseProxy\{/) {
          v = field(literal_text(i), "Transport")
          if (v == "\001") print where[i] ": a reverse proxy literal sets no Transport"
          else if (v ~ ("^" tr "\\(")) continue
          else if ((k = param_index(f, v)) > 0) { via[f] = k; viaat[f] = where[i] }
          else print where[i] ": a reverse proxy literal sets its Transport to " v ", not what " tr " returns"
        }
        if (f == tr && s ~ /^return &?http\.Transport\{/) {
          t = literal_text(i); found = 1
          if (t !~ /(^|[^A-Za-z0-9_])DialContext:/) print where[i] ": the forward transport sets no DialContext"
          else if (!word(substr(t, index(t, "DialContext:")), "loopback\\." addr)) print where[i] ": the DialContext of the forward transport does not dial loopback." addr
          if (t ~ /(^|[^A-Za-z0-9_])Proxy:/) print where[i] ": the forward transport sets a proxy"
        }
      }
      if (!found) print "the forward transport " tr " does not return an http.Transport literal"
      for (g in via) for (i = 1; i <= n; i++) {
        s = code[i]; if (s ~ /^func / && fname[i] == g) continue
        while (match(s, "(^|[^A-Za-z0-9_.])" g "\\(")) {
          m = args(s, RSTART + RLENGTH - 1, a)
          if (m < via[g] || a[via[g]] !~ ("^" tr "\\(")) print where[i] ": a call of " g " fills the Transport of the reverse proxy at " viaat[g] " with something other than " tr
          s = substr(s, RSTART + RLENGTH)
        }
      }
    }
  ' <<<"${pkg}"
}
report sends-to-another-host <<<"$(check_sends_to_another_host)"

# serves-without-the-session-cookie
# Honors one-time-address-needs-no-cookie: the token redeemer and a not-found answer may come before the session check,
# because only a call that reaches the reverse proxy is a forwarding step.
check_serves_without_session() {
  local forwarders
  forwarders="$(grep -E '\.ServeHTTP\(' <<<"${pkg}" | sed -nE 's/^[^[]*\[([A-Za-z_0-9]+)\].*/\1/p' | grep -vx 'ServeHTTP' | sort -u | paste -sd '|')"
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  awk -v check="$(arch_define session-check)" -v fwd="${forwarders}" "${AWK_LIB}"'
    function callee(x) { return "([A-Za-z_]+\\.)?" x "\\(" }
    function call(x) { return "(^|[^A-Za-z0-9_])" callee(x) }
    function refusal(x) {
      if (x ~ /&&/ || x !~ /^if /) return 0
      if (x ~ ("!" callee(check))) return 1
      if (x ~ ("^if [A-Za-z_]+ :?= " callee(check) ".*; ![A-Za-z_]+ \\{$")) return 1
      return verdict != "" && x ~ ("^if (.*\\|\\| )?!" verdict "( \\|\\|.*)? \\{$")
    }
    function admission(x) { return x ~ ("^if " callee(check) "[^|]*\\) \\{$") }
    function step(x) { return x ~ /\.ServeHTTP\(/ || (fwd != "" && x ~ ("(^|[^A-Za-z0-9_])([A-Za-z_]+\\.)?(" fwd ")\\(")) }
    { parse(); sub(/^[[:space:]]+/, "", s) }
    fn != "ServeHTTP" { next }
    s ~ /^func / { seen = 1; depth = braces(s); next }
    s ~ ("^[A-Za-z_]+ :?= " callee(check)) { verdict = s; sub(/ .*/, "", verdict) }
    step(s) { taken++; if (!guarded && !inside) print at ": passes the request to the reverse proxy before " check " has refused a request without the session cookie" }
    depth == 1 && refusal(s) { refusing = 1; left = 0 }
    depth == 1 && admission(s) { inside = 1 }
    refusing && depth == 2 && s ~ /^(return($| )|panic\()/ { left = 1 }
    {
      depth += braces(s)
      if (refusing && depth == 1) { refusing = 0; if (left) guarded = 1; else print at ": carries on when " check " refuses" }
      if (inside && (depth == 1 || s ~ /^\} else/)) inside = 0
    }
    END {
      if (!seen) print "the gate file has no ServeHTTP method"
      else if (!taken) print "ServeHTTP of the gate file never passes a request to the reverse proxy, so nothing shows the session check comes first"
    }
  ' <<<"${gate}"
}
report serves-without-the-session-cookie <<<"$(check_serves_without_session)"

# token-used-twice
check_token_used_twice() {
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  awk -v taker="$(arch_define token-taker)" -v redeemer="$(arch_define token-redeemer)" "${AWK_LIB}"'
    function makes_session(x) { return x ~ /\.sessions[[:space:]]*=([^=]|$)/ || x ~ /SetCookie\(/ }
    { parse(); sub(/^[[:space:]]+/, "", s) }
    fn == taker {
      has_taker = 1
      if (s ~ /\.tokens[[:space:]]*=([^=]|$)/ && s !~ /\.tokens[[:space:]]*=[[:space:]]*[A-Za-z_]+\.tokens$/) removes = 1
      if (s ~ /(^|[^A-Za-z0-9_])delete\([^,]*tokens/) removes = 1
    }
    fn != redeemer { next }
    s ~ /^func / { has_redeemer = 1; depth = braces(s); next }
    s ~ ("(^|[^A-Za-z0-9_.])([A-Za-z_]+\\.)?" taker "\\(") {
      took = 1
      if (match(s, /^(if )?[A-Za-z_]+(, [A-Za-z_]+)? :?= /)) { v = substr(s, 1, RLENGTH); sub(/^if /, "", v); sub(/ .*/, "", v); sub(/,.*/, "", v); tok = v; ok = substr(s, 1, RLENGTH); ok = (ok ~ /, /) ? ok : ""; sub(/^[^,]*, /, "", ok); sub(/ .*/, "", ok) }
    }
    depth == 1 && tok != "" && s ~ /^if / && (word(s, tok " == nil") || (ok != "" && s ~ ("!" ok "([^A-Za-z0-9_]|$)"))) && s !~ /&&/ { refusing = 1; left = 0 }
    refusing && depth == 2 && s ~ /^return($| )/ { left = 1 }
    makes_session(s) && !guarded { print at ": " redeemer " makes a session before it has taken a one-time token from " taker }
    { depth += braces(s); if (refusing && depth == 1) { refusing = 0; if (left) guarded = 1 } }
    END {
      if (!has_taker) print "the login proxy package has no token taker " taker
      else if (!removes) print "the token taker " taker " does not remove the token from the tokens the listener holds"
      if (!has_redeemer) print "the login proxy package has no token redeemer " redeemer
      else if (!took) print "the token redeemer " redeemer " never takes a token from " taker
    }
  ' <<<"${pkg}"
}
report token-used-twice <<<"$(check_token_used_twice)"

# credential-logged-or-stored
# Honors other-text-is-answered: a line that writes to the browser is a finding only when it carries the credential
# value, so the refusal page and the redirect page are never findings.
WRITERS='(^|[^A-Za-z0-9_.])(fmt\.(Print|Println|Printf|Fprint|Fprintf|Fprintln|Errorf)|errors\.New|log\.[A-Za-z]+|slog\.[A-Za-z]+|print|println|http\.(Error|Redirect|SetCookie|ServeContent)|io\.(WriteString|Copy|CopyN)|os\.(WriteFile|Create|OpenFile))\(|\.(Write|WriteString|Print|Printf|Println|Info|Infof|Warn|Warnf|Debug|Debugf|Log|Logf|Fatal|Fatalf|Panic|Panicf|Encode|Execute|ExecuteTemplate)\(|\.Error\([^)]|os\.(Stdout|Stderr)|\.Header\(\)\.(Set|Add)\('
check_credential_logged() {
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  ARCH_WRITERS="${WRITERS}" awk -v reveal="$(arch_define secret-reveal)" -v header="$(arch_define login-header)" -v apply="$(arch_define login-apply)" \
    -v vfile="./$(arch_define login-value-file)" "${AWK_LIB}"'
    function tainted(f, x,    k) {
      if (x ~ ("\\." reveal "\\(\\)")) return 1
      if (x ~ ("\\.(Get|Values)\\((" hdr ")\\)") || x ~ ("\\[(" hdr ")\\]")) return 1
      for (k in taint) if (index(k, f SUBSEP) == 1 && word(x, substr(k, length(f) + 2))) return 1
      for (k in tfunc) if (x ~ ("(^|[^A-Za-z0-9_])" k "\\(")) return 1
      for (k in applied) if (index(k, f SUBSEP) == 1 && word(x, applied[k])) return 1
      return 0
    }
    function lhs(f, x,    l, parts, k, v) {
      if (!match(x, /^[[:space:]]*(var )?[A-Za-z_][A-Za-z_0-9]*(, *[A-Za-z_][A-Za-z_0-9]*)* *(:=|=|\+=) /)) return
      l = substr(x, 1, RLENGTH); sub(/^[[:space:]]*(var )?/, "", l); sub(/ *(:=|=|\+=) $/, "", l)
      split(l, parts, ","); for (k in parts) { v = trim(parts[k]); if (v != "_") taint[f, v] = 1 }
    }
    function into_params(x,    g, rest, m, a, j) {
      for (g in np) { rest = x
        while (match(rest, "(^|[^A-Za-z0-9_])" g "\\(")) {
          m = args(rest, RSTART + RLENGTH - 1, a)
          for (j = 1; j <= m && j <= np[g]; j++) if (tainted(cur, a[j]) && pname[g, j] != "" && pname[g, j] != "_") taint[g, pname[g, j]] = 1
          rest = substr(rest, RSTART + RLENGTH)
        }
      }
    }
    function respish(f, x,    k) {
      if (x ~ /\.Header\(\)/) return 1
      for (k in resp) if (index(k, f SUBSEP) == 1 && word(x, substr(k, length(f) + 2))) return 1
      return 0
    }
    {
      parse(); n++; code[n] = s; where[n] = at; fname[n] = fn; fpath[n] = path
      if (s ~ ("^[[:space:]]*(const )?[A-Za-z_][A-Za-z_0-9]*[[:space:]]*=[[:space:]]*\"" header "\"")) { c = s; sub(/^[[:space:]]*(const )?/, "", c); sub(/[[:space:]=].*/, "", c); consts[c] = 1 }
      if (s ~ /^func /) {
        sig = s; sub(/^func (\([^)]*\) )?[A-Za-z_0-9]+\(/, "", sig); sub(/\).*/, "", sig)
        np[fn] = split(sig, ps, ","); last = ""
        for (k = np[fn]; k >= 1; k--) { v = trim(ps[k]); t = v; sub(/^[^ ]+ /, "", t); if (v ~ / /) last = t; else t = last; sub(/ .*/, "", v); pname[fn, k] = v
          if (t ~ /http\.ResponseWriter|\*http\.Response$/) resp[fn, v] = 1 }
      }
    }
    END {
      hdr = "\"" header "\""; for (c in consts) hdr = hdr "|" c
      for (i = 1; i <= n; i++) if (code[i] ~ /^[[:space:]]*[A-Za-z_]+ :?= /) {
        s = code[i]; v = s; sub(/^[[:space:]]*/, "", v); sub(/ .*/, "", v)
        if (respish(fname[i], substr(s, index(s, "=") + 1)) || s ~ /= *[A-Za-z_]+\.Header$/ && respish(fname[i], s)) resp[fname[i], v] = 1
      }
      for (i = 1; i <= n; i++) if (match(code[i], ("\\." apply "\\("))) {
        m = args(code[i], RSTART + RLENGTH - 1, a)
        if (m >= 1) { e = a[1]; gsub(/[^A-Za-z0-9_]/, "\\\\&", e); applied[fname[i], a[1]] = e }
        if (m >= 1 && respish(fname[i], a[1])) print where[i] ": applies the login to the headers of the response"
      }
      for (round = 1; round <= 6; round++) for (i = 1; i <= n; i++) {
        cur = fname[i]; s = code[i]
        if (s ~ /^func / || !tainted(cur, s)) continue
        lhs(cur, s)
        if (s ~ /(^|[^A-Za-z0-9_])return /) tfunc[cur] = 1
        into_params(s)
      }
      for (i = 1; i <= n; i++) {
        s = code[i]; f = fname[i]
        if (s ~ /^func /) continue
        if ((s ~ ENVIRON["ARCH_WRITERS"] || (s ~ /\.(Set|Add)\(/ && respish(f, s))) && tainted(f, s)) print where[i] ": writes the credential value"
      }
      for (i = 1; i <= n; i++) if (fpath[i] == vfile && fname[i] == apply) { seen = 1; body = body ";" code[i] }
      if (seen) {
        sub(/^;func [^{]*\{/, "", body); sub(/\}[[:space:]]*;?[[:space:]]*$/, "", body)
        m = split(body, st, ";")
        for (k = 1; k <= m; k++) { x = trim(st[k]); if (x == "") continue
          if (x !~ ("^[A-Za-z_]+\\.Set\\((" hdr "), .*\\)$")) print vfile ": login apply does more than set the header: " x }
      }
    }
  ' <<<"${pkg}
${value_file}"
}
[ -n "${value_file}" ] || arch_fail credential-logged-or-stored "the login value file $(arch_define login-value-file) holds no Go source"
report credential-logged-or-stored <<<"$(check_credential_logged)"

# cookie-sent-upstream
# Honors application-cookies-go-on: only a call of the cookie stripper is asked for, so what it leaves is not judged.
check_cookie_sent_upstream() {
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  awk -v strip="$(arch_define cookie-stripper)" "${AWK_LIB}"'
    function candidate(params, results,    m, v, a) {
      m = args("(" params ")", 1, a)
      if (params ~ /httputil\.ProxyRequest/) { kind = "pr"; for (v = 1; v <= m; v++) if (a[v] ~ /ProxyRequest/) { pn = a[v]; sub(/ .*/, "", pn); if (pn ~ /^\*/) pn = "" } return 1 }
      if (m == 1 && a[1] ~ /^([A-Za-z_]+ )?\*http\.Request$/ && trim(results) == "") { kind = "dir"; pn = a[1]; if (pn ~ /^\*/) pn = ""; sub(/ .*/, "", pn); return 1 }
      return 0
    }
    function judge(first, last, label,    j, outs, hdrs, x, v, ok, m, a, r) {
      if (pn == "" || pn == "_") { print where[first] ": " label " takes the outgoing request without a name, so the cookie stripper is never called on it"; return }
      if (kind == "pr") { outs[pn ".Out"] = 1; hdrs[pn ".Out.Header"] = 1 } else { outs[pn] = 1; hdrs[pn ".Header"] = 1 }
      ok = 0
      for (j = first; j <= last; j++) {
        x = trim(code[j])
        if (match(x, /^[A-Za-z_]+ :?= [A-Za-z_.]+$/)) { v = x; sub(/ .*/, "", v); r = x; sub(/^.*= /, "", r)
          if (r in outs) { outs[v] = 1; hdrs[v ".Header"] = 1 }
          if (r in hdrs) hdrs[v] = 1 }
        while (match(x, "(^|[^A-Za-z0-9_.])" strip "\\(")) { m = args(x, RSTART + RLENGTH - 1, a); if (a[1] in hdrs) ok = 1; x = substr(x, RSTART + RLENGTH) }
      }
      if (!ok) print where[first] ": " label " does not call " strip " on the headers of the outgoing request"
    }
    { parse(); n++; code[n] = s; where[n] = at; fname[n] = fn; fpath[n] = path }
    END {
      for (i = 1; i <= n; i++) {
        s = code[i]
        if (s ~ /^func /) {
          head = s; sub(/^func (\([^)]*\) )?[A-Za-z_0-9]+/, "", head)
          start = index(head, "("); m = args(head, start, a); p = ""; for (k = 1; k <= m; k++) p = p (k > 1 ? ", " : "") a[k]
          rest = head; d = 0; for (k = start; k <= length(rest); k++) { ch = substr(rest, k, 1); if (ch == "(") d++; if (ch == ")") { d--; if (d == 0) break } }
          res = substr(rest, k + 1); sub(/\{.*/, "", res)
          if (candidate(p, res)) { last = i; while (last < n && fname[last + 1] == fname[i] && fpath[last + 1] == fpath[i] && code[last + 1] !~ /^func /) last++; judge(i, last, fname[i]) }
          t = substr(s, 6)
        } else t = s
        while (match(t, /func\(/)) {
          lit = substr(t, RSTART + 4); m = args(lit, 1, a); p = ""; for (k = 1; k <= m; k++) p = p (k > 1 ? ", " : "") a[k]
          d = 0; for (k = 1; k <= length(lit); k++) { ch = substr(lit, k, 1); if (ch == "(") d++; if (ch == ")") { d--; if (d == 0) break } }
          res = substr(lit, k + 1); brace = index(res, "{"); res = (brace ? substr(res, 1, brace - 1) : res)
          next_at = RSTART + 5
          if (brace && candidate(p, res)) {
            dd = braces(substr(lit, k + brace)) + 1; last = i
            while (dd > 0 && last < n) { last++; dd += braces(code[last]) }
            judge(i, last, "a function literal")
          }
          t = substr(t, next_at)
        }
      }
    }
  ' <<<"${pkg}"
}
report cookie-sent-upstream <<<"$(check_cookie_sent_upstream)"

# follows-redirects
# Honors own-redirect-is-rewritten: rewriting the Location of an answer makes no request, so only clients and the
# request functions of the http package are findings.
report follows-redirects <<<"$(grep -E '(^|[^A-Za-z0-9_.])http\.(Client|DefaultClient|Get|Head|Post|PostForm)([^A-Za-z0-9_]|$)' <<<"${pkg}" |
  sed 's/$/ : makes a request of its own that would follow a redirect/')"

arch_done
