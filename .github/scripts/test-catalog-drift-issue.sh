#!/usr/bin/env bash
# Tests catalog-drift-issue.sh with a fake gh: with no open issue it creates one holding the report, with one open it
# edits that issue and creates nothing; with --no-drift it comments on and closes the open issue, or does nothing.
# Run: .github/scripts/test-catalog-drift-issue.sh
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/catalog-drift-issue.sh"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
failures=0
check() { if [ "$2" = "$3" ]; then echo "ok - $1"; else echo "not ok - $1: want [$2] got [$3]" >&2; failures=$((failures + 1)); fi; }

mkdir -p "${work}/bin"
cat >"${work}/bin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"${GH_LOG}"
if [ "$1 $2" = "issue list" ]; then printf '%s' "${GH_EXISTING:-}"; fi
FAKE
chmod +x "${work}/bin/gh"
printf -- '- **Grafana** (grafana): no Service matches. Old: labels {a=b}. New: x {c=d}\n' >"${work}/report.md"

export GH_LOG="${work}/log"
: >"${GH_LOG}"
PATH="${work}/bin:${PATH}" GH_EXISTING="" bash "${script}" "${work}/report.md" >/dev/null
check "no open issue: one is created" "1" "$(grep -c '^issue create' "${GH_LOG}")"
check "no open issue: none is edited" "0" "$(grep -c '^issue edit' "${GH_LOG}")"

: >"${GH_LOG}"
PATH="${work}/bin:${PATH}" GH_EXISTING="42" bash "${script}" "${work}/report.md" >/dev/null
check "an open issue is edited" "1" "$(grep -c '^issue edit 42' "${GH_LOG}")"
check "an open issue: none is created" "0" "$(grep -c '^issue create' "${GH_LOG}")"

: >"${GH_LOG}"
PATH="${work}/bin:${PATH}" GH_EXISTING="42" bash "${script}" --no-drift >/dev/null
check "no drift: the open issue gets a comment" "1" "$(grep -c '^issue comment 42' "${GH_LOG}")"
check "no drift: the open issue is closed" "1" "$(grep -c '^issue close 42' "${GH_LOG}")"
check "no drift: nothing is created or edited" "0" "$(grep -c '^issue create\|^issue edit' "${GH_LOG}")"

: >"${GH_LOG}"
PATH="${work}/bin:${PATH}" GH_EXISTING="" bash "${script}" --no-drift >/dev/null
check "no drift and no open issue: nothing is written" "0" "$(grep -c '^issue \(comment\|close\|create\|edit\)' "${GH_LOG}")"

[ "${failures}" -eq 0 ]
