#!/usr/bin/env bash
# Rule: catalog-rows-carry-no-credential
# ADL: NEVER [catalog-rows-carry-no-credential] a catalog row holds a credential reference, or names no source for the drift check: a row has a login hint at most, and a source is a chart (repository, chart and version), a manifest address, or a note where code makes the Service
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code and arch_read_go_functions (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init catalog-rows-carry-no-credential "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
catalog="$(arch_in "$(arch_path_re catalog-file)" <<<"${code}" | sed -E 's/^[^:]+:[0-9]+://')"
sources="$(arch_in "$(arch_path_re sources-file)" <<<"${code}" | sed -E 's/^[^:]+:[0-9]+://')"
words="$(arch_define credential-words | tr ' ' '|')"

# row-sets-a-credential-field: the field names of every row literal, string literals blanked
awk -v w="${words}" '
  /^\t\{name: "/ { match($0, /"[^"]*"/); name = substr($0, RSTART + 1, RLENGTH - 2); row = 1 }
  /^\}/ { row = 0 }
  row { t = $0; gsub(/"[^"]*"/, "\"\"", t); gsub(/`[^`]*`/, "``", t)
        while (match(t, /[A-Za-z0-9_]+:/)) { key = substr(t, RSTART, RLENGTH - 1); if (tolower(key) ~ w) print name "\t" key; t = substr(t, RSTART + RLENGTH) } }
' <<<"${catalog}" | while IFS=$'\t' read -r name key; do arch_fail row-sets-a-credential-field "catalog row ${name} sets the field ${key}"; done

# credential-without-a-yes: in the discovery code, an entry's Credential is assigned only from the annotation credential reader
reader="$(arch_define annotation-credential-reader)"
funcs="$(arch_read_go_functions)" || { arch_fail credential-without-a-yes "no Go source found, so nothing can be checked"; funcs=""; }
arch_in "$(arch_path_re discovery-code)" <<<"${funcs}" | awk -v r="${reader}" '
  { line = $0; sub(/^[^:]+:[0-9]+:/, "", line); where = $0; sub(/^\.\//, "", where); sub(/:\[[^]]*\].*$/, "", where)
    t = line; sub(/^\[[^]]*\] */, "", t); gsub(/"[^"]*"/, "\"\"", t)
    assigns = (t ~ /(^|[^A-Za-z0-9_])[A-Za-z0-9_]*\.Credential(, *[A-Za-z0-9_.]+)* *=[^=]/) || (t ~ /(^|[^A-Za-z0-9_.])Credential: /)
    if (assigns && index(t, r "(") == 0) print where ": " t }
' | while IFS= read -r hit; do arch_fail credential-without-a-yes "a discovery function assigns a Credential from something other than the annotation reader: ${hit}"; done

# row-type-has-a-credential-field
awk -v w="${words}" '
  /^type app struct \{/ { inside = 1; next }
  inside && /^\}/ { inside = 0 }
  inside && match($0, /^\t[A-Za-z0-9_]+/) { f = substr($0, RSTART + 1, RLENGTH - 1); if (tolower(f) ~ w) print f }
' <<<"${catalog}" | while IFS= read -r field; do arch_fail row-type-has-a-credential-field "the row type has the field ${field}"; done

# row-without-a-source: a row has an entry in the source table that holds a note, a manifest, or complete charts
rows="$(sed -nE 's/^\t\{name: "([^"]+)".*/\1/p' <<<"${catalog}")"
sourced="$(awk '
  /^\t"[^"]+": \{/ { match($0, /"[^"]*"/); name = substr($0, RSTART + 1, RLENGTH - 2); ok = 0; bad = 0; open = 1; next }
  open && /^\t\},/ { if (ok && !bad) print name; open = 0 }
  open && /Note: "[^"]+"/ { ok = 1 }
  open && /Manifests: \[\]string\{[^}]/ { ok = 1 }
  open && /Repo:/ { if ($0 ~ /Repo: [^,]+, Chart: [^,]+, Version: [^,}]+/) ok = 1; else bad = 1 }
' <<<"${sources}")"
while IFS= read -r name; do
  [ -n "${name}" ] || continue
  grep -qxF "${name}" <<<"${sourced}" || arch_fail row-without-a-source "catalog row ${name} names no complete source"
done <<<"${rows}"
arch_done
