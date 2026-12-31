#!/usr/bin/env bash
# Refuses a commit unless SonarQube's analysis of it is clean: the quality gate passed, no open
# issue and no security hotspot left to review.
#
# The quality gate judges new code only, and deck keeps the whole project clean, so this checks
# the open issues and hotspots of the whole project too. The Staging workflow runs it after the
# scan (which waits for the gate), so the "staging" status Publish Release requires holds only
# for a commit SonarQube found clean.
#
# Usage: sonar-clean.sh PROJECT_KEY
# Environment: SONAR_HOST_URL, SONAR_TOKEN.
# Exit status: 0 clean, 1 not clean, 2 SonarQube could not be read (fail closed), 64 usage.
# Tested by test-sonar-clean.sh.
set -euo pipefail

project="${1:-}"
[[ "$project" =~ ^[A-Za-z0-9_.:-]+$ ]] || { echo "usage: sonar-clean.sh PROJECT_KEY" >&2; exit 64; }
[ -n "${SONAR_HOST_URL:-}" ] && [ -n "${SONAR_TOKEN:-}" ] || { echo "sonar-clean: SONAR_HOST_URL and SONAR_TOKEN must be set" >&2; exit 64; }

# read PATH: one GET against the SonarQube web API; the token goes in a header, never in argv.
read_api() {
  curl -fsS --retry 3 --retry-all-errors -H @- "${SONAR_HOST_URL%/}/api/$1" <<<"Authorization: Bearer ${SONAR_TOKEN}"
}

number() { jq -er "$1 | numbers" <<<"$2" 2>/dev/null; }

unreadable() { echo "::error::SonarQube could not be read ($1); refusing" >&2; exit 2; }

gate_json="$(read_api "qualitygates/project_status?projectKey=${project}")" || unreadable "quality gate"
issues_json="$(read_api "issues/search?componentKeys=${project}&resolved=false&ps=1")" || unreadable "issues"
# The security_hotspots measure counts the hotspots still to review. It is read as a measure because the analysis token
# CI holds may not call hotspots/search.
hotspots_json="$(read_api "measures/component?component=${project}&metricKeys=security_hotspots")" || unreadable "hotspots"

gate="$(jq -er '.projectStatus.status | strings' <<<"$gate_json" 2>/dev/null)" || unreadable "quality gate answer"
issues="$(number '.total // .paging.total' "$issues_json")" || unreadable "issues answer"
hotspots="$(jq -er '[.component.measures[]? | select(.metric == "security_hotspots") | .value | tonumber] | first | numbers' <<<"$hotspots_json" 2>/dev/null)" || unreadable "hotspots answer"

echo "SonarQube ${project}: gate ${gate}, ${issues} open issues, ${hotspots} hotspots to review"
if [ "$gate" != OK ] || [ "$issues" != 0 ] || [ "$hotspots" != 0 ]; then
  echo "::error::SonarQube is not clean for ${project}: fix every finding before the release (${SONAR_HOST_URL%/}/dashboard?id=${project})"
  exit 1
fi
