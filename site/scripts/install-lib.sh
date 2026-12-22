#!/usr/bin/env bash
# Sourced by the tool installer (install-hugo.sh): the one
# verified download. Nothing reaches the destination unless the download matches its sha256.

# install_verified URL SHA256 MEMBER DEST
# Downloads URL, fails unless the file matches SHA256, then installs it as the executable
# DEST. MEMBER names the file to take out of a .tar.gz archive; an empty MEMBER means the
# download is the binary itself. A failed download or a checksum mismatch returns 1 and
# leaves DEST untouched.
install_verified() {
  local url="$1" sha="$2" member="$3" dest="$4" work file
  work="$(mktemp -d)"
  file="$work/download"
  if ! curl -fsSL -o "$file" "$url"; then
    echo "install: download failed: $url" >&2
    rm -rf "$work"
    return 1
  fi
  if ! echo "$sha  $file" | sha256sum --check --status; then
    echo "install: checksum mismatch for $url" >&2
    rm -rf "$work"
    return 1
  fi
  if [[ -n "$member" ]]; then
    tar -xzf "$file" -C "$work" "$member" || { rm -rf "$work"; return 1; }
    file="$work/$member"
  fi
  mkdir -p "$(dirname "$dest")"
  install -m 0755 "$file" "$dest"
  rm -rf "$work"
}
