#!/usr/bin/env bash
# Rule: signals-only-a-verified-deck
# ADL: NEVER [signals-only-a-verified-deck] deck signals a process it has not verified to be kubectl-deck holding the port of a lock record that names its pid: only the stopper package signals, and only after its verification function has checked the program and the port; the one exception is the command the up command started itself and still holds, which the command relay package passes SIGINT and SIGTERM
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go lines with the function that holds each), judged with awk and grep.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init signals-only-a-verified-deck "${1:-}"

raw="$(arch_read_go_functions)" || {
  arch_fail no-verification-function "no Go source found, so the stopper package has no verification function and no signal call can be checked"
  arch_done
}

alt() { # words: one alternation of the words, dots escaped
  local w out=""
  for w in "$@"; do out="${out:+${out}|}${w//./\\.}"; done
  printf '%s' "${out}"
}
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# shellcheck disable=SC2046 # the DEFINE values are lists of words
signal_re="$(alt $(arch_define signal-calls))"
terminate="$(arch_define terminate-call)"
verifier="$(arch_define verification-function)"
port_check="$(arch_define port-check-function)"
port_reader="$(arch_define port-reader)"
held="$(arch_define held-command)"
passed="$(arch_define passed-signals)"
stopper_re="$(arch_path_re stopper-package)"
relay_re="$(arch_path_re command-relay-package)"

