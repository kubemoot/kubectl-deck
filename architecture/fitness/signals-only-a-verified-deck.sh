#!/usr/bin/env bash
# Rule: signals-only-a-verified-deck
# ADL: NEVER [signals-only-a-verified-deck] deck signals a process it has not verified to be kubectl-deck holding the port of a lock record that names its pid: only the stopper package signals, and only after its verification function has checked the program and the port
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-functions reader, its strings and comments removed by sed, judged by grep and awk
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init signals-only-a-verified-deck "${1:-}"

# code_only: drop string and rune literals, then comments, so that only code is judged.
code_only() {
  # shellcheck disable=SC2016 # the backquotes are the Go raw string, not a shell expansion
  sed -E -e 's/"([^"\\]|\\.)*"/""/g' -e "s/'([^'\\\\]|\\\\.)*'/0/g" -e 's/`[^`]*`/""/g' -e 's#//.*##'
}

# unverified_terminates <terminate-call> <verification-function>: the lines that call the terminate call with no call
# of the verification function earlier in the same function.
unverified_terminates() {
  awk -v term="[.]$1[(]" -v ver="(^|[^A-Za-z0-9_])$2[(]" '
    {
      file = $0; sub(/:.*/, "", file)
      code = $0; sub(/^[^:]*:[0-9]+:\[[^]]*\] /, "", code)
      if (file != last || code ~ /^(func|var|const|type) /) seen = 0
      last = file
      sub(/^func (\([^)]*\) )?[A-Za-z0-9_]+/, "", code)
      at = match(code, ver) ? RSTART : 0
      if (match(code, term) && !seen && !(at && at < RSTART)) print
      if (at) seen = 1
    }'
}

# missing_calls <function> <names>: "none" when no such function exists, else one "file name" line for each name that
# a definition of the function does not call.
missing_calls() {
  awk -v fn="$1" -v names="$2" '
    BEGIN { n = split(names, want, " ") }
    index($0, ":[" fn "] ") {
      file = $0; sub(/:.*/, "", file)
      code = $0; sub(/^[^:]*:[0-9]+:\[[^]]*\] /, "", code)
      sub(/^func (\([^)]*\) )?[A-Za-z0-9_]+/, "", code)
      defs[file] = 1
      for (i = 1; i <= n; i++) if (code ~ ("(^|[^A-Za-z0-9_])" want[i] "[(]")) has[file, want[i]] = 1
    }
    END {
      for (file in defs) { found = 1; for (i = 1; i <= n; i++) if (!((file, want[i]) in has)) print file, want[i] }
      if (!found) print "none"
    }'
}

# report <case> <message> <findings>: one failure for each line of the findings.
report() {
  local line
  while IFS= read -r line; do
    [ -z "${line}" ] || arch_fail "$1" "$2: ${line}"
  done <<<"$3"
}

stopper="$(arch_path_re stopper-package)"
signals="$(arch_define signal-calls)"
terminate="$(arch_define terminate-call)"
verify="$(arch_define verification-function)"
checks="$(arch_define program-checks)"
port_check="$(arch_define port-check-function)"
port_reader="$(arch_define port-reader)"

evidence="$(arch_read_go_functions | code_only)"
inside="$(arch_in "${stopper}" <<<"${evidence}")"

# signals-only-a-verified-deck/signals-outside-the-stopper
# signals-only-a-verified-deck/signal-zero-is-a-liveness-check: the liveness call and the conversion are removed first.
found="$(arch_out "${stopper}" <<<"${evidence}" |
  sed -e 's/\.Signal(syscall\.Signal(0))//g' -e 's/syscall\.Signal(0)//g' |
  grep -E "\.(${signals// /|})\(" || true)"
report signals-outside-the-stopper "signals outside the stopper package" "${found}"

# signals-only-a-verified-deck/terminates-without-verifying
found="$(unverified_terminates "${terminate}" "${verify}" <<<"${evidence}")"
report terminates-without-verifying "calls ${terminate} without calling ${verify} first" "${found}"

# signals-only-a-verified-deck/verification-skips-the-program
found="$(missing_calls "${verify}" "${checks}" <<<"${inside}")"
if [ "${found}" = none ]; then
  arch_fail verification-skips-the-program "no verification function ${verify} in the stopper package"
else
  report verification-skips-the-program "${verify} does not call a program check" "${found}"
fi

# signals-only-a-verified-deck/verification-skips-the-port: not judged when there is no verification function.
if [ "${found}" != none ]; then
  found="$(missing_calls "${verify}" "${port_check}" <<<"${inside}")"
  report verification-skips-the-port "${verify} does not call the port check" "${found}"
  found="$(missing_calls "${port_check}" "${port_reader}" <<<"${inside}")"
  [ "${found}" != none ] || found="no function ${port_check}"
  report verification-skips-the-port "${port_check} does not call the port reader" "${found}"
fi

arch_done
