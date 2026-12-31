#!/usr/bin/env bash
# Checks the built docs site (site/public) against the sources in docs/ and against the URLs other
# places link to. Run after `hugo`; `make site` does both.
#   site/scripts/check-site.sh PUBLIC_DIR
# Env: DOCS_DIR (default: docs/ of this repository), SITE_BASE_PATH (the path part of baseURL, default
# /kubectl-deck/), ALLOWED_ORG_HREFS (space separated kubemoot.org URLs a page may link to, default none).
# Checks:
#   1. every docs/*.md page (but index.md) is built at docs/<name>/index.html
#   2. every URL in KEEP_WORKING_URLS exists, and the files served as they are are byte-identical to docs/
#   3. the home page holds the README tagline and the Docsy cover block, and the documentation overview (docs/index.html) exists
#   4. every internal href and src resolves to a file in PUBLIC_DIR
#   5. no link to kubemoot.org (deck is not part of Kubemoot) except the allowed ones
#   6. no script is loaded from another origin
#   7. llms.txt links every docs page, and llms-full.txt holds every docs page (llmstxt.org, for AI agents)
# Exit: 0 all checks pass, 1 at least one check failed, 2 usage error (no such directory, no docs pages).
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
public="${1:?usage: check-site.sh PUBLIC_DIR}"
docs="${DOCS_DIR:-$here/../../docs}"
base="${SITE_BASE_PATH:-/kubectl-deck/}"
allowed_org="${ALLOWED_ORG_HREFS:-}"
readonly TAGLINE="Discover, pick, launch: your cluster's web UIs, nothing to remember."
readonly HOME_FILE="index.html"
readonly SAME_ORIGIN="https://kubemoot.github.io/"
# A link to the Kubemoot host or a subdomain of it, with or without a scheme (not another host that merely ends in the same letters).
readonly ORG_HOST_RE='(^|//|\.)kubemoot\.org([/:?#]|$)'
readonly COVER_CLASS="td-cover-block"
readonly DOCS_OVERVIEW="docs/index.html"
readonly HTML_GLOB='*.html'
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
# Without a page to check, every per-page check would pass on nothing.
compgen -G "$docs/*.md" >/dev/null || { echo "check-site: $docs has no *.md pages" >&2; exit 2; }
public_abs="$(realpath "$public")"