# Each line as path TAB line TAB function TAB code: string and rune literals emptied, a trailing comment dropped, the
# name a func line declares removed (a declaration is not a call), and the liveness check of
# signal-zero-is-a-liveness-check (a call of Signal on syscall.Signal(0), and that conversion) taken out of the code.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
code="$(awk '
  {
    i = index($0, ":"); path = substr($0, 1, i - 1); rest = substr($0, i + 1)
    j = index(rest, ":"); ln = substr(rest, 1, j - 1); rest = substr(rest, j + 1)
    k = index(rest, "] "); fn = substr(rest, 2, k - 2); text = substr(rest, k + 2)
    gsub(/\t/, " ", text)
    gsub(/"([^"\\]|\\.)*"/, "\"\"", text)
    gsub(/`[^`]*`/, "``", text)
    gsub(/'\''([^'\''\\]|\\.)*'\''/, "0", text)
    sub(/[[:space:]]*\/\/.*$/, "", text)
    if (text ~ /^func[[:space:]]/) sub(/^func[[:space:]]+(\([^)]*\)[[:space:]]*)?[A-Za-z0-9_]+/, "func", text)
    gsub(/Signal[[:space:]]*\([[:space:]]*syscall\.Signal[[:space:]]*\([[:space:]]*0[[:space:]]*\)[[:space:]]*\)/, "liveness()", text)
    gsub(/syscall\.Signal[[:space:]]*\([[:space:]]*0[[:space:]]*\)/, "zero", text)
    print path "\t" ln "\t" fn "\t" text
  }' <<<"${raw}")"

# signals-outside-the-stopper (signal-zero-is-a-liveness-check is honored above): a signal call outside the stopper and
# command relay packages. A method named in an interface (outside every function) is a declaration, not a call.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
KEEP="${stopper_re}|${relay_re}" awk -F'\t' -v sre="${signal_re}" '
  $1 ~ ENVIRON["KEEP"] { next }
  $3 == "" && $4 ~ ("^[[:space:]]*(" sre ")[[:space:]]*\\(") { next }
  $4 ~ ("(^|[^A-Za-z0-9_])(" sre ")[[:space:]]*\\(") { print $1 ":" $2 ":" $4 }
' <<<"${code}" | report signals-outside-the-stopper "a signal call outside the stopper package and the command relay package"

# passes-on-to-its-own-command (allowance), passes-on-to-another-process, passes-on-other-signals: each signal call of
# the command relay package, by what it is called on and what it sends. A variable is the signal received, allowed only
# when the function's text before the call returns and compares it with passed signals and names no other signal.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
relay="$(RRE="${relay_re}" awk -F'\t' -v sre="${signal_re}" -v held="${held}" -v passed="${passed}" '
  function argument(s,   d, c, n) { # the text inside the parentheses that open s
    d = 0
    for (n = 1; n <= length(s); n++) {
      c = substr(s, n, 1)
      if (c == "(") { d++; if (d == 1) start = n + 1 }
      if (c == ")") { d--; if (d == 0) return substr(s, start, n - start) }
    }
    return substr(s, start)
  }
  function named(s, is,   m) { # 1 when s names a signal other than the passed ones; is[] gets those it names
    m = 0
    while (match(s, /(syscall|unix|os|windows)\.(SIG[A-Z0-9]+|Interrupt|Kill)([^A-Za-z0-9_(]|$)/)) {
      sig = substr(s, RSTART, RLENGTH); sub(/[^A-Za-z0-9_.]$/, "", sig)
      if (!(sig in ok)) m = 1; else is[sig] = 1
      s = substr(s, RSTART + RLENGTH)
    }
    return m
  }
  function guarded(v,   prior, seen, any) { # the function returns first unless v is one of the passed signals
    prior = body
    if (prior !~ /(^|[^A-Za-z0-9_])return([^A-Za-z0-9_]|$)/) return 0
    if (prior !~ ("(^|[^A-Za-z0-9_])" v "[[:space:]]*(==|!=)|(==|!=)[[:space:]]*" v "([^A-Za-z0-9_]|$)|switch[[:space:]]+" v "([^A-Za-z0-9_]|$)")) return 0
    split("", seen)
    if (named(prior, seen)) return 0
    any = 0
    for (q in seen) any = 1
    return any
  }
  function judge(where, recv, name, arg,   oth) {
    if (recv != held) { print "passes-on-to-another-process\t" where ": " name " is called on " (recv == "" ? "no held command" : recv) ", not " held; return }
    if (name != "Signal") { print "passes-on-other-signals\t" where ": " name " on " held " sends a signal other than the passed signals"; return }
    gsub(/^[[:space:]]+|[[:space:]]+$/, "", arg)
    if (arg in ok) return
    if (arg ~ /^[A-Za-z_][A-Za-z0-9_]*$/ && !(arg ~ /^(nil|true|false)$/)) {
      if (!guarded(arg)) print "passes-on-other-signals\t" where ": the signal received is passed on without first returning unless it is one of the passed signals"
      return
    }
    print "passes-on-other-signals\t" where ": sends " arg ", not one of the passed signals"
  }
  BEGIN { n = split(passed, p, " "); for (i = 1; i <= n; i++) ok[p[i]] = 1 }
  $1 !~ ENVIRON["RRE"] { next }
  ($1 SUBSEP $3) != key { key = $1 SUBSEP $3; body = "" }
  $3 == "" && $4 ~ ("^[[:space:]]*(" sre ")[[:space:]]*\\(") { next }
  {
    t = $4
    while (match(t, "(^|[^A-Za-z0-9_])(" sre ")[[:space:]]*\\(")) {
      head = substr(t, 1, RSTART + RLENGTH - 1); call = substr(t, RSTART + RLENGTH - 1); next_t = substr(t, RSTART + RLENGTH)
      sub(/[[:space:]]*\($/, "", head)
      name = head; sub(/^.*[^A-Za-z0-9_]/, "", name)
      recv = substr(head, 1, length(head) - length(name))
      if (recv ~ /\.$/) { sub(/\.$/, "", recv); sub(/^.*[^A-Za-z0-9_.]/, "", recv) } else recv = ""
      judge($1 ":" $2 ":" $4, recv, name, argument(call))
      t = next_t
    }
    body = body " " $4 "\n"
  }
' <<<"${code}")"
grep -E '^passes-on-to-another-process	' <<<"${relay}" | cut -f2- | report passes-on-to-another-process "a signal call of the command relay package on anything but the held command"
grep -E '^passes-on-other-signals	' <<<"${relay}" | cut -f2- | report passes-on-other-signals "a signal call of the command relay package that may send a signal other than the passed signals"

# terminates-without-verifying: a terminate call in a function whose text before it has no call of the verification function.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
awk -F'\t' -v term="${terminate}" -v ver="${verifier}" '
  function at(s, w,   r) { r = match(s, "(^|[^A-Za-z0-9_])" w "[[:space:]]*\\("); return r ? RSTART : 0 }
  $3 == "" { next }
  ($1 SUBSEP $3) != key { key = $1 SUBSEP $3; verified = 0 }
  {
    tp = at($4, term); vp = at($4, ver)
    if (tp && !verified && !(vp && vp < tp)) print $1 ":" $2 ":" $4
    if (vp) verified = 1
  }
' <<<"${code}" | report terminates-without-verifying "a terminate call with no call of the verification function earlier in its function"

# no-verification-function: the stopper package declares the verification function. Without it,
# verification-skips-the-program and verification-skips-the-port are not judged.
stopper="$(SRE="${stopper_re}" awk -F'\t' '$1 ~ ENVIRON["SRE"]' <<<"${code}")"
calls_in() { # function, callee: 1 when a line of the stopper function (its declaration aside) calls the callee
  awk -F'\t' -v f="$1" -v c="$2" '
    $3 == f && $4 !~ /^func/ && $4 ~ ("(^|[^A-Za-z0-9_])" c "[[:space:]]*\\(") { n = 1 }
    END { print n + 0 }' <<<"${stopper}"
}
declared="$(awk -F'\t' -v f="${verifier}" '$3 == f && $4 ~ /^func/ { n = 1 } END { print n + 0 }' <<<"${stopper}")"
if [ "${declared}" = 0 ]; then
  arch_fail no-verification-function "the stopper package declares no function ${verifier}, so nothing is checked before a signal"
  arch_done
fi

# verification-skips-the-program
for check in $(arch_define program-checks); do
  [ "$(calls_in "${verifier}" "${check}")" = 1 ] ||
    arch_fail verification-skips-the-program "${verifier} in the stopper package does not call ${check}"
done

# verification-skips-the-port
[ "$(calls_in "${verifier}" "${port_check}")" = 1 ] ||
  arch_fail verification-skips-the-port "${verifier} in the stopper package does not call ${port_check}"
[ "$(calls_in "${port_check}" "${port_reader}")" = 1 ] ||
  arch_fail verification-skips-the-port "${port_check} in the stopper package does not call ${port_reader}"
arch_done
