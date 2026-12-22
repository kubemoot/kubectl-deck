#!/usr/bin/env bash
# Rule: terminal-strings-sanitized
# ADL: NEVER [terminal-strings-sanitized] a string deck draws or prints skips the sanitizer: the text UI draws only menu rows, and no source writes to the process streams except through the sanitizing writer
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init terminal-strings-sanitized "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# tui-reads-entries-or-the-cluster: the import path is the entry package or starts with one of the cluster client libraries
# (k8s.io and sigs.k8s.io as module prefixes, internal/cluster as a package of this module)
libs=""
for lib in $(arch_define cluster-client-libraries); do
  case "${lib}" in
    */*) libs="${libs:+${libs}|}[^\"]*/${lib//./\\.}(/[^\"]*)?" ;;
    *) libs="${libs:+${libs}|}${lib//./\\.}/[^\"]*" ;;
  esac
done
grep -E "^[^:]+:[0-9]+:[[:space:]]*([A-Za-z_]+ )?\"(${libs}|[^\"]*/internal/entry(/[^\"]*)?)\"" <<<"${code}" | arch_in "$(arch_path_re tui-package)" |
  report tui-reads-entries-or-the-cluster "a text UI source imports the entry package or a cluster client library"

# prints-to-a-stream-directly: Print, Printf and Println write to the process stream; Fprint, Fprintf and Fprintln write
# to a writer the caller passes and are not matched (fprint-to-a-writer-is-not-a-direct-print)
grep -E '\bos\.(Stdout|Stderr)\b|\bfmt\.Print(f|ln)?\(' <<<"${code}" | arch_out "$(arch_path_re stream-files)" |
  report prints-to-a-stream-directly "writes to a process stream without the sanitizing writer"

# root-leaves-a-stream-unwrapped
root="$(arch_in "$(arch_path_re root-command)" <<<"${code}")"
for call in 'SetOut' 'SetErr'; do
  grep -qE "${call}\(sanitize\.NewWriter\(" <<<"${root}" || arch_fail root-leaves-a-stream-unwrapped "the root command no longer has ${call}(sanitize.NewWriter(...))"
done
arch_done
