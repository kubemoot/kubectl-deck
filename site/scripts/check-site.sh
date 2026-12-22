#!/usr/bin/env bash
# Checks the built docs site (site/public) against the sources in docs/ and against the URLs other
# places link to. Run after `hugo`; `make site` does both.
#   site/scripts/check-site.sh PUBLIC_DIR
# Env: DOCS_DIR (default: docs/ of this repository), SITE_BASE_PATH (the path part of baseURL, default
# /kubectl-deck/), ALLOWED_ORG_HREFS (space separated kubemoot.org URLs a page may link to, default none).
# Checks:
#   1. every docs/*.md page (but index.md) is built at docs/<name>/index.html
#   2. every URL in KEEP_WORKING_URLS exists, and the files served as they are are byte-identical to docs/
#   3. the home page holds the README tagline
#   4. every internal href and src resolves to a file in PUBLIC_DIR
#   5. no link to kubemoot.org (deck is not part of Kubemoot) except the allowed ones
#   6. no script is loaded from another origin
# Exit: 0 all checks pass, 1 at least one check failed, 2 usage error.
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
public="${1:?usage: check-site.sh PUBLIC_DIR}"
docs="${DOCS_DIR:-$here/../../docs}"
base="${SITE_BASE_PATH:-/kubectl-deck/}"
allowed_org="${ALLOWED_ORG_HREFS:-}"
readonly TAGLINE="Every dashboard on your cluster, one keystroke away."
readonly HOME_FILE="index.html"
readonly SAME_ORIGIN="https://kubemoot.github.io/"
readonly ORG_HOST_RE='https?://(www\.)?kubemoot\.org[^" <>]*'
# The URLs that work on the site the Jekyll build served, which the krew manifest, the README and the
# OpenSSF entry link to. Each must keep working. The page aliases (/<page>.html) are added from docs/*.md,
# and the three files served as they are must match docs/ byte for byte.
readonly KEEP_WORKING_URLS=("/" "/settings.schema.json" "/assets/deck-demo.gif" "/assets/deck-icon-color.svg")
readonly KEEP_IDENTICAL=("settings.schema.json" "assets/deck-demo.gif" "assets/deck-icon-color.svg")
bad=0

fail() {
  echo "check-site: $*" >&2
  bad=$((bad + 1))
}

[[ -d "$public" ]] || { echo "check-site: no such directory: $public" >&2; exit 2; }
[[ -d "$docs" ]] || { echo "check-site: no such docs directory: $docs" >&2; exit 2; }

# page_names: the name of each docs page that has a page of its own, one per line.
page_names() {
  local f
  for f in "$docs"/*.md; do
    [[ "$(basename "$f")" == "index.md" ]] || basename "$f" .md
  done
}

check_pages() {
  local name
  while read -r name; do
    [[ -f "$public/docs/$name/index.html" ]] || fail "docs/$name.md has no page at docs/$name/index.html"
  done < <(page_names)
}

# url_to_file URL: the file in PUBLIC_DIR that serves a site URL (a path under the base path or the root).
url_to_file() {
  local rel="${1#/}"
  [[ -z "$rel" || "$rel" == */ ]] && rel="${rel}${HOME_FILE}"
  echo "$public/$rel"
}

check_keep_working() {
  local url name
  while read -r name; do
    [[ -f "$public/$name.html" ]] || fail "the old URL /$name.html no longer resolves"
  done < <(page_names)
  for url in "${KEEP_WORKING_URLS[@]}"; do
    [[ -f "$(url_to_file "$url")" ]] || fail "the URL $url no longer resolves"
  done
  for url in "${KEEP_IDENTICAL[@]}"; do
    [[ -f "$docs/$url" ]] || { fail "docs/$url is missing"; continue; }
    cmp -s "$docs/$url" "$public/$url" || fail "$url differs from docs/$url"
  done
}

check_tagline() {
  grep -qF "$TAGLINE" "$public/$HOME_FILE" 2>/dev/null || fail "the home page lacks the tagline: $TAGLINE"
}

# link_targets FILE: every href and src value in FILE, one per line, quotes removed (minified HTML has none).
link_targets() {
  grep -oE '(href|src)=("[^"]*"|[^ >]+)' "$1" | sed -E 's/^(href|src)=//; s/^"//; s/"$//' || true
}

# is_external TARGET: succeeds for a link that leaves the site or needs no file.
is_external() {
  [[ "$1" =~ ^([a-zA-Z][a-zA-Z0-9+.-]*:|//|#|$) ]]
}

# resolve_target FILE TARGET: prints the path in PUBLIC_DIR that TARGET (found in FILE) points at; returns 1
# for an absolute path outside the base path, which the published site does not serve.
resolve_target() {
  local file="$1" target="${2%%[#?]*}" path
  if [[ "$target" == /* ]]; then
    [[ "$target" == "$base"* ]] || return 1
    path="$public/${target#"$base"}"
  else
    path="$(realpath -m "$(dirname "$file")/$target")"
  fi
  [[ -d "$path" ]] && path="$path/$HOME_FILE"
  echo "$path"
}

check_one_target() {
  local file="$1" target="$2" path
  is_external "$target" && return 0
  path="$(resolve_target "$file" "$target")" || { fail "${file#"$public"/}: $target is outside the base path $base"; return 0; }
  [[ -f "$path" ]] || fail "${file#"$public"/}: $target resolves to no file"
}

check_internal_links() {
  local file target
  while read -r file; do
    while read -r target; do
      [[ -n "$target" ]] && check_one_target "$file" "$target"
    done < <(link_targets "$file" | sort -u)
  done < <(find "$public" -name '*.html')
}

check_no_kubemoot_org() {
  local file url
  while read -r file; do
    while read -r url; do
      [[ -z "$url" || " $allowed_org " == *" $url "* ]] || fail "${file#"$public"/}: links to $url (deck is not part of Kubemoot)"
    done < <(grep -oE "$ORG_HOST_RE" "$file" | sort -u || true)
  done < <(find "$public" -name '*.html')
}

check_scripts_same_origin() {
  local file src
  while read -r file; do
    while read -r src; do
      [[ "$src" == "$SAME_ORIGIN"* ]] || fail "${file#"$public"/}: loads a script from another origin: $src"
    done < <(grep -oE '<script[^>]*>' "$file" | grep -oE ' src=("[^"]*"|[^ >]+)' | sed -E 's/^ src=//; s/^"//; s/"$//' | grep -E '^(https?:)?//' || true)
  done < <(find "$public" -name '*.html')
}

check_pages
check_keep_working
check_tagline
check_internal_links
check_no_kubemoot_org
check_scripts_same_origin

if ((bad > 0)); then
  echo "check-site: $bad problem(s)" >&2
  exit 1
fi
echo "check-site: ok"
