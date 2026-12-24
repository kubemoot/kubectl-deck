#!/usr/bin/env bash
# Rule: shared-settings-run-nothing
# ADL: NEVER [shared-settings-run-nothing] a shared settings file runs or reveals something: its format holds only fields that list an entry, one file applies it to the entries and sets only those fields, and what it gave is never written to the person's settings
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init shared-settings-run-nothing "${1:-}"
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}
words_re() { # the words of a DEFINE as one alternation
  local w out=""
  for w in $(arch_define "$1"); do out="${out:+${out}|}${w}"; done
  printf '%s' "${out}"
}

# no-shared-package
code="$(arch_read_go_code)" || code=""
shared_code="$(arch_in "$(arch_path_re shared-package)" <<<"${code}")"
if [ -z "${shared_code}" ]; then
  arch_fail no-shared-package "the shared package has no Go source"
  arch_done
fi

# Go source text without string contents and comments, so neither is judged as code.
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
clean_awk='
function clean(s,    out, tok) {
  if (incmt) { if (!match(s, /\*\//)) return ""; s = substr(s, RSTART + 2); incmt = 0 }
  out = ""
  while (match(s, /"([^"\\]|\\.)*"|\047([^\047\\]|\\.)*\047|`[^`]*`|\/\/.*|\/\*([^*]|\*+[^*\/])*\*+\/|\/\*.*/)) {
    tok = substr(s, RSTART, RLENGTH)
    out = out substr(s, 1, RSTART - 1) (substr(tok, 1, 1) == "/" ? " " : "\"\"")
    if (substr(tok, 1, 2) == "/*" && tok !~ /\*\/$/) incmt = 1
    s = substr(s, RSTART + RLENGTH)
  }
  return out s
}
function split_line(line) {
  match(line, /^[^:]*:[0-9]+:/)
  where = substr(line, 1, RLENGTH - 1)
  return substr(line, RLENGTH + 1)
}'

# struct_fields <type alternation>: from Go lines on stdin, "type NAME" for each named struct declared at the top
# level, and "field NAME FIELD where line" for each field it declares (embedded ones by their type name).
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
struct_awk='
function emit(name) { printf "field %s %s %s %s\n", cur, name, where, raw }
function fields(seg) {
  if (seg !~ /[ \t]/) {
    sub(/\[.*$/, "", seg); sub(/^.*[.*]/, "", seg)
    if (seg != "") emit(seg)
    return
  }
  while (match(seg, /^[^ \t,]+/)) {
    emit(substr(seg, 1, RLENGTH))
    seg = substr(seg, RLENGTH + 1)
    if (!sub(/^[ \t]*,[ \t]*/, "", seg)) return
  }
}
function opening(seg,    name) {
  sub(/^type[ \t]+/, "", seg)
  if (seg !~ /^[A-Za-z_][A-Za-z0-9_]*(\[.*\])?[ \t]+struct[ \t]*\{$/) return
  name = seg
  sub(/[^A-Za-z0-9_].*$/, "", name)
  if (name !~ ("^(" types ")$")) return
  cur = name; base = depth
  print "type " name
}
function segment(seg) {
  gsub(/^[ \t]+|[ \t]+$/, "", seg)
  if (seg == "") return
  if (seg == "}") { depth--; if (depth == base) cur = ""; return }
  if (cur != "") fields(seg)
  else if (depth == 0) opening(seg)
  if (seg ~ /\{$/) depth++
}
{
  raw = split_line($0)
  text = clean(raw)
  gsub(/interface[ \t]*\{[ \t]*\}/, "any", text)
  gsub(/\{/, "{;", text)
  gsub(/\}/, ";};", text)
  n = split(text, part, ";")
  for (i = 1; i <= n; i++) segment(part[i])
}'
struct_fields() { awk -v types="$1" "BEGIN { base = 0 } ${clean_awk} ${struct_awk}"; }

# imports-the-entries-or-settings
grep -E '^[^:]+:[0-9]+:[[:space:]]*(import[[:space:]]+)?\(?[[:space:]]*([A-Za-z0-9_.]+[[:space:]]+)?"[^"]*/internal/(entry|config)"' <<<"${shared_code}" |
  report imports-the-entries-or-settings "the shared package imports the entry or config package"

# format-holds-another-field (other-types-are-not-judged: only the format types are walked)
format="$(arch_in "$(arch_path_re shared-format)" <<<"${code}" | struct_fields "$(words_re shared-format-types)")"
for type in $(arch_define shared-format-types); do
  [ "$(grep -cx "type ${type}" <<<"${format}")" -gt 0 ] ||
    arch_fail format-holds-another-field "the struct type ${type} is missing from $(arch_define shared-format)"
done
awk -v ok="^($(words_re shared-format-fields))\$" '$1 == "field" && $3 !~ ok { print $4 ": " $2 "." $3 }' <<<"${format}" |
  report format-holds-another-field "a format type holds a field that does not list an entry"

# sets-another-field (a-comparison-is-not-an-assignment: comparisons are blanked before assignments are looked for)
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
assign_awk='
function normal(s) {
  gsub(/<<=|>>=|&\^=|\+\+|--/, "=", s)
  gsub(/==|!=|<=|>=|:=/, "~", s)
  gsub(/[-+*\/%&|^]=/, "=", s)
  while (gsub(/\[[^][]*\]/, "", s)) { }
  return s
}
function target(item) {
  sub(/[ \t]+$/, "", item)
  if (!match(item, /[A-Za-z0-9_.()]*\.[A-Za-z_][A-Za-z0-9_]*\)?$/)) return
  item = substr(item, RSTART)
  if (item !~ ok) print where ": " item
}
function statement(s,    lhs, item, n, i) {
  if (s !~ /=/ || s ~ /^[ \t]*(var|const|type)[ \t]/) return
  lhs = substr(s, 1, index(s, "=") - 1)
  n = split(lhs, item, ",")
  for (i = 1; i <= n; i++) target(item[i])
}
{
  n = split(normal(clean(split_line($0))), part, /[;{}:]/)
  for (i = 1; i <= n; i++) statement(part[i])
}'
apply="$(arch_in "$(arch_path_re shared-apply)" <<<"${code}")"
[ -n "${apply}" ] || arch_fail sets-another-field "the apply file $(arch_define shared-apply) is missing"
awk -v ok="^d\\\\.($(words_re shared-entry-fields))\$" "${clean_awk} ${assign_awk}" <<<"${apply}" |
  report sets-another-field "assigns to a field other than an entry field of d"

# reads-layers-elsewhere
arch_out "$(arch_path_re shared-package)" <<<"${code}" | arch_out "$(arch_path_re shared-apply)" |
  awk "${clean_awk}"' { if (clean(split_line($0)) ~ /\.File\.(Overrides|Groups)([^A-Za-z0-9_]|$)/) print where }' |
  report reads-layers-elsewhere "reads the overrides or groups of a shared file"

# layers-are-written
layers="$(arch_in "$(arch_path_re settings-file)" <<<"${code}" | struct_fields File | awk '$1 == "field" && $3 == "Layers"')"
[ -n "${layers}" ] ||
  arch_fail layers-are-written "no Layers field of the settings file type found in $(arch_define settings-file)"
grep -v 'json:"-"' <<<"${layers}" | awk 'NF { print $4 }' |
  report layers-are-written 'the Layers field is not tagged json:"-"'
arch_done
