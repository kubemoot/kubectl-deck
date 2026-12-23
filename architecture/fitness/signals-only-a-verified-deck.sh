#!/usr/bin/env bash
# Rule: signals-only-a-verified-deck
# ADL: NEVER [signals-only-a-verified-deck] deck signals a process it has not verified to be kubectl-deck holding the port of the record: only the stopper package signals, and only after its verification function has checked the program and the port
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources with the function of each line, read once), judged by one awk pass over the calls.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init signals-only-a-verified-deck "${1:-}"
code="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

# names_re <define name>: its names as an alternation.
names_re() { arch_define "$1" | tr ' ' '|'; }

# One pass over every code line. Each finding is printed as: case TAB where TAB message.
# The liveness check, a call of Signal with syscall.Signal(0), is removed from a line before it is judged
# (signal-zero-is-a-liveness-check).
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
awk_program='
function emit(c, where, m) { printf "%s\t%s\t%s\n", c, where, m }
function calls(t, name) { return t ~ ("(^|[^A-Za-z0-9_])" name "[(]") && t !~ ("^func ([(][^)]*[)] )?" name "[(]") }
{
  match($0, /^[^:]*:[0-9]+:/)
  where = substr($0, 1, RLENGTH - 1)
  rest = substr($0, RLENGTH + 1)
  path = substr($0, 1, index($0, ":") - 1)
  match(rest, /^\[[^]]*\] /)
  fn = substr(rest, 2, RLENGTH - 3)
  t = substr(rest, RLENGTH + 1)
  sub(/\/\/.*$/, "", t)
  gsub(/[.]Signal[(]syscall[.]Signal[(]0[)][)]/, "", t)
  key = path SUBSEP fn
  if (path !~ stopper && t ~ ("[.](" signals ")[(]")) emit("signals-outside-the-stopper", where, "signals a process outside the stopper package: " t)
  if (calls(t, verify)) verified[key] = 1
  if (t ~ ("[.](" terminate ")[(]") && !(key in verified)) emit("terminates-without-verifying", where, fn " terminates a process without calling " verify " first")
  if (path ~ stopper && fn == verify) {
    found = where
    for (i in programs) if (calls(t, programs[i])) seen[programs[i]] = 1
    if (calls(t, portcheck)) seen[portcheck] = 1
  }
  if (path ~ stopper && fn == portcheck && calls(t, reader)) read = 1
}
BEGIN {
  stopper = ENVIRON["stopperre"]
  split(programlist, a, " "); for (i in a) programs[i] = a[i]
}
END {
  if (found == "") { emit("verification-skips-the-program", "the stopper package", "there is no function " verify); exit }
  for (i in programs) if (!(programs[i] in seen)) emit("verification-skips-the-program", found, verify " does not call " programs[i])
  if (!(portcheck in seen)) emit("verification-skips-the-port", found, verify " does not call " portcheck)
  else if (!read) emit("verification-skips-the-port", found, portcheck " does not call " reader)
}'
findings="$(stopperre="$(arch_path_re stopper-package)" awk -v signals="$(names_re signal-calls)" \
  -v terminate="$(names_re terminate-call)" -v verify="$(arch_define verification-function)" \
  -v programlist="$(arch_define program-checks)" -v portcheck="$(arch_define port-check-function)" \
  -v reader="$(arch_define port-reader)" "${awk_program}" <<<"${code}")"

# signals-outside-the-stopper, terminates-without-verifying, verification-skips-the-program,
# verification-skips-the-port
while IFS=$'\t' read -r case where message; do
  [ -z "${case}" ] || arch_fail "${case}" "${where}: ${message}"
done <<<"${findings}"
# signal-zero-is-a-liveness-check: an allowance, honored above, never failed
arch_done
