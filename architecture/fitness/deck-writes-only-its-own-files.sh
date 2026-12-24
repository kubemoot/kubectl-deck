#!/usr/bin/env bash
# Rule: deck-writes-only-its-own-files
# ADL: NEVER [deck-writes-only-its-own-files] the file writers name a file deck does not own: a new file, a history or a cache, is a decision recorded in the rule and not a side effect
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), its string literals split out by awk and judged with grep.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init deck-writes-only-its-own-files "${1:-}"
code="$(arch_read_go_code)" || { arch_fail names-another-file "no Go source found, so no file name can be checked"; arch_done; }

own="$(arch_define own-file-names)"
file_ext='\.(json|lock|tmp|log|db|txt|yaml|yml|toml|ini|cfg|bak|pid|sock|stop)$'
writers="$(arch_in "$(arch_path_re file-writers)" <<<"${code}")"

# literals: one line per string literal of the evidence on stdin, as kind<TAB>path<TAB>text, where kind is s for a
# quoted string and r for a raw one. Comments and rune literals are stepped over; a raw string or a block comment
# may run over several lines of one file.
literals() {
  awk '
    function emit(kind) { print kind "\t" path "\t" lit; lit = ""; state = "" }
    function quoted(c) {
      if (c == "\\") { lit = lit c substr(text, i + 1, 1); i++ }
      else if (c == state) { if (state == "\"") emit("s"); else { lit = ""; state = "" } }
      else lit = lit c
    }
    function raw(c) { if (c == "`") emit("r"); else lit = lit c }
    function block(c) { if (c == "*" && substr(text, i + 1, 1) == "/") { state = ""; i++ } }
    function plain(c,    two) {
      two = substr(text, i, 2)
      if (two == "//") i = length(text)
      else if (two == "/*") { state = "*"; i++ }
      else if (c == "\"" || c == "`" || c == "\047") state = c
    }
    {
      split($0, part, ":")
      if (part[1] != path) { path = part[1]; state = ""; lit = "" }
      text = substr($0, length(part[1]) + length(part[2]) + 3)
      for (i = 1; i <= length(text); i++) {
        c = substr(text, i, 1)
        if (state == "") plain(c)
        else if (state == "`") raw(c)
        else if (state == "*") block(c)
        else quoted(c)
      }
      if (state == "\"" || state == "\047") { state = ""; lit = "" }
    }
  '
}

# strangers <kind>: the literals of that kind that end like a file name and are not own names, as path<TAB>name.
# web-address-is-not-a-file-name: a web address that ends like a file name names no file, so it is left out.
strangers() {
  KIND="$1" OWN=" ${own} " EXT="${file_ext}" awk -F'\t' '
    $1 == ENVIRON["KIND"] && $3 ~ ENVIRON["EXT"] && index($3, "://") == 0 && index(ENVIRON["OWN"], " " $3 " ") == 0 { print $2 "\t" $3 }
  ' <<<"${found}"
}

# report <case> <kind>: fail the case for every stranger of that kind.
report() {
  local path name
  while IFS=$'\t' read -r path name; do
    [ -n "${path}" ] || continue
    arch_fail "$1" "${path}: names the file ${name}, which deck does not own"
  done <<<"$(strangers "$2")"
}

found="$(literals <<<"${writers}")"

# names-another-file
report names-another-file s

# names-another-file-in-a-raw-string
report names-another-file-in-a-raw-string r

# writes-the-kubeconfig
kube_re="$(arch_define kubeconfig-write-functions | tr -s ' ' '|' | sed 's/\./\\./g')"
while IFS= read -r hit; do
  [ -n "${hit}" ] || continue
  arch_fail writes-the-kubeconfig "${hit%%:*}: calls a kubeconfig write function: ${hit#*:*:}"
done <<<"$(grep -E "^[^:]*:[0-9]+:(.*[^A-Za-z0-9_.])?(${kube_re})\\(" <<<"${code}")"
arch_done
