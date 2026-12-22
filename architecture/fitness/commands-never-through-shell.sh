#!/usr/bin/env bash
# Rule: commands-never-through-shell
# ADL: ASSERT [commands-never-through-shell] programs start only through the program starter as an argument array; no source starts one through a shell, and the only PowerShell calls run a fixed script
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the shipped Go sources, read once), judged by one awk pass that finds imports, string literals and PowerShell command lines.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init commands-never-through-shell "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

# One pass over every code line. Each finding is printed as: case TAB where TAB message.
# The awk program judges, in order of the cases:
#   imports-os-exec: an os/exec import outside the program starter.
#   names-a-shell: a string literal that is a shell name as a whole, or whose first word is one with an option
#     (a word starting with a hyphen) after it; the name of an absolute path is its last element. A label such as
#     "PowerShell (WSL)" and an import path such as internal/cmd name none
#     (a-label-or-an-import-path-names-no-shell). The allowances narrow it: the PowerShell files may name the
#     powershell programs (powershell-runs-a-fixed-script), the completion file may name the completion shells
#     (completion-names-the-shells); cmd.exe is never allowed.
#   builds-a-powershell-command: in a PowerShell file, text joined or formatted after a -Command argument, or a
#     Start-Process line formatted with fmt; concatenating a Start-Process script is fine, as it is encoded as a
#     whole (start-process-line-is-concatenated-then-encoded).
# shellcheck disable=SC2016 # the awk program is in single quotes on purpose
awk_program='
function base(w) { sub(/^.*\//, "", w); return w }
function isshell(w) { return (w in shells) || (w ~ /^\// && (base(w) in shells)) }
function judge(s, where,   w, rest, n) {
  sub(/^[ \t]+/, "", s)
  w = s; sub(/[ \t].*$/, "", w)
  rest = substr(s, length(w) + 1); sub(/^[ \t]+/, "", rest)
  if (w == "" || (rest != "" && rest !~ /^-/) || !isshell(w)) return
  n = (w ~ /^\//) ? base(w) : w
  if (n == "cmd.exe") { emit("names-a-shell", where, "cmd.exe is named, and it is never allowed: " s); return }
  if (inps && (n in psprogs)) return
  if (incomp && (n in compshells)) return
  emit("names-a-shell", where, "a shell is named as a string: " s)
}
function emit(c, where, m) { printf "%s\t%s\t%s\n", c, where, m }
function strings(text, where,   p, q, ch) {
  gsub(/\047(\\.|[^\047\\])\047/, "", text)
  while (match(text, /\/\/|"|`/)) {
    ch = substr(text, RSTART, RLENGTH)
    if (ch == "//") return
    text = substr(text, RSTART)
    if (ch == "\"") q = match(text, /^"(\\.|[^"\\])*"/); else q = match(text, /^`[^`]*`/)
    if (!q) return
    judge(substr(text, 2, RLENGTH - 2), where)
    text = substr(text, RLENGTH + 1)
  }
}
function psline(t, where,   pos) {
  pos = index(t, "-Command")
  if (pos > 0 && substr(t, pos + 8) ~ /\+|fmt\./) emit("builds-a-powershell-command", where, "text is joined or formatted after a Command argument: " t)
  if (t ~ /Start-Process/ && t ~ /fmt\./) emit("builds-a-powershell-command", where, "a Start-Process line is formatted with fmt: " t)
}
BEGIN {
  psre = ENVIRON["psre"]; compre = ENVIRON["compre"]; starterre = ENVIRON["starterre"]
  split(shelllist, a, " "); for (i in a) shells[a[i]] = 1
  split(psprogram, a, " "); for (i in a) psprogs[a[i]] = 1
  split(complist, a, " "); for (i in a) compshells[a[i]] = 1
}
{
  match($0, /^[^:]*:[0-9]+:/)
  where = substr($0, 1, RLENGTH - 1)
  t = substr($0, RLENGTH + 1)
  path = substr($0, 1, index($0, ":") - 1)
  inps = (path ~ psre); incomp = (path ~ compre); instarter = (path ~ starterre)
  if (!instarter && t ~ /^[ \t]*(import[ \t]+)?([A-Za-z_.]+[ \t]+)?"os\/exec"[ \t]*$/) emit("imports-os-exec", where, "imports os/exec outside the program starter")
  if (t ~ /^[ \t]*import[ \t]*\(?[ \t]*$/) next
  strings(t, where)
  if (inps) psline(t, where)
}'
findings="$(psre="$(arch_path_re powershell-files)" compre="$(arch_path_re completion-file)" starterre="$(arch_path_re program-starter)" awk -v shelllist="$(arch_define shell-programs)" \
  -v psprogram="$(arch_define powershell-programs)" -v complist="$(arch_define completion-shells)" \
  "${awk_program}" <<<"${code}")"

# imports-os-exec, names-a-shell, builds-a-powershell-command
while IFS=$'\t' read -r case where message; do
  [ -z "${case}" ] || arch_fail "${case}" "${where}: ${message}"
done <<<"${findings}"
# a-label-or-an-import-path-names-no-shell, powershell-runs-a-fixed-script,
# start-process-line-is-concatenated-then-encoded, completion-names-the-shells: allowances, honored above, never failed
arch_done
