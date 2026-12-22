#!/usr/bin/env bash
# The tools the architecture checks call, checked before any check runs. A fitness function that finds its tool
# missing would report a violation of its rule, and a missing tool is not an architecture violation: this fails first,
# with exit 3, naming each tool the runner lacks. A runner is never trusted to have a tool because the last one did.
# Usage: verify/require-tools.sh
set -uo pipefail

missing=()
need() { command -v "$1" >/dev/null 2>&1 || missing+=("$1 ($2)"); }

for t in bash git grep awk sed find sort diff mktemp xargs cmp tr; do need "${t}" "a base tool of the runner image"; done

if [ "${#missing[@]}" -gt 0 ]; then
  echo "TOOLS MISSING: the architecture checks need, and this runner does not have:" >&2
  printf '  %s\n' "${missing[@]}" >&2
  echo "This is not an architecture violation: install the tool and run again." >&2
  exit 3
fi
echo "architecture tools: all present"
