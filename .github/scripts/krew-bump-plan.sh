#!/usr/bin/env bash
# Decides whether Publish Release opens the krew-index version-bump pull request (the krew-release-bot job).
#
# The bot runs only when all of these hold: the run is not a dry run, the krew_bump input is true, and the release is a
# final one (vX.Y.Z; krew takes no prerelease). The bot only bumps a plugin krew already lists;
# deck's first krew-index pull request was opened by hand. krew_bump is true by default.
#
# Usage: krew-bump-plan.sh DRY_RUN KREW_BUMP FINAL_TAG
# Output, two lines: run=true|false and reason=<one sentence>. Exit 64 on a usage error.
# Tested by test-krew-bump-plan.sh.
set -euo pipefail

dry_run="${1:-}"
krew_bump="${2:-}"
tag="${3:-}"
case "${dry_run}" in true | false) ;; *) echo "usage: krew-bump-plan.sh true|false true|false FINAL_TAG" >&2; exit 64 ;; esac
case "${krew_bump}" in true | false) ;; *) echo "usage: krew-bump-plan.sh true|false true|false FINAL_TAG" >&2; exit 64 ;; esac

run=false
if [ "${dry_run}" = true ]; then
  reason="a dry run never opens a krew-index pull request"
elif [ "${krew_bump}" != true ]; then
  reason="krew_bump is false, so this release does not bump krew-index"
elif ! [[ "${tag}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  reason="the release tag \"${tag}\" is not a final vX.Y.Z (krew takes no prerelease)"
else
  run=true
  reason="krew_bump is true and ${tag} is a final release"
fi
echo "run=${run}"
echo "reason=${reason}"
