#!/usr/bin/env bash
# Rule: signals-only-a-verified-deck
# ADL: NEVER [signals-only-a-verified-deck] deck signals a process it has not verified to be kubectl-deck holding the port of a lock record that names its pid: only the stopper package signals, and only after its verification function has checked the program and the port
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: the go-functions reader, judged with grep and awk
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init signals-only-a-verified-deck "${1:-}"

stopper="$(arch_path_re stopper-package)"
signal_calls="$(arch_define signal-calls)"
terminate="$(arch_define terminate-call)"
verify="$(arch_define verification-function)"
checks="$(arch_define program-checks)"
port_check="$(arch_define port-check-function)"
port_reader="$(arch_define port-reader)"

# clean_code: drop literals and comments, which call nothing, and the syscall.Signal(0) liveness forms
# (signal-zero-is-a-liveness-check).
clean_code() {
  awk '{
    at = index($0, ":[")
    end = at + index(substr($0, at), "] ")
    head = substr($0, 1, end)
    code = substr($0, end + 1)
    gsub(/"([^"\\]|\\.)*"|\047([^\047\\]|\\.)*\047|`[^`]*`/, "_", code)
    gsub(/\/\*([^*]|\*+[^*\/])*\*+\//, " ", code)
    sub(/\/\/.*/, "", code)
    gsub(/\.Signal\([[:space:]]*syscall\.Signal\(0\)[[:space:]]*\)/, ".liveness", code)
    gsub(/syscall\.Signal\(0\)/, "0", code)
    print head " " code
  }'
}

# body_of <function>: the lines of that function in the stopper package, without the header that declares its name.
body_of() {
  arch_in "${stopper}" <<<"${code}" |
    ARCH_FN="$1" awk '
      index($0, ":[" ENVIRON["ARCH_FN"] "] ") {
        sub(/\] func (\([^)]*\) )?[A-Za-z0-9_]+/, "] ")
        print
      }'
}

# calls <name> <text>: whether the text holds a call of the name.
calls() {
  grep -cE "(^|[^A-Za-z0-9_])$1[[:space:]]*(\[[^]]*\])?\(" <<<"$2" >/dev/null
}

raw="$(arch_read_go_functions)" || raw=""
code="$(clean_code <<<"${raw}")"

# signals-outside-the-stopper (signal-zero-is-a-liveness-check is honored by clean_code)
found="$(arch_out "${stopper}" <<<"${code}" | grep -E "\.(${signal_calls// /|})[[:space:]]*\(")"
while IFS= read -r line; do
  [ -n "${line}" ] && arch_fail signals-outside-the-stopper "signal call outside the stopper package: ${line}"
done <<<"${found}"

# terminates-without-verifying
found="$(ARCH_TERM="\\.${terminate}[[:space:]]*\\(" ARCH_VERIFY="(^|[^A-Za-z0-9_])${verify}[[:space:]]*\\(" awk '
  {
    split($0, part, ":")
    text = substr($0, index($0, "] ") + 2)
    key = part[1] SUBSEP substr($0, index($0, ":["), index($0, "] ") - index($0, ":["))
    if (text ~ /^func /) {
      delete seen[key]
      sub(/^func (\([^)]*\) )?[A-Za-z0-9_]+/, "", text)
    }
    v = match(text, ENVIRON["ARCH_VERIFY"]) ? RSTART : 0
    t = match(text, ENVIRON["ARCH_TERM"]) ? RSTART : 0
    if (t && !(key in seen) && !(v && v < t)) print
    if (v) seen[key] = 1
  }' <<<"${code}")"
while IFS= read -r line; do
  [ -n "${line}" ] && arch_fail terminates-without-verifying "${terminate} called before ${verify}: ${line}"
done <<<"${found}"

verify_body="$(body_of "${verify}")"

# verification-skips-the-program (not judged without a verification function)
skips_program() {
  local check
  for check in ${checks}; do
    calls "${check}" "${verify_body}" ||
      arch_fail verification-skips-the-program "${verify} does not call ${check}"
  done
}

# verification-skips-the-port (not judged without a verification function)
skips_port() {
  calls "${port_check}" "${verify_body}" ||
    arch_fail verification-skips-the-port "${verify} does not call ${port_check}"
  calls "${port_reader}" "$(body_of "${port_check}")" ||
    arch_fail verification-skips-the-port "${port_check} does not call ${port_reader}"
}

# no-verification-function
if [ -z "${verify_body}" ]; then
  arch_fail no-verification-function "the stopper package has no function ${verify}"
else
  skips_program
  skips_port
fi

arch_done
