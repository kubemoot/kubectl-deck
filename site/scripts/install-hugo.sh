#!/usr/bin/env bash
# Installs the Hugo version in .hugo-version (the extended build, which Docsy's Sass needs) into BIN_DIR.
# The release's checksum file names the sha256 of the archive; the archive is installed through
# install_verified, so nothing reaches BIN_DIR unless it matches. A Hugo already at that version is
# left alone, without a download. linux x86_64.
#   site/scripts/install-hugo.sh BIN_DIR
# Env: HUGO_VERSION_FILE (default .hugo-version) and HUGO_BASE_URL (the release download directory) override the defaults, for the tests.
# Exit: 0 installed or already installed, 1 the download failed or did not match, 2 usage or a bad version file.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
# shellcheck source=install-lib.sh
. "$root/scripts/install-lib.sh"
bin="${1:?usage: install-hugo.sh BIN_DIR}"
version="$(tr -d '[:space:]' <"${HUGO_VERSION_FILE:-$root/.hugo-version}")"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "install-hugo: .hugo-version holds no X.Y.Z version: ${version}" >&2; exit 2; }

if grep -q "^hugo v${version}[-+ ]" < <("$bin/hugo" version 2>/dev/null); then
  echo "install-hugo: hugo ${version} already installed"
  exit 0
fi
base="${HUGO_BASE_URL:-https://github.com/gohugoio/hugo/releases/download/v${version}}"
archive="hugo_extended_${version}_linux-amd64.tar.gz"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
curl -fsSL -o "$work/checksums.txt" "${base}/hugo_${version}_checksums.txt" || { echo "install-hugo: the checksum file download failed" >&2; exit 1; }
sha="$(awk -v a="$archive" '$2 == a { print $1 }' "$work/checksums.txt")"
[[ "$sha" =~ ^[0-9a-f]{64}$ ]] || { echo "install-hugo: no sha256 for ${archive} in the checksum file" >&2; exit 1; }
install_verified "${base}/${archive}" "$sha" hugo "$bin/hugo" || exit 1
echo "install-hugo: installed hugo ${version} in ${bin}"
