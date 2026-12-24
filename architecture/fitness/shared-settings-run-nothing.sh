#!/usr/bin/env bash
# Rule: shared-settings-run-nothing
# ADL: NEVER [shared-settings-run-nothing] a shared settings file runs or reveals something: its format holds only fields that list an entry, one file applies it to the entries and sets only those fields, and what it gave is never written to the person's settings
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the Go sources of the program), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init shared-settings-run-nothing "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# structs: of the evidence on stdin, the fields of each top-level struct type, as ./path:line<TAB>Type<TAB>text,
# and one line with an empty text for the type itself. A one-line struct is split at its semicolons.
structs() {
  awk '
    function bare(s) { gsub(/"([^"\\]|\\.)*"/, "\"\"", s); gsub(/`[^`]*`/, "``", s); sub(/(^|[ \t])\/\/.*/, "", s); return s }
    function emit(where, s,    n, i, part) {
      gsub(/\t/, " ", s)  # a tab separates the output columns
      n = split(s, part, ";")
      for (i = 1; i <= n; i++) if (part[i] !~ /^[ \t]*$/) print where "\t" type "\t" part[i]
    }
    {
      a = index($0, ":"); rest = substr($0, a + 1); b = index(rest, ":")
      where = substr($0, 1, a) substr(rest, 1, b - 1); text = substr(rest, b + 1); plain = bare(text)
    }
    depth == 0 && plain ~ /^(type[ \t]+|[ \t]+)[A-Za-z_][A-Za-z0-9_]*(\[[^]]*\])?[ \t]+struct[ \t]*\{/ {
      type = plain; sub(/^(type)?[ \t]+/, "", type); sub(/[^A-Za-z0-9_].*/, "", type)
      print where "\t" type "\t"
      sub(/^[^{]*\{/, "", text); sub(/^[^{]*\{/, "", plain); depth = 1
    }
    depth > 0 {
      t = plain; depth += gsub(/\{/, "{", t) - gsub(/\}/, "}", t)
      if (depth <= 0) { sub(/\}[^}]*$/, "", text); depth = 0 }
      emit(where, text)
    }'
}

# imports-the-entries-or-settings
# shellcheck disable=SC2016 # the backtick in the pattern is literal
arch_in "$(arch_path_re shared-package)" <<<"${code}" |
  grep -E '^[^:]+:[0-9]+:[[:space:]]*(import[[:space:]]+)?([A-Za-z0-9_.]+[[:space:]]+)?["`][^"`]*/internal/(entry|config)["`][[:space:]]*(//.*)?$' |
  report imports-the-entries-or-settings "the shared package imports the entries or the settings"

# format-holds-another-field (other-types-are-not-judged: only the format types are looked at)
format="$(arch_in "$(arch_path_re shared-format)" <<<"${code}" | structs)"
while IFS= read -r finding; do
  [ -n "${finding}" ] && arch_fail format-holds-another-field "${finding}"
done < <(awk -F'\t' -v types="$(arch_define shared-format-types)" -v fields="$(arch_define shared-format-fields)" '
  BEGIN { split(types, a, " "); for (i in a) want[a[i]] = 1; split(fields, b, " "); for (i in b) ok[b[i]] = 1 }
  !($2 in want) { next }
  { seen[$2] = 1; s = $3; gsub(/`[^`]*`/, "", s); sub(/(^|[ \t])\/\/.*/, "", s); gsub(/^[ \t]+|[ \t]+$/, "", s) }
  s == "" || s ~ /^[})]/ { next }
  {
    if (s ~ /^\*?([A-Za-z0-9_]+\.)?[A-Za-z0-9_]+(\[.*\])?$/) { sub(/\[.*/, "", s); sub(/^\*/, "", s); sub(/^.*\./, "", s) }
    else if (match(s, /^[A-Za-z_][A-Za-z0-9_]*([ \t]*,[ \t]*[A-Za-z_][A-Za-z0-9_]*)*/)) s = substr(s, 1, RLENGTH)
    else next
    n = split(s, name, /[ \t]*,[ \t]*/)
    for (i = 1; i <= n; i++) if (!(name[i] in ok)) print $1 ": " $2 " declares the field " name[i]
  }
  END { for (t in want) if (!(t in seen)) print "the format type " t " is missing from the format file" }
' <<<"${format}")

# sets-another-field (a-comparison-is-not-an-assignment: only an assignment operator after the field counts)
apply="$(arch_in "$(arch_path_re shared-apply)" <<<"${code}")"
[ -n "${apply}" ] || arch_fail sets-another-field "the apply file is missing, so what it sets cannot be read"
awk -v fields="$(arch_define shared-entry-fields)" '
  BEGIN {
    split(fields, a, " "); for (i in a) ok["d." a[i]] = 1
    chain = "[]A-Za-z0-9_)]*(\\.[A-Za-z_][A-Za-z0-9_]*)+"
    more = "([ \t]*,[ \t]*[*]?[]A-Za-z0-9_.)]+)*"
    op = "[ \t]*(=$|=[^=]|([-+*/%&|^]|&\\^|<<|>>)=|\\+\\+|--)"
    re = chain more op
  }
  {
    s = $0; sub(/^[^:]*:[0-9]+:/, "", s)
    gsub(/"([^"\\]|\\.)*"/, "\"\"", s); gsub(/`[^`]*`/, "``", s); sub(/(^|[ \t])\/\/.*/, "", s)
    sub(/^[ \t]*(var|const)[ \t]+[^=]*/, "", s)
    while (match(s, re)) {
      left = substr(s, RSTART, RLENGTH); s = substr(s, RSTART + RLENGTH)
      sub(/[ \t]*([-+*\/%&|^<>]*=.*|\+\+|--)$/, "", left)
      n = split(left, part, /[ \t]*,[ \t]*/)
      for (i = 1; i <= n; i++) {
        sub(/^[*]/, "", part[i])
        if (index(part[i], ".") && !(part[i] in ok)) { split($0, at, ":"); print at[1] ":" at[2] ": assigns to " part[i] }
      }
    }
  }' <<<"${apply}" | report sets-another-field "only the entry fields of d may be set"

# reads-layers-elsewhere
arch_out "$(arch_path_re shared-package)" <<<"${code}" | arch_out "$(arch_path_re shared-apply)" |
  sed -E 's#[[:space:]]//.*$##' | grep -E '\.File\.(Overrides|Groups)\b' |
  report reads-layers-elsewhere "reads what a shared file gave outside the apply file"

# layers-are-written
layers="$(arch_in "$(arch_path_re settings-file)" <<<"${code}" | structs |
  grep -E $'\tFile\t[[:space:]]*([A-Za-z0-9_]+[[:space:]]*,[[:space:]]*)*Layers\\b' || true)"
if [ -z "${layers}" ]; then
  arch_fail layers-are-written "the settings file type has no Layers field to read"
else
  # shellcheck disable=SC2016 # the backtick in the pattern is literal
  grep -vE '`([^`]* )?json:"-"( [^`]*)?`' <<<"${layers}" |
    report layers-are-written 'the Layers field is not tagged json:"-"'
fi
arch_done
