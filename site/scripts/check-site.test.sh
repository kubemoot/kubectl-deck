#!/usr/bin/env bash
# Tests check-site.sh against small fixture trees: one healthy, and one per failure case, each of
# which must make the check fail with the message that names the problem.
#   site/scripts/check-site.test.sh
set -euo pipefail

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
check="$here/check-site.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
readonly TAGLINE="Discover, pick, launch: your cluster's web UIs, nothing to remember."
readonly BASE="/kubectl-deck/"
failures=0
cases=0
# A mutation that adds a docs page whose name holds a space, built as a healthy build would have it.
readonly SPACE_PAGE="echo '# my page' >'docs/my page.md'; mkdir -p 'public/docs/my page'; echo '<html></html>' >'public/docs/my page/index.html'; echo '<html></html>' >'public/my page.html'; echo '- [My page](https://kubemoot.github.io/kubectl-deck/docs/my%20page/): x' >>public/llms.txt; echo 'Source: https://kubemoot.github.io/kubectl-deck/docs/my%20page/' >>public/llms-full.txt"

# make_fixture DIR: DIR/docs (the sources) and DIR/public (a healthy build of them).
make_fixture() {
  local dir="$1"
  mkdir -p "$dir/docs/assets" "$dir/public/assets" "$dir/public/docs/install" "$dir/public/docs/usage"
  echo '# home' >"$dir/docs/index.md"
  echo '# install' >"$dir/docs/install.md"
  echo '# usage' >"$dir/docs/usage.md"
  echo '{"type":"object"}' >"$dir/docs/settings.schema.json"
  printf 'GIF89a-demo' >"$dir/docs/assets/deck-demo.gif"
  echo '<svg xmlns="http://www.w3.org/2000/svg"></svg>' >"$dir/docs/assets/deck-icon-color.svg"
  cp "$dir/docs/settings.schema.json" "$dir/public/settings.schema.json"
  cp "$dir/docs/assets/"* "$dir/public/assets/"
  cat >"$dir/public/index.html" <<HTML
<html><head><link rel="canonical" href="https://kubemoot.github.io/kubectl-deck/"><script src="${BASE}js/app.js"></script></head>
<body><section class="td-cover-block td-cover-block--height-med"><img src="assets/deck-icon-color.svg"></section><p><strong>$TAGLINE</strong></p>
<a href="${BASE}docs/install/#quickstart">Install</a> <a href="https://github.com/kubemoot/kubectl-deck">GitHub</a> <a href="#top">top</a></body></html>
HTML
  mkdir -p "$dir/public/js"
  echo 'console.log(1)' >"$dir/public/js/app.js"
  echo "<html><body>overview</body></html>" >"$dir/public/docs/index.html"
  echo "<html><body><a href=${BASE}docs/usage/>usage</a></body></html>" >"$dir/public/docs/install/index.html"
  echo "<html><body><a href=${BASE}>home</a></body></html>" >"$dir/public/docs/usage/index.html"
  echo '<meta http-equiv=refresh content="0; url=/kubectl-deck/docs/install/">' >"$dir/public/install.html"
  echo '<meta http-equiv=refresh content="0; url=/kubectl-deck/docs/usage/">' >"$dir/public/usage.html"
  printf '# kubectl deck\n\n- [Install](https://kubemoot.github.io/kubectl-deck/docs/install/): x\n- [Usage](https://kubemoot.github.io/kubectl-deck/docs/usage/): x\n' >"$dir/public/llms.txt"
  printf '# all\n\n---\nSource: https://kubemoot.github.io/kubectl-deck/docs/install/\n\n# install\n\n---\nSource: https://kubemoot.github.io/kubectl-deck/docs/usage/\n\n# usage\n' >"$dir/public/llms-full.txt"
}

# run_case NAME EXPECT_EXIT EXPECT_TEXT MUTATION [ENV...]: builds a fixture, applies the
# MUTATION (a shell command run with $d set to the fixture directory), runs the check.
run_case() {
  local name="$1" want_rc="$2" want_text="$3" mutation="$4" out rc=0 d
  shift 4
  d="$work/case-$cases"
  cases=$((cases + 1))
  make_fixture "$d"
  (cd "$d" && eval "$mutation")
  out="$(env DOCS_DIR="$d/docs" SITE_BASE_PATH="$BASE" "$@" "$check" "$d/public" 2>&1)" || rc=$?
  if [[ "$rc" != "$want_rc" ]] || ! grep -qF -- "$want_text" <<<"$out"; then
    echo "FAIL: $name (exit $rc, want $want_rc; want text '$want_text')" >&2
    while IFS= read -r line; do echo "    $line" >&2; done <<<"$out"
    failures=$((failures + 1))
  else
    echo "ok: $name"
  fi
}

