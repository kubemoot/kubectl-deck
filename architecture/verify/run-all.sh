#!/usr/bin/env bash
# The architecture checks, in order: lint the ADL, trace rules to functions and trees, run the functions on the
# repository, prove each function fails each case of its rule for the right reason and passes what is allowed. One
# failing step fails the run, after every step has run so one report shows everything.
# Usage: verify/run-all.sh
set -uo pipefail
dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
status=0
step() { echo "== $*"; }

# A missing tool must never read as a violation of a rule: stop first, naming it.
step "tools"
bash "${dir}/verify/require-tools.sh" || exit 3

step "ADL lint";             bash "${dir}/verify/lint-adl.sh" || status=1
step "traceability";         bash "${dir}/verify/traceability.sh" || status=1
step "fitness functions on this tree"
for fn in "${dir}"/fitness/*.sh; do bash "${fn}" || status=1; done
step "violation fixtures and healthy trees"; bash "${dir}/verify/run-fixtures.sh" || status=1
[ "${status}" -eq 0 ] && echo "architecture: all checks passed" || echo "architecture: FAILED" >&2
exit "${status}"
