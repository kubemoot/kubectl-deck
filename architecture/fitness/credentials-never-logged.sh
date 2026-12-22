#!/usr/bin/env bash
# Rule: credentials-never-logged
# ADL: NEVER [credentials-never-logged] a credential is logged or printed: only the credential readers call Reveal, no source imports a logging package, and every goroutine and text UI command starts through the safego package so a panic value is never printed
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code and arch_read_go_functions (the lines of the shipped Go sources, with their function), judged with grep.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init credentials-never-logged "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# reveal-outside-the-readers
grep -E '\.Reveal\(' <<<"${code}" | arch_out "$(arch_path_re credential-readers)" |
  report reveal-outside-the-readers "calls Reveal outside the credential readers"

# imports-a-logger, narrowed by the allowance slog-file-may-import-slog
grep -E '^[^:]+:[0-9]+:[[:space:]]*(import )?([A-Za-z_]+ )?"log"[[:space:]]*$' <<<"${code}" |
  report imports-a-logger "imports the log package"
grep -E '^[^:]+:[0-9]+:[[:space:]]*(import )?([A-Za-z_]+ )?"log/slog"[[:space:]]*$' <<<"${code}" | arch_out "$(arch_path_re slog-file)" |
  report imports-a-logger "imports slog outside the slog file"

# bare-goroutine
grep -E '^[^:]+:[0-9]+:[[:space:]]*go [A-Za-z_(]' <<<"${code}" | arch_out "$(arch_path_re safego-package)" |
  report bare-goroutine "starts a goroutine with a go statement"

# bare-tea-command, narrowed by the channel waiters
waiters="$(arch_define channel-waiters)"
# and by the allowance safego-command-spans-lines: the literal on the line after the opening of the wrapper call
wrapped_on_the_line_above() { # file:line of a function literal: succeeds when the line above ends with safego.Cmd(
  local file="${1%%:*}" at="${1#*:}" above
  above="$(grep -E "^${file}:$((at - 1)):" <<<"${code}" || true)"
  grep -qE 'safego\.Cmd\([[:space:]]*$' <<<"${above}"
}
grep -E 'func\(\) tea\.Msg' <<<"${funcs}" | arch_in "$(arch_path_re tui-commands)" | grep -vE 'safego\.Cmd\(' |
  while IFS= read -r line; do
    name="$(sed -E 's/^[^:]+:[0-9]+:\[([^]]*)\].*/\1/' <<<"${line}")"
    [[ " ${waiters} " == *" ${name} "* ]] && continue
    wrapped_on_the_line_above "$(sed -E 's/^([^:]+:[0-9]+):.*/\1/' <<<"${line}")" && continue
    arch_fail bare-tea-command "${line}: a command function not wrapped in safego.Cmd"
  done
arch_done
