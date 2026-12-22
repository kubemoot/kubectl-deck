#!/usr/bin/env bash
# Tests site/scripts/install-hugo.sh and scripts/check-hugo-version.sh with a fixture release (file:// URLs): a
# matching archive installs, a wrong checksum or a missing checksum entry installs nothing, a failed download
# fails, a Hugo already at the version is not downloaded again, a malformed pin file is an error, and the
# version check passes for the pinned Hugo and fails with the install hint for another or none.
#   site/scripts/install-hugo.test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=test-lib.sh
. "$here/test-lib.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

v=9.8.7
mkdir -p "$work/rel"
printf '#!/bin/sh\necho "hugo v%s-abc+extended linux/amd64"\n' "$v" >"$work/hugo"
chmod +x "$work/hugo"
tar -czf "$work/rel/hugo_extended_${v}_linux-amd64.tar.gz" -C "$work" hugo
sha="$(sha256sum "$work/rel/hugo_extended_${v}_linux-amd64.tar.gz" | cut -d' ' -f1)"
echo "$sha  hugo_extended_${v}_linux-amd64.tar.gz" >"$work/rel/hugo_${v}_checksums.txt"
mkdir -p "$work/bad"
echo "$(printf '0%.0s' {1..64})  hugo_extended_${v}_linux-amd64.tar.gz" >"$work/bad/hugo_${v}_checksums.txt"
cp "$work/rel/hugo_extended_${v}_linux-amd64.tar.gz" "$work/bad/"
mkdir -p "$work/noentry"
echo "$sha  hugo_${v}_linux-amd64.tar.gz" >"$work/noentry/hugo_${v}_checksums.txt"
echo "$v" >"$work/pin"
echo "not-a-version" >"$work/badpin"

inst() { env HUGO_VERSION_FILE="$work/pin" HUGO_BASE_URL="file://$work/$1" "$here/install-hugo.sh" "$work/$2"; }

expect_status "a matching archive installs" 0 inst rel b1
expect_status "the installed hugo is executable" 0 test -x "$work/b1/hugo"
expect_status "a wrong checksum fails" 1 inst bad b2
expect_status "a wrong checksum installs nothing" 1 test -e "$work/b2/hugo"
expect_status "a checksum file without the archive fails" 1 inst noentry b3
expect_status "a failed download fails" 1 inst absent b4
expect_status "a hugo already at the version is not downloaded again" 0 inst absent b1
expect_status "a malformed pin file is an error" 2 env HUGO_VERSION_FILE="$work/badpin" "$here/install-hugo.sh" "$work/b5"
expect_status "no BIN_DIR is an error" 1 "$here/install-hugo.sh"

vcheck() { env PATH="$1:/usr/bin:/bin" HUGO_VERSION_FILE="$work/pin" "$here/check-hugo-version.sh"; }
expect_status "the pinned hugo passes the version check" 0 vcheck "$work/b1"
echo "9.9.9" >"$work/other"
expect_status "another version fails the version check" 1 env PATH="$work/b1:/usr/bin:/bin" HUGO_VERSION_FILE="$work/other" "$here/check-hugo-version.sh"
expect_status "no hugo fails the version check" 1 vcheck "$work/empty"
msg="$(env PATH="$work/b1:/usr/bin:/bin" HUGO_VERSION_FILE="$work/other" "$here/check-hugo-version.sh" 2>&1 || true)"
expect_status "the failure names the installer" 0 grep -q "Hugo 9.9.9 is required: run site/scripts/install-hugo.sh" <<<"$msg"

finish