run_case "healthy tree passes" 0 "check-site: ok" ":"
run_case "a docs page missing from the build" 1 "docs/usage.md has no page" 'rm -r public/docs/usage'
run_case "an old .html URL missing" 1 "/install.html no longer resolves" 'rm public/install.html'
run_case "the home page missing" 1 "the URL / no longer resolves" 'rm public/index.html'
run_case "the schema missing" 1 "/settings.schema.json no longer resolves" 'rm public/settings.schema.json'
run_case "the schema differs from docs" 1 "settings.schema.json differs from docs/" 'echo x >>public/settings.schema.json'
run_case "the demo GIF differs from docs" 1 "assets/deck-demo.gif differs" 'echo x >>public/assets/deck-demo.gif'
run_case "the logo missing" 1 "/assets/deck-icon-color.svg no longer resolves" 'rm public/assets/deck-icon-color.svg'
run_case "the home page lacks the tagline" 1 "lacks the tagline" 'sed -i "s/nothing to remember/little to remember/" public/index.html'
run_case "the home page lacks the cover block" 1 "lacks the cover block" 'sed -i "s/td-cover-block/plain-block/g" public/index.html'
run_case "the documentation overview missing" 1 "docs/index.html (the documentation overview) is missing" 'rm public/docs/index.html'
run_case "an internal link to no file (quoted)" 1 "resolves to no file" 'sed -i "s#docs/install/#docs/nope/#" public/index.html'
run_case "an internal link to no file (unquoted, minified)" 1 "resolves to no file" 'sed -i "s#docs/usage/#docs/gone/#" public/docs/install/index.html'
run_case "a relative image to no file" 1 "assets/missing.gif resolves to no file" 'sed -i "s#assets/deck-icon-color.svg#assets/missing.gif#" public/index.html'
run_case "a link outside the base path" 1 "is outside the base path" 'sed -i "s#/kubectl-deck/docs/install/#/docs/install/#" public/index.html'
run_case "a link to kubemoot.org" 1 "links to https://kubemoot.org/docs/" 'sed -i "s#</body>#<a href=\"https://kubemoot.org/docs/\">x</a></body>#" public/index.html'
run_case "a link to kubemoot.org that is allowed" 0 "check-site: ok" 'sed -i "s#</body>#<a href=\"https://kubemoot.org/docs/community/\">x</a></body>#" public/index.html' ALLOWED_ORG_HREFS="https://kubemoot.org/docs/community/"
run_case "a script from a CDN" 1 "loads a script from another origin" 'sed -i "s#<script src=\"/kubectl-deck/js/app.js\">#<script src=\"https://unpkg.com/lunr.js\">#" public/index.html'
run_case "a protocol-relative script" 1 "loads a script from another origin" 'sed -i "s#<script src=\"/kubectl-deck/js/app.js\">#<script src=//code.jquery.com/j.js>#" public/index.html'
run_case "an absolute script on the site's own origin" 0 "check-site: ok" 'sed -i "s#<script src=\"/kubectl-deck/js/app.js\">#<script src=\"https://kubemoot.github.io/kubectl-deck/js/app.js\">#" public/index.html'
run_case "a link to a kubemoot.org subdomain" 1 "links to https://docs.kubemoot.org/x" 'echo "<a href=\"https://docs.kubemoot.org/x\">x</a>" >>public/index.html'
run_case "a scheme-less link to kubemoot.org" 1 "links to //kubemoot.org/x" 'echo "<a href=\"//kubemoot.org/x\">x</a>" >>public/index.html'
run_case "an unquoted link to kubemoot.org" 1 "links to https://kubemoot.org/y" 'echo "<a href=https://kubemoot.org/y>x</a>" >>public/index.html'
run_case "another host that ends in the same letters passes" 0 "check-site: ok" 'echo "<a href=\"https://notkubemoot.org/x\">x</a>" >>public/index.html'
run_case "the name in text (an annotation key) is not a link" 0 "check-site: ok" 'echo "<code>deck.kubemoot.org/forward</code>" >>public/index.html'
run_case "an unquoted link with a query and a fragment passes" 0 "check-site: ok" 'echo "<a href=/kubectl-deck/docs/install/?x=1#f>x</a>" >>public/index.html'
run_case "an unquoted link with a query and a fragment to no file" 1 "/kubectl-deck/docs/nope/?x=1#f resolves to no file" 'echo "<a href=/kubectl-deck/docs/nope/?x=1#f>x</a>" >>public/index.html'
run_case "a percent-encoded link to an existing page passes" 0 "check-site: ok" 'echo "<a href=\"/kubectl-deck/docs/in%73tall/\">x</a>" >>public/index.html'
run_case "a percent-encoded link to no file" 1 "resolves to no file" 'echo "<a href=\"/kubectl-deck/docs/in%73tall%2fnope\">x</a>" >>public/index.html'
run_case "a relative link that escapes the public directory" 1 "leaves the public directory" 'echo "<a href=../../../outside.html>x</a>" >>public/docs/install/index.html'
run_case "a percent-encoded escape from the public directory" 1 "leaves the public directory" 'echo "<a href=\"/kubectl-deck/docs/%2e%2e/%2e%2e/outside.html\">x</a>" >>public/index.html'
run_case "a docs directory without pages" 2 "has no *.md pages" 'rm docs/*.md'
run_case "a page name with a space passes" 0 "check-site: ok" "$SPACE_PAGE"
run_case "a page name with a space, not built" 1 "docs/my page.md has no page" "$SPACE_PAGE; rm -r 'public/docs/my page'"
run_case "a page name with a space, its old URL missing" 1 "/my page.html no longer resolves" "$SPACE_PAGE; rm 'public/my page.html'"
run_case "a percent-encoded link to a page with a space passes" 0 "check-site: ok" "$SPACE_PAGE; echo '<a href=\"/kubectl-deck/docs/my%20page/\">x</a>' >>public/index.html"
run_case "llms.txt missing" 1 "llms.txt is missing" 'rm public/llms.txt'
run_case "llms-full.txt missing" 1 "llms-full.txt is missing" 'rm public/llms-full.txt'
run_case "a docs page missing from llms.txt" 1 "llms.txt has no link to docs/usage/" 'sed -i "/docs\/usage\//d" public/llms.txt'
run_case "a docs page missing from llms-full.txt" 1 "llms-full.txt does not hold docs/usage/" 'sed -i "/docs\/usage\//d" public/llms-full.txt'
run_case "a missing public directory" 2 "no such directory" 'rm -r public'

if ((failures > 0)); then
  echo "check-site.test: $failures of $cases cases failed" >&2
  exit 1
fi
echo "check-site.test: all $cases cases passed"
