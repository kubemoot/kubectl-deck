# shellcheck shell=bash
# The evidence readers: one per DEFINE SOURCE of adl/sources.adl, named arch_read_<source> with its hyphens as
# underscores. Sourced by lib.sh. Hand-written and tested by verify/; a generator never writes them.
#
# A reader returns evidence and never a verdict. It prints lines, each ./path:line:text, and never calls arch_fail. It
# exits 0 when the source held something to read, even when no line matched, and 1 when it held nothing (no Go
# source). The function decides what that means. A pattern argument is an extended regular expression, matched without
# regard to letter case against the text of a line, never its path; with no pattern every line is printed.
#
# Never read: .git, the architecture directory at the root, and build output (a directory named node_modules, build,
# dist, target, .gradle or vendor, at any depth). The release tools (hack and internal/krewtmpl) never ship in
# kubectl-deck, so the Go readers skip them.

# _arch_find <find name tests>: every file below . that the tests select, as ./path, sorted.
_arch_find() {
  find . \( -name node_modules -o -name .git -o -path ./architecture -o -name build -o -name dist -o -name target \
    -o -name .gradle -o -name vendor \) -prune -o -type f \( "$@" \) -print | LC_ALL=C sort
}

# _arch_go_files: the Go sources of the shipped program, one per line: not a test, not a release tool.
_arch_go_files() {
  _arch_find -name '*.go' |
    grep -vE '(_test\.go$)|^\./(hack|internal/krewtmpl)/|/testdata/' || true
}

# arch_read_go_code [pattern]: the lines of every Go source of the shipped program, comment lines dropped, as
# ./path:line:text. Exit 1: the tree holds no such file.
arch_read_go_code() {
  local files
  files="$(_arch_go_files)"
  [ -n "${files}" ] || return 1
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  tr '\n' '\0' <<<"${files}" | xargs -0 -r awk -v pat="${1:-}" '
    /^[[:space:]]*\/\// { next }
    pat == "" || tolower($0) ~ tolower(pat) { printf "%s:%d:%s\n", "./" substr(FILENAME, 3), FNR, $0 }
  ' | sed 's#^\./\./#./#'
  return 0
}

# arch_read_go_functions [pattern]: the same lines, each with the name of the function or method that holds it:
# ./path:line:[name] text, and [] for a line outside every function. A function starts at a line that begins with func
# and ends at the line that is only a closing brace; a one-line function ends on its own line. The pattern is matched
# against the code of the line, not the bracket. Exit 1: the tree holds no such file.
arch_read_go_functions() {
  local files
  files="$(_arch_go_files)"
  [ -n "${files}" ] || return 1
  # shellcheck disable=SC2016 # the awk program is in single quotes on purpose
  tr '\n' '\0' <<<"${files}" | xargs -0 -r awk -v pat="${1:-}" '
    FNR == 1 { fn = "" }
    /^func / {
      fn = $0
      sub(/^func (\([^)]*\) )?/, "", fn)
      sub(/[(\[].*/, "", fn)
      single = ($0 !~ /\{[[:space:]]*$/ && $0 ~ /\}[[:space:]]*$/)
    }
    /^[[:space:]]*\/\// { next }
    pat == "" || tolower($0) ~ tolower(pat) { printf "%s:%d:[%s] %s\n", FILENAME, FNR, fn, $0 }
    /^\}/ { fn = "" }
    single { fn = ""; single = 0 }
  ' | sed 's#^\./\./#./#'
  return 0
}
