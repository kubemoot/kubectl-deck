#!/usr/bin/env bash
# Fails unless the hugo on PATH is the version in .hugo-version. The site is built and
# checked with the one pinned Hugo, so a different one on a developer host fails here, not in the build.
#   site/scripts/check-hugo-version.sh
# Env: HUGO_VERSION_FILE (default .hugo-version) overrides the pin file, for the tests.
# Exit: 0 the pinned version, 1 another version or none.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
version="$(tr -d '[:space:]' <"${HUGO_VERSION_FILE:-$root/.hugo-version}")"
if grep -q "^hugo v${version}[-+ ]" < <(hugo version 2>/dev/null); then
  exit 0
fi
echo "Hugo ${version} is required: run site/scripts/install-hugo.sh site/.tools/bin" >&2
exit 1
