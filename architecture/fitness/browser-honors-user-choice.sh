#!/usr/bin/env bash
# Rule: browser-honors-user-choice
# ADL: ASSERT [browser-honors-user-choice] the opener resolves the BROWSER variable first, then the platform's default web browser for https, and reaches the file-type association only when neither resolves: Open tries the variable before the platform command, and OpenFile tries the variable and the default browser command before the association
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_functions (the shipped Go sources by function), judged with grep and awk by the line where each call first appears.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init browser-honors-user-choice "${1:-}"
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
opener="$(arch_in "$(arch_path_re opener-file)" <<<"${funcs}")"

# names_holding <literal>: the functions whose code holds the literal, one name per line
names_holding() { grep -F -- "$1" <<<"${funcs}" | sed -n 's/^[^:]*:[0-9]*:\[\([^]]*\)\] .*/\1/p' | sort -u; }

# calls_re <names>: a regular expression for a call to any of the names, one per line on standard input
calls_re() { paste -sd'|' | sed 's/.*/(^|[^A-Za-z0-9_])(&)[(]/'; }

# first_line <function> <regex>: the line of the first statement of the function in the opener file that matches, else 0
first_line() {
  awk -v fn="$1" -v re="$2" '
    { head = "^[^:]*:[0-9]+:\\[" fn "\\] "
      if ($0 !~ head) next
      split($0, a, ":"); t = $0; sub(/^[^:]*:[0-9]+:\[[^]]*\] /, "", t)
      if (t ~ re) { print a[2]; found = 1; exit } }
    END { if (!found) print 0 }' <<<"${opener}"
}

# before <line> <other>: true when the line exists and comes no later than the other (0 means absent)
before() { [ "$1" -gt 0 ] && { [ "$2" -eq 0 ] || [ "$1" -le "$2" ]; }; }

readers="$(names_holding '"BROWSER"')"
[ -n "${readers}" ] || arch_fail "no function holds the BROWSER variable"
read_re='"BROWSER"'
[ -z "${readers}" ] || read_re="\"BROWSER\"|$(calls_re <<<"${readers}")"
platform="$(names_holding '"xdg-open"')"
platform_re='a^b'
[ -z "${platform}" ] || platform_re="$(calls_re <<<"${platform}")"
starter_re='(^|[^A-Za-z0-9_])(start|startFirst|Start)[(]'
assoc_re='(^|[^A-Za-z0-9_])openFileOnWSL[(]'
lookup_re='(^|[^A-Za-z0-9_])[A-Za-z]*[dD]efault[bB]rowser[A-Za-z]*[(]'

# opener-skips-the-browser-variable
var_line="$(first_line startFirst "${read_re}")"
cmd_line="$(first_line startFirst "${platform_re}")"
before "${var_line}" "${cmd_line}" || arch_fail opener-skips-the-browser-variable "startFirst does not read BROWSER before the platform command"

# launcher-skips-the-browser-variable
var_line="$(first_line OpenFile "${read_re}")"
start_line="$(first_line OpenFile "${starter_re}")"
before "${var_line}" "${start_line}" || arch_fail launcher-skips-the-browser-variable "OpenFile does not read BROWSER before it starts any opener"

# launcher-skips-the-default-browser
look_line="$(first_line OpenFile "${lookup_re}")"
before "${look_line}" "${start_line}" || arch_fail launcher-skips-the-default-browser "OpenFile does not look up the default browser command before it starts the opener"

# association-before-the-handler (not judged with no lookup: launcher-skips-the-default-browser judges that)
assoc_line="$(first_line OpenFile "${assoc_re}")"
if [ "${look_line}" -gt 0 ] && [ "${assoc_line}" -gt 0 ] && [ "${assoc_line}" -lt "${look_line}" ]; then
  arch_fail association-before-the-handler "OpenFile reaches the WSL association before it looks up the default browser command"
fi

# variable-reader-may-have-any-name: an allowance, honored by finding the reader as the function that holds the variable name
arch_done