# page_names: the name of each docs page that has a page of its own, one per line.
page_names() {
  local f
  for f in "$docs"/*.md; do
    [[ "$(basename "$f")" == "index.md" ]] || basename "$f" .md
  done
}

check_pages() {
  local name
  while IFS= read -r name; do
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
  while IFS= read -r name; do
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

# The home page is a landing page (the Docsy cover block over the tagline), and docs/index.md is the
# documentation overview at docs/, not the home.
check_home_structure() {
  grep -qE "class=\"?[^\">]*\\b${COVER_CLASS}\\b" "$public/$HOME_FILE" 2>/dev/null || fail "the home page lacks the cover block ($COVER_CLASS)"
  [[ -f "$public/$DOCS_OVERVIEW" ]] || fail "$DOCS_OVERVIEW (the documentation overview) is missing"
}

# html_files: every page in PUBLIC_DIR, one path per line.
html_files() {
  find "$public" -name "$HTML_GLOB"
}

# strip_attr: reads attribute matches (name=value, quoted or not) and prints the values.
strip_attr() {
  sed -E 's/^ *[a-zA-Z-]+=//; s/^"//; s/"$//'
}

# link_targets FILE: every href and src value in FILE, one per line (minified HTML has no quotes).
link_targets() {
  grep -oE '(href|src)=("[^"]*"|[^ >]+)' "$1" | strip_attr || true
}

# script_srcs FILE: the src of every script tag in FILE that names a host (http, https or //).
script_srcs() {
  grep -oE '<script[^>]*>' "$1" | grep -oE ' src=("[^"]*"|[^ >]+)' | strip_attr | grep -E '^(https?:)?//' || true
}

# pct_decode STRING: STRING with its %XX escapes decoded, so a link to "my%20page" finds "my page".
pct_decode() {
  printf '%b' "${1//%/\\x}"
}

# is_external TARGET: succeeds for a link that leaves the site or needs no file.
is_external() {
  [[ "$1" =~ ^([a-zA-Z][a-zA-Z0-9+.-]*:|//|#|$) ]]
}

# resolve_target FILE TARGET: prints the path in PUBLIC_DIR that TARGET (found in FILE) points at.
# Returns 1 for an absolute path outside the base path, which the published site does not serve, and
# 2 for a path that leaves PUBLIC_DIR (a ../ escape).
resolve_target() {
  local file="$1" target path
  target="$(pct_decode "${2%%[#?]*}")"
  if [[ "$target" == /* ]]; then
    [[ "$target" == "$base"* ]] || return 1
    path="$(realpath -m "$public/${target#"$base"}")"
  else
    path="$(realpath -m "$(dirname "$file")/$target")"
  fi
  [[ "$path" == "$public_abs" || "$path" == "$public_abs"/* ]] || return 2
  if [[ -d "$path" ]]; then
    path="$path/$HOME_FILE"
  fi
  echo "$path"
}

check_one_target() {
  local file="$1" target="$2" path rc=0 where="${1#"$public"/}"
  is_external "$target" && return 0
  path="$(resolve_target "$file" "$target")" || rc=$?
  case "$rc" in
    1) fail "$where: $target is outside the base path $base" ;;
    2) fail "$where: $target leaves the public directory" ;;
    *) [[ -f "$path" ]] || fail "$where: $target resolves to no file" ;;
  esac
}

check_internal_links() {
  local file target
  while IFS= read -r file; do
    while IFS= read -r target; do
      [[ -n "$target" ]] && check_one_target "$file" "$target"
    done < <(link_targets "$file" | sort -u)
  done < <(html_files)
}

# org_links FILE: every href and src in FILE that points at the Kubemoot host or a subdomain of it.
# Text that only holds the name (the deck.kubemoot.org/forward annotation keys) is not a link.
org_links() {
  local target
  while IFS= read -r target; do
    [[ "$target" =~ $ORG_HOST_RE ]] && echo "$target"
  done < <(link_targets "$1" | sort -u)
}

check_no_kubemoot_org() {
  local file url
  while IFS= read -r file; do
    while IFS= read -r url; do
      [[ " $allowed_org " == *" $url "* ]] || fail "${file#"$public"/}: links to $url (deck is not part of Kubemoot)"
    done < <(org_links "$file")
  done < <(html_files)
}

check_scripts_same_origin() {
  local file src
  while IFS= read -r file; do
    while IFS= read -r src; do
      [[ "$src" == "$SAME_ORIGIN"* ]] || fail "${file#"$public"/}: loads a script from another origin: $src"
    done < <(script_srcs "$file")
  done < <(html_files)
}

# Every docs page is in llms.txt as a link to its page, and in llms-full.txt as a "Source:" line naming it.
check_llms() {
  local name
  [[ -f "$public/llms.txt" ]] || { fail "llms.txt is missing"; return; }
  [[ -f "$public/llms-full.txt" ]] || { fail "llms-full.txt is missing"; return; }
  local url
  while IFS= read -r name; do
    # A permalink encodes a space in a page name as %20.
    url="docs/${name// /%20}/"
    grep -qF "$url)" "$public/llms.txt" || fail "llms.txt has no link to docs/$name/"
    grep -qxF "Source: ${SAME_ORIGIN%/}${base}${url}" "$public/llms-full.txt" || fail "llms-full.txt does not hold docs/$name/"
  done < <(page_names)
}

check_pages
check_keep_working
check_tagline
check_home_structure
check_internal_links
check_no_kubemoot_org
check_scripts_same_origin
check_llms

if ((bad > 0)); then
  echo "check-site: $bad problem(s)" >&2
  exit 1
fi
echo "check-site: ok"
