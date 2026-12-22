#!/usr/bin/env bash
# Opens, or updates, the one issue that lists the catalog rows that drifted. The report is the markdown file the drift
# check wrote. With --no-drift in place of the report, the open issue, if there is one, gets a comment saying every row
# matches again and is closed; with none open nothing is written.
set -euo pipefail

report="${1:?usage: catalog-drift-issue.sh <report.md> | --no-drift}"
title="Catalog drift: rows that no longer match their chart"
label="catalog-drift"

existing="$(gh issue list --state open --label "$label" --search "in:title \"$title\"" --json number --jq '.[0].number // empty')"
if [ "$report" = "--no-drift" ]; then
  if [ -n "$existing" ]; then
    gh issue comment "$existing" --body "The weekly check found every catalog row matching its chart again. Closing this issue; it opens again if a row drifts."
    gh issue close "$existing" --reason completed
    echo "closed issue #$existing"
  else
    echo "no drift and no open issue"
  fi
  exit 0
fi

body="$(cat <<TEXT
The weekly check rendered each catalog row's chart or manifest at its latest version.

$(cat "$report")

Run \`make catalog-drift\` to see this locally. A row is fixed in internal/discovery/catalog.go, and its source is recorded in internal/discovery/sources.go.
TEXT
)"
gh label create "$label" --color D93F0B --description "A catalog row no longer matches its chart" 2>/dev/null || true

if [ -n "$existing" ]; then
  gh issue edit "$existing" --body "$body"
  echo "updated issue #$existing"
else
  gh issue create --title "$title" --label "$label" --body "$body"
fi
